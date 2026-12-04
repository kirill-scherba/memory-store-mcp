// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"strings"
	"testing"
)

func TestNormalizeSegment(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"support", "support"},
		{"support-runs", "support"},
		{"support_run", "support"},
		{"support-run", "support"},
		{"Support-Runs", "support"},
		{"runs", "run"},
		{"run", "run"},
		{"goals", "goal"},
		{"anytext", "anytext"},
		{"anytext-gui", "anytextgui"},
		{"support-pipeline-runs", "supportpipeline"},
	} {
		if got := normalizeSegment(tc.in); got != tc.want {
			t.Errorf("normalizeSegment(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEditDistanceAtMost1(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"anytext", "anystext", true}, // insertion
		{"anytext", "anytexz", true},  // substitution
		{"anytext", "anytex", true},   // deletion
		{"anytext", "anytext", true},  // equal
		{"anytext", "anytextgui", false},
		{"go", "to", true}, // one edit apart; shortName keeps such pairs out of the report
		{"", "", true},
		{"", "a", true},
		{"", "ab", false},
	} {
		if got := editDistanceAtMost1(tc.a, tc.b); got != tc.want {
			t.Errorf("editDistanceAtMost1(%q, %q) = %t, want %t", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestTruncatedPair(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"anytext-gu", "anytext-gui", true},
		{"memory-store", "memory-store-mcp", true},
		{"support", "support-runs", false}, // a spelling variant, not a cut
		{"support", "supports", false},
		{"run", "runs", false},
		{"go", "goserver", false},
		{"anytext", "othername", false},
	} {
		if got := truncatedPair(tc.a, tc.b); got != tc.want {
			t.Errorf("truncatedPair(%q, %q) = %t, want %t", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestGenerated(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"2026-11-18", true},
		{"2026-11-17", true},
		{"22", true},
		{"support", false},
		{"c822086d", false}, // an id is compared, but it rarely collides
	} {
		if got := generated(tc.in); got != tc.want {
			t.Errorf("generated(%q) = %t, want %t", tc.in, got, tc.want)
		}
	}
}

// similarFixture is the shape of the real mess: the same support run written
// under three spellings, a typo in a project name and a cut project name.
func similarFixture() []Row {
	return []Row{
		{Key: "memory/project/anytext/support/runs/2026-12-04", Bytes: 4096, Modified: date(2026, 12, 4)},
		{Key: "memory/project/anytext/support-runs/2026-12-04", Bytes: 2048, Modified: date(2026, 12, 4)},
		{Key: "memory/project/anytext/support_run/2026-11-14", Bytes: 1024, Modified: date(2026, 11, 14)},
		{Key: "memory/project/anystext/support/report", Bytes: 389, Modified: date(2026, 10, 26)},
		{Key: "memory/project/anytext-gui/support/run", Bytes: 839, Modified: date(2026, 11, 30)},
		{Key: "memory/project/anytext-gu/support/run", Bytes: 839, Modified: date(2026, 11, 17)},
	}
}

func TestSimilarGroups(t *testing.T) {
	groups := similar(build(similarFixture()))

	if len(groups) != 3 {
		for _, g := range groups {
			t.Logf("group: %s/%s (%s) %v", g.parent, g.key, g.kind, nodeNames(g.nodes))
		}
		t.Fatalf("got %d groups, want 3", len(groups))
	}

	// Groups are ordered by bytes, biggest first: the typo group holds the whole
	// anytext subtree (3 keys) plus the stray anystext key.
	if groups[0].kind != "typo" {
		t.Errorf("group 0 = %s/%s (%s), want the typo group first", groups[0].parent, groups[0].key, groups[0].kind)
	}
	if got, want := nodeNames(groups[0].nodes), []string{"anytext", "anystext"}; !equalStrings(got, want) {
		t.Errorf("group 0 nodes = %v, want %v (biggest first)", got, want)
	}
	if groups[0].keys != 4 || groups[0].bytes != 4096+2048+1024+389 {
		t.Errorf("group 0 totals = %d keys / %d bytes, want 4 / %d", groups[0].keys, groups[0].bytes, 4096+2048+1024+389)
	}

	if groups[1].kind != "normalized" || groups[1].key != "support" {
		t.Errorf("group 1 = %s/%s (%s), want anytext/support (normalized)", groups[1].parent, groups[1].key, groups[1].kind)
	}
	if got, want := nodeNames(groups[1].nodes), []string{"support", "support-runs", "support_run"}; !equalStrings(got, want) {
		t.Errorf("group 1 nodes = %v, want %v", got, want)
	}
	if groups[1].keys != 3 || groups[1].bytes != 4096+2048+1024 {
		t.Errorf("group 1 totals = %d keys / %d bytes, want 3 / %d", groups[1].keys, groups[1].bytes, 4096+2048+1024)
	}

	// "anytext-gu" and "anytext-gui" are one deletion apart, so the typo signal
	// claims them first: the stronger signal wins and the pair is reported once.
	if groups[2].kind != "typo" {
		t.Errorf("group 2 kind = %s, want typo", groups[2].kind)
	}
	if got, want := nodeNames(groups[2].nodes), []string{"anytext-gu", "anytext-gui"}; !equalStrings(got, want) {
		t.Errorf("group 2 nodes = %v, want %v", got, want)
	}
}

// TestSimilarTruncated covers the cut-name signal on its own: three characters
// are too many for a typo, but exactly what a truncated name loses.
func TestSimilarTruncated(t *testing.T) {
	groups := similar(build([]Row{
		{Key: "memory/project/memory-store-mcp/x", Bytes: 100},
		{Key: "memory/project/memory-store/y", Bytes: 10},
	}))
	if len(groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(groups))
	}
	if groups[0].kind != "truncated" {
		t.Errorf("kind = %s, want truncated", groups[0].kind)
	}
	if got, want := nodeNames(groups[0].nodes), []string{"memory-store-mcp", "memory-store"}; !equalStrings(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
}

// TestSimilarShortNames keeps one-edit pairs of short names out of the report:
// "go" and "to" are not a typo of each other, they are just short.
func TestSimilarShortNames(t *testing.T) {
	groups := similar(build([]Row{
		{Key: "go/x", Bytes: 1},
		{Key: "to/y", Bytes: 1},
	}))
	if len(groups) != 0 {
		t.Errorf("got %d groups, want none", len(groups))
	}
}

// TestSimilarSkipsGenerated keeps the date folders out of the typo report: two
// days differ by one digit and would look like a spelling mistake.
func TestSimilarSkipsGenerated(t *testing.T) {
	groups := similar(build([]Row{
		{Key: "memory/auto/2026-11-18/a", Bytes: 10},
		{Key: "memory/auto/2026-11-17/b", Bytes: 10},
	}))
	if len(groups) != 0 {
		t.Errorf("got %d groups, want none: %v", len(groups), groups)
	}
}

func TestSimilarNothing(t *testing.T) {
	groups := similar(build([]Row{
		{Key: "a/x", Bytes: 1},
		{Key: "b/y", Bytes: 1},
	}))
	if len(groups) != 0 {
		t.Errorf("got %d groups, want none", len(groups))
	}
}

func TestFindByPath(t *testing.T) {
	root := build(similarFixture())
	for _, p := range []string{"", "memory", "memory/project", "memory/project/anytext"} {
		if findByPath(root, p) == nil {
			t.Errorf("findByPath(%q) = nil, want a node", p)
		}
	}
	if n := findByPath(root, "memory/project/anytext"); n == nil || n.Path != "memory/project/anytext" {
		t.Errorf("findByPath returned %v, want memory/project/anytext", n)
	}
	if n := findByPath(root, "memory/nope"); n != nil {
		t.Errorf("findByPath(memory/nope) = %v, want nil", n.Path)
	}
}

func TestRenderSimilarGolden(t *testing.T) {
	var b strings.Builder
	renderSimilar(&b, similar(build(similarFixture())))
	golden(t, "render-similar.golden", b.String())
}

func TestRenderSimilarEmpty(t *testing.T) {
	var b strings.Builder
	renderSimilar(&b, nil)
	if got := b.String(); got != "similar: nothing found\n" {
		t.Errorf("renderSimilar(nil) = %q", got)
	}
}

// nodeNames lists the names of the group entries in their current order.
func nodeNames(nodes []*Node) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	return out
}
