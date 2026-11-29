package main

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func gptPerformancePicks() []sourceGPTPick {
	picks := make([]sourceGPTPick, 6)
	for i := range picks {
		picks[i].URL = strconv.Itoa(i)
	}
	return picks
}

func TestSourceGPTProductsParallelOrderAndCancel(t *testing.T) {
	for _, cancelRun := range []bool{false, true} {
		t.Run(strconv.FormatBool(cancelRun), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			started := make(chan struct{}, 6)
			release := make(chan struct{})
			var active, maxActive, calls atomic.Int32
			type outcome struct {
				products []sourceSearchCandidate
				unread   int
				err      error
			}
			done := make(chan outcome, 1)
			go func() {
				p, n, err := sourceGPTProducts(ctx, gptPerformancePicks(), func(ctx context.Context, pick sourceGPTPick) (sourceSearchCandidate, error) {
					calls.Add(1)
					a := active.Add(1)
					defer active.Add(-1)
					for old := maxActive.Load(); a > old; old = maxActive.Load() {
						if maxActive.CompareAndSwap(old, a) {
							break
						}
					}
					started <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
						return sourceSearchCandidate{}, ctx.Err()
					}
					if pick.URL == "1" {
						return sourceSearchCandidate{}, errors.New("one unreadable product")
					}
					return sourceSearchCandidate{sourceCandidate: sourceCandidate{URL: pick.URL, Name: "product-" + pick.URL}, Image: "image-" + pick.URL}, nil
				})
				done <- outcome{p, n, err}
			}()
			for i := 0; i < 3; i++ {
				select {
				case <-started:
				case <-time.After(time.Second):
					t.Fatal("应同时开始三项读取，不能仍然串行")
				}
			}
			select {
			case <-started:
				t.Fatal("不能超过三路")
			default:
			}
			if cancelRun {
				cancel()
			} else {
				close(release)
			}
			select {
			case result := <-done:
				if active.Load() != 0 || maxActive.Load() != 3 {
					t.Fatal("不能遗留正在运行的读取，或突破并发限制")
				}
				if cancelRun {
					if !errors.Is(result.err, context.Canceled) || len(result.products) != 0 || calls.Load() != 3 {
						t.Fatal("暂停后不得把部分结果当完成或继续开始读取", result.err, calls.Load())
					}
					return
				}
				if result.err != nil || result.unread != 1 || len(result.products) != 5 || calls.Load() != 6 {
					t.Fatal("不能漏读候选或把读取失败当作排除", result.err, result.unread, calls.Load())
				}
				for i, want := range []string{"0", "2", "3", "4", "5"} {
					p := result.products[i]
					if p.URL != want || p.Name != "product-"+want || p.Image != "image-"+want {
						t.Fatal("并发完成后不能乱序或错配商品图", p.URL, p.Name)
					}
				}
			case <-time.After(time.Second):
				t.Fatal("读取没有结束")
			}
		})
	}
}

// 仅测候选读取调度：六个相同的 20ms 本地延迟，不调用商店或付费 API。
func BenchmarkSourceGPTProductReads(b *testing.B) {
	for _, parallel := range []bool{false, true} {
		b.Run(map[bool]string{false: "sequential", true: "parallel3"}[parallel], func(b *testing.B) {
			picks := gptPerformancePicks()
			read := func(_ context.Context, p sourceGPTPick) (sourceSearchCandidate, error) {
				time.Sleep(20 * time.Millisecond)
				return sourceSearchCandidate{sourceCandidate: sourceCandidate{URL: p.URL}}, nil
			}
			for i := 0; i < b.N; i++ {
				if parallel {
					sourceGPTProducts(context.Background(), picks, read)
				} else {
					for _, p := range picks {
						read(context.Background(), p)
					}
				}
			}
		})
	}
}
