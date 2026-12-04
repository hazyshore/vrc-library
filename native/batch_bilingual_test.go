package main

import (
	"bytes"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBilingualBatchSearch(t *testing.T) {
	const japanese = "ほわいとカーディガン"
	const english = "WHITE Cardigan"
	const title = japanese + " " + english
	const listing = japanese + " 【19アバター対応】/ " + english
	for _, name := range []string{title, english + " / " + japanese, japanese + "ＷＨＩＴＥ　Ｃａｒｄｉｇａｎ"} {
		q := buildSearchQueries(name, nil)
		if len(q) < 3 || q[1] != english || q[2] != japanese {
			t.Fatalf("%q: %v", name, q)
		}
	}
	root := t.TempDir()
	touch(t, root, title+".zip")
	var image bytes.Buffer
	if err := png.Encode(&image, gradient(100, 100, false)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, title+".png"), image.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	item := lib.index.Items[0]
	old, interval := boothClient, boothInterval
	defer func() { boothClient, boothInterval = old, interval }()
	boothInterval = 0
	for _, tc := range []struct {
		name  string
		names []string
		cover bool
		want  int
	}{
		{"different cover", []string{listing}, false, 1},
		{"matching cover", []string{listing}, true, 1},
		{"same title from two shops", []string{listing, listing}, false, 0},
		{"accessory for the cardigan", []string{listing + " 用テクスチャ"}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
				var b bytes.Buffer
				switch {
				case r.URL.Path == "/ja/search/"+english:
					for i, n := range tc.names {
						fmt.Fprintf(&b, `<li class="item-card " data-product-id="%d"><a class="item-card__title-anchor">%s</a><img data-original="https://booth.pximg.net/card.png"></li>`, 7997763+i, n)
					}
				case strings.HasSuffix(r.URL.Path, ".json"):
					b.WriteString("{}")
				case r.URL.Host == "booth.pximg.net":
					if tc.cover {
						b.Write(image.Bytes())
					} else {
						_ = png.Encode(&b, gradient(100, 100, true))
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(&b), Header: make(http.Header)}, nil
			})}
			hits, skipped, err := lib.batchSearch(item)
			if err != nil || skipped || len(hits) != tc.want || len(hits) > 0 && (hits[0].ID != "7997763" || hits[0].CoverMatch != tc.cover) {
				t.Fatalf("hits=%+v skipped=%v err=%v", hits, skipped, err)
			}
		})
	}
}
