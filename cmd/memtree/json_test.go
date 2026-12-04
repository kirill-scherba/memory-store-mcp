// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestVersionFlag(t *testing.T) {
	cfg, err := parseArgs([]string{"--version"})
	if err != nil {
		t.Fatalf("parseArgs(--version): %v", err)
	}
	if !cfg.version {
		t.Error("--version did not set the flag: the parser must not exit, main decides")
	}
}

func TestRenderJSONGolden(t *testing.T) {
	now := date(2026, 12, 4)

	var b strings.Builder
	if err := renderJSON(&b, build(renderFixture(now)), renderOpts{now: now, stale: 31 * 24 * time.Hour}); err != nil {
		t.Fatalf("renderJSON: %v", err)
	}
	golden(t, "render.json", b.String())
}

func TestRenderSimilarJSONGolden(t *testing.T) {
	var b strings.Builder
	if err := renderSimilarJSON(&b, similar(build(similarFixture()))); err != nil {
		t.Fatalf("renderSimilarJSON: %v", err)
	}
	golden(t, "render-similar.json", b.String())
}

// TestRenderJSONValid parses the output back: a golden file catches a change,
// this catches a payload that stops being JSON at all.
func TestRenderJSONValid(t *testing.T) {
	now := date(2026, 12, 4)

	var b strings.Builder
	if err := renderJSON(&b, build(renderFixture(now)), renderOpts{now: now}); err != nil {
		t.Fatalf("renderJSON: %v", err)
	}

	var entries []treeEntry
	if err := json.Unmarshal([]byte(b.String()), &entries); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	for _, e := range entries {
		if e.Path == "" {
			t.Errorf("entry without a path: %+v", e)
		}
		if e.Keys <= 0 {
			t.Errorf("%s: keys = %d, want > 0", e.Path, e.Keys)
		}
		if _, err := time.Parse(time.RFC3339, e.Newest); err != nil {
			t.Errorf("%s: newest = %q, want RFC 3339", e.Path, e.Newest)
		}
	}
}

// TestRenderJSONRespectsFilters checks that the JSON carries the same lines the
// text renderer shows: one shape of the truth, two formats.
func TestRenderJSONRespectsFilters(t *testing.T) {
	now := date(2026, 12, 4)
	root := build(renderFixture(now))

	var text strings.Builder
	opts := renderOpts{now: now, depth: 1}
	render(&text, root, opts)

	var b strings.Builder
	if err := renderJSON(&b, root, opts); err != nil {
		t.Fatalf("renderJSON: %v", err)
	}

	var entries []treeEntry
	if err := json.Unmarshal([]byte(b.String()), &entries); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if got, want := len(entries), strings.Count(text.String(), "\n"); got != want {
		t.Errorf("json has %d entries, text has %d lines: the filters diverged", got, want)
	}
	for _, e := range entries {
		if e.Depth != 0 {
			t.Errorf("%s: depth = %d, want 0 with --depth 1", e.Path, e.Depth)
		}
	}
}

// TestRenderJSONEmpty keeps an empty store an empty array, not "null": consumers
// iterate over it.
func TestRenderJSONEmpty(t *testing.T) {
	var b strings.Builder
	if err := renderJSON(&b, build(nil), renderOpts{now: date(2026, 12, 4)}); err != nil {
		t.Fatalf("renderJSON: %v", err)
	}
	if got := strings.TrimSpace(b.String()); got != "[]" {
		t.Errorf("renderJSON(empty) = %q, want []", got)
	}
}
