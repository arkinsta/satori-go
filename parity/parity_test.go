// SPDX-License-Identifier: MPL-2.0

package main

import (
	"sync"
	"testing"
)

// known are the fixtures that are expected to differ, see README.md.
var known = map[string]bool{
	// Words are segmented without a dictionary.
	"word-break > word-break > break-word > should not break CJK with word-break: keep-all #1": true,
	// Satori fails with a TypeError.
	"extra > tailwind > leading-6 #1": true,
	// An invalid color is an error, instead of being written to the SVG.
	"svg > SVG > should escape attributes generated outside inline SVG nodes #1": true,
}

func TestParity(t *testing.T) {
	*corpus, *fontDir = "corpus.jsonl.gz", "fonts"
	fixtures, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) < 1000 {
		t.Fatalf("only %d fixtures", len(fixtures))
	}
	if testing.Short() {
		fixtures = fixtures[:200]
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, f := range fixtures {
		slots <- struct{}{}
		wg.Go(func() {
			if o := compare(f); !o.ok() && !known[f.Name] {
				t.Errorf("%s: %s, %.3f%% of the pixels\n%s", o.Name, o.Status, o.Mismatch*100, o.Detail)
			}
			<-slots
		})
	}
	wg.Wait()
}
