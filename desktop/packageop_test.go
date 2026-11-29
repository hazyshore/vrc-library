package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPackageOpRetriesWithCache(t *testing.T) {
	unreachable := errors.New("e: fetching remote repo 'https://packages.vrchat.com/official?download': error sending request (client error (Connect))")
	run := func(results ...error) (vrcGetRunner, *[]string) {
		calls := &[]string{}
		return func(_ context.Context, _ time.Duration, args ...string) ([]byte, error) {
			*calls = append(*calls, strings.Join(args, " "))
			err := results[len(*calls)-1]
			return nil, err
		}, calls
	}
	args := []string{"upgrade", "-y", "pkg"}

	fn, calls := run(unreachable, nil)
	if _, cached, err := packageOp(context.Background(), fn, args); err != nil || !cached || len(*calls) != 2 || (*calls)[1] != "upgrade -y pkg --no-update" {
		t.Fatalf("连不上仓库时用缓存再试：%v %v %v", cached, err, *calls)
	}
	fn, calls = run(unreachable, errors.New("下载失败"))
	if _, cached, err := packageOp(context.Background(), fn, args); err == nil || err.Error() != "下载失败" || cached {
		t.Fatalf("第二次也失败时报第二次的原因：%v %v %v", cached, err, *calls)
	}
	fn, calls = run(errors.New("版本冲突"))
	if _, _, err := packageOp(context.Background(), fn, args); err == nil || len(*calls) != 1 {
		t.Fatalf("别的错误不重试：%v %v", err, *calls)
	}
	fn, calls = run(nil)
	if _, cached, err := packageOp(context.Background(), fn, args); err != nil || cached || len(*calls) != 1 {
		t.Fatalf("成功时不重试：%v %v %v", cached, err, *calls)
	}
	if len(args) != 3 {
		t.Fatal("不改调用方的参数")
	}
}

func TestMissingMirrors(t *testing.T) {
	missing := missingMirrors([]vpmRepo{{URL: mirrorRepos[0]}, {URL: mirrorRepos[1] + "/"}, {URL: "https://example.com/vpm.json"}})
	if len(missing) != len(mirrorRepos)-2 || missing[0] != mirrorRepos[2] {
		t.Fatalf("已经加过的不再加：%v", missing)
	}
}
