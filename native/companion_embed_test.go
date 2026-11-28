package main

import (
	"errors"
	"io/fs"
	"testing"
)

func TestLive2DStaticAssetsExcludeModels(t *testing.T) {
	for _, path := range []string{"static/live2d/renderer-v1.js", "static/live2d/model-zip-v1.js", "static/live2d/SDK-LICENSE.md"} {
		if _, err := fs.Stat(staticFiles, path); err != nil {
			t.Fatalf("missing Live2D runtime file %s: %v", path, err)
		}
	}
	if _, err := fs.Stat(staticFiles, "static/live2d/deepseek-v1"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the old bundled model directory should not be embedded: %v", err)
	}
}
