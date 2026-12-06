package main

import "testing"

func TestBilingualBatchQueries(t *testing.T) {
	const japanese = "ほわいとカーディガン"
	const english = "WHITE Cardigan"
	const title = japanese + " " + english
	for _, name := range []string{title, english + " / " + japanese, japanese + "ＷＨＩＴＥ　Ｃａｒｄｉｇａｎ"} {
		q := buildSearchQueries(name, nil)
		if len(q) < 3 || q[1] != english || q[2] != japanese {
			t.Fatalf("%q: %v", name, q)
		}
	}
}
