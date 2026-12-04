// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// update rewrites the golden files instead of comparing: go test ./cmd/memtree -update
var update = flag.Bool("update", false, "rewrite testdata golden files")

// golden compares got with testdata/<name>, or rewrites it under -update.
func golden(t *testing.T, name, got string) {
	t.Helper()

	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run with -update to create it)", path, err)
	}
	if got != string(want) {
		t.Errorf("%s mismatch\n got:\n%s\nwant:\n%s", name, got, want)
	}
}

// TestParseAge checks the threshold parser: only whole, positive numbers with a
// known unit. "1m" is an error on purpose — it reads as minutes, not months.
func TestParseAge(t *testing.T) {
	day := 24 * time.Hour
	for _, tc := range []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"90d", 90 * day, false},
		{"6w", 42 * day, false},
		{"6mo", 180 * day, false},
		{"1y", 365 * day, false},
		{"1m", 0, true},
		{"0d", 0, true},
		{"-5d", 0, true},
		{"", 0, true},
		{"d", 0, true},
		{"90", 0, true},
		{"1.5d", 0, true},
	} {
		got, err := parseAge(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseAge(%q) = %v, want an error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseAge(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseAge(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestRenderStale checks the marker: a branch is stale when the newest value
// below it is older than the threshold, and only then.
func TestRenderStale(t *testing.T) {
	now := date(2026, 12, 4)

	var b strings.Builder
	render(&b, build(renderFixture(now)), renderOpts{now: now, stale: 31 * 24 * time.Hour})
	golden(t, "render-stale.golden", b.String())
}

func TestHumanBytes(t *testing.T) {
	for _, tc := range []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{999, "999 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{10 * 1024, "10 KB"},
		{888 * 1024, "888 KB"},
		{5*1024*1024 + 700*1024, "5.7 MB"},
		{70 * 1024 * 1024, "70 MB"},
		{3 * 1024 * 1024 * 1024, "3.0 GB"},
	} {
		if got := humanBytes(tc.in); got != tc.want {
			t.Errorf("humanBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatAge(t *testing.T) {
	now := date(2026, 12, 4)
	for _, tc := range []struct {
		then time.Time
		want string
	}{
		{now, "today"},
		{now.Add(-23 * time.Hour), "today"},
		{now.Add(-25 * time.Hour), "1d"},
		{now.Add(-13 * 24 * time.Hour), "13d"},
		{now.Add(-14 * 24 * time.Hour), "2w"},
		{now.Add(-55 * 24 * time.Hour), "7w"},
		{now.Add(-56 * 24 * time.Hour), "1mo"},
		{now.Add(-364 * 24 * time.Hour), "12mo"},
		{now.Add(-365 * 24 * time.Hour), "1y"},
		{time.Time{}, "-"},
	} {
		if got := formatAge(now, tc.then); got != tc.want {
			t.Errorf("formatAge(%s) = %q, want %q", now.Sub(tc.then), got, tc.want)
		}
	}
}

// renderFixture mirrors the real mess: one thing stored under three spellings,
// a deep date branch and a dead registry.
func renderFixture(now time.Time) []Row {
	return []Row{
		{Key: "memory/project/anytext/support/runs/2026-12-04", Bytes: 2048, Modified: now.Add(-2 * time.Hour)},
		{Key: "memory/project/anytext/support/runs/2026-12-03", Bytes: 1024, Modified: now.Add(-26 * time.Hour)},
		{Key: "memory/project/anytext/support-runs/2026-12-04", Bytes: 512, Modified: now.Add(-3 * time.Hour)},
		{Key: "memory/auto/2026-11-18/a", Bytes: 300, Modified: now.Add(-16 * 24 * time.Hour)},
		{Key: "memory/auto/2026-11-18/b", Bytes: 200, Modified: now.Add(-16 * 24 * time.Hour)},
		{Key: "orchestrator/registry/1", Bytes: 100, Modified: now.Add(-45 * 24 * time.Hour)},
	}
}

// TestRenderGolden is the whole-tree picture: branches only, aligned columns,
// ages from a fixed clock.
func TestRenderGolden(t *testing.T) {
	now := date(2026, 12, 4)

	var b strings.Builder
	render(&b, build(renderFixture(now)), renderOpts{now: now})
	golden(t, "render.golden", b.String())
}

// TestRenderDepthCut checks the "…" marker: children exist but fall outside the
// requested depth.
func TestRenderDepthCut(t *testing.T) {
	now := date(2026, 12, 4)

	var b strings.Builder
	render(&b, build(renderFixture(now)), renderOpts{depth: 1, now: now})
	golden(t, "render-depth1.golden", b.String())
}

// TestRenderTopLevelLeaf keeps namespaces with a single key visible: at the top
// level a key is a line of its own, marked with "*".
func TestRenderTopLevelLeaf(t *testing.T) {
	now := date(2026, 12, 4)

	var b strings.Builder
	render(&b, build([]Row{
		{Key: "identity", Bytes: 334, Modified: now.Add(-35 * 24 * time.Hour)},
		{Key: "memory/notes/a", Bytes: 10, Modified: now},
	}), renderOpts{depth: 2, now: now})
	golden(t, "render-toplevel-leaf.golden", b.String())
}

// TestRenderEmptyTree checks that an empty database prints nothing at all
// instead of a stray header.
func TestRenderEmptyTree(t *testing.T) {
	var b strings.Builder
	render(&b, build(nil), renderOpts{depth: 2, now: date(2026, 12, 4)})
	if b.String() != "" {
		t.Errorf("render(empty) = %q, want empty output", b.String())
	}
}
