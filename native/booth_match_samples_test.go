package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type boothMatchSample struct {
	Name, File, Truth, Query, Expect string
	Candidates, MatchingCovers       []string
	NoCover                          bool
}

func TestBoothMatchSamples(t *testing.T) {
	data, err := os.ReadFile("testdata/booth-match.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Titles  map[string]string
		Samples []boothMatchSample
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Samples) == 0 {
		t.Fatal("empty corpus")
	}

	counts := map[string]int{}
	for _, sample := range corpus.Samples {
		t.Run(sample.Name, func(t *testing.T) {
			if corpus.Titles[sample.Truth] == "" {
				t.Fatal("unknown ground truth", sample.Truth)
			}
			hits, skipped := replayBoothSample(t, sample, corpus.Titles)
			outcome, first := "miss", ""
			if skipped {
				outcome = "skipped"
			} else if len(hits) > 0 {
				first = hits[0].ID
				// The batch dialog preselects a single hit with both title and cover evidence.
				if len(hits) == 1 && hits[0].CoverMatch && hits[0].TitleScore >= batchTitleMin {
					outcome = "matched"
					if first != sample.Truth {
						outcome = "wrong"
					}
				} else {
					outcome = "review"
				}
			}
			counts[outcome]++
			t.Logf("truth=%s first=%q candidates=%d outcome=%s", sample.Truth, first, len(hits), outcome)
			if outcome != sample.Expect || outcome == "review" && first != sample.Truth {
				t.Errorf("expected %s (truth %s), got %s (first %q)", sample.Expect, sample.Truth, outcome, first)
			}
			if len(hits) != len(sample.MatchingCovers) && len(sample.MatchingCovers) > 0 {
				t.Errorf("expected %d cover hits, got %d", len(sample.MatchingCovers), len(hits))
			}
			for _, hit := range hits {
				if hit.CoverMatch != slices.Contains(sample.MatchingCovers, hit.ID) {
					t.Errorf("unexpected cover evidence for %s", hit.ID)
				}
			}
		})
	}
	t.Logf("总数 %d，默认勾选找对 %d，默认勾选找错 %d，候选待人工确认 %d，无候选 %d，无本地封面跳过 %d",
		len(corpus.Samples), counts["matched"], counts["wrong"], counts["review"], counts["miss"], counts["skipped"])
}

func replayBoothSample(t *testing.T, sample boothMatchSample, titles map[string]string) ([]boothCandidate, bool) {
	t.Helper()
	root := t.TempDir()
	touch(t, root, sample.File)
	var same, different bytes.Buffer
	if err := png.Encode(&same, gradient(100, 100, false)); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&different, gradient(100, 100, true)); err != nil {
		t.Fatal(err)
	}
	if !sample.NoCover {
		file := strings.TrimSuffix(sample.File, filepath.Ext(sample.File)) + ".png"
		if err := os.WriteFile(filepath.Join(root, file), same.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lib := newTestLibrary(t, root)
	if len(lib.index.Items) != 1 {
		t.Fatalf("expected one scanned asset, got %d", len(lib.index.Items))
	}
	var page strings.Builder
	for _, id := range sample.Candidates {
		if titles[id] == "" {
			t.Fatal("unknown candidate", id)
		}
		fmt.Fprintf(&page, `<li class="item-card" data-product-id="%s"><a class="item-card__title-anchor">%s</a><img data-original="https://booth.pximg.net/%s.png"></li>`, id, html.EscapeString(titles[id]), id)
	}
	old, interval := boothClient, boothInterval
	t.Cleanup(func() { boothClient, boothInterval = old, interval })
	boothInterval = 0
	served := false
	boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		var body io.Reader
		switch {
		case r.URL.Host == "booth.pm" && strings.HasPrefix(r.URL.Path, "/ja/search/"):
			results := ""
			if r.URL.Path == "/ja/search/"+sample.Query {
				served = true
				results = page.String()
			}
			body = strings.NewReader(results)
		case r.URL.Host == "booth.pm" && strings.HasSuffix(r.URL.Path, ".json"):
			body = strings.NewReader("{}")
		case r.URL.Host == "booth.pximg.net":
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".png")
			body = bytes.NewReader(different.Bytes())
			if slices.Contains(sample.MatchingCovers, id) {
				body = bytes.NewReader(same.Bytes())
			}
		default:
			return nil, fmt.Errorf("unrecorded request: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body), Header: make(http.Header)}, nil
	})}
	hits, skipped, err := lib.batchSearch(lib.index.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	if !skipped && !served {
		t.Errorf("expected query %q, generated %q", sample.Query, lib.searchQueries(lib.index.Items[0]))
	}
	return hits, skipped
}
