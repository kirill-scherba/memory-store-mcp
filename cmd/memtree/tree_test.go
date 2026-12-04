// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"strings"
	"testing"
	"time"
)

// date is a test helper: a fixed UTC timestamp, so no test depends on the clock.
func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// child returns the child with the given name, or nil.
func child(n *Node, name string) *Node {
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// names lists the child names in their current order.
func names(n *Node) []string {
	out := make([]string, 0, len(n.Children))
	for _, c := range n.Children {
		out = append(out, c.Name)
	}
	return out
}

// equalStrings compares two string slices.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// fixture is the tree used by the structural tests:
//
//	a/b/c
//	a/b/d
//	a/e/
//	f
func fixture() []Row {
	return []Row{
		{Key: "a/b/c", Bytes: 10, Modified: date(2026, 1, 2)},
		{Key: "a/b/d", Bytes: 20, Modified: date(2026, 3, 4)},
		{Key: "a/e/", Bytes: 5, Modified: date(2026, 2, 3)},
		{Key: "f", Bytes: 1, Modified: date(2025, 12, 31)},
	}
}

// TestBuildStructure checks the shape: nodes, names, parents, leaf flags and
// the full path of every node (no leading slash).
func TestBuildStructure(t *testing.T) {
	root := build(fixture())

	if root.Name != "" || root.Path != "" {
		t.Errorf("root Name/Path = %q/%q, want \"\"/\"\"", root.Name, root.Path)
	}
	if root.Leaf {
		t.Error("root is marked as a leaf")
	}
	if got, want := names(root), []string{"a", "f"}; !equalStrings(got, want) {
		t.Errorf("root children = %v, want %v", got, want)
	}

	a := child(root, "a")
	b := child(a, "b")
	e := child(a, "e")
	c := child(b, "c")
	d := child(b, "d")

	for _, tc := range []struct {
		node *Node
		path string
		leaf bool
	}{
		{a, "a", false},
		{b, "a/b", false},
		{c, "a/b/c", true},
		{d, "a/b/d", true},
		{e, "a/e", true}, // the trailing slash of "a/e/" must not create a node
		{child(root, "f"), "f", true},
	} {
		if tc.node == nil {
			t.Fatalf("%s: node not found", tc.path)
		}
		if tc.node.Path != tc.path {
			t.Errorf("%s: Path = %q, want %q", tc.path, tc.node.Path, tc.path)
		}
		if tc.node.Leaf != tc.leaf {
			t.Errorf("%s: Leaf = %t, want %t", tc.path, tc.node.Leaf, tc.leaf)
		}
	}

	// Every child must know its parent, otherwise the aggregation and the
	// similarity report would walk into nil.
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if c.Parent != n {
				t.Errorf("%q: Parent = %q, want %q", c.Path, c.Parent.Name, n.Name)
			}
			walk(c)
		}
	}
	walk(root)
}

// TestBuildAggregate checks Keys, Bytes, Newest and Oldest on every level.
func TestBuildAggregate(t *testing.T) {
	root := build(fixture())

	for _, tc := range []struct {
		path   string
		node   *Node
		keys   int
		bytes  int64
		newest time.Time
		oldest time.Time
	}{
		{"", root, 4, 36, date(2026, 3, 4), date(2025, 12, 31)},
		{"a", child(root, "a"), 3, 35, date(2026, 3, 4), date(2026, 1, 2)},
		{"a/b", child(child(root, "a"), "b"), 2, 30, date(2026, 3, 4), date(2026, 1, 2)},
		{"a/e", child(child(root, "a"), "e"), 1, 5, date(2026, 2, 3), date(2026, 2, 3)},
		{"f", child(root, "f"), 1, 1, date(2025, 12, 31), date(2025, 12, 31)},
	} {
		if tc.node == nil {
			t.Fatalf("%q: node not found", tc.path)
		}
		if tc.node.Keys != tc.keys {
			t.Errorf("%q: Keys = %d, want %d", tc.path, tc.node.Keys, tc.keys)
		}
		if tc.node.Bytes != tc.bytes {
			t.Errorf("%q: Bytes = %d, want %d", tc.path, tc.node.Bytes, tc.bytes)
		}
		if !tc.node.Newest.Equal(tc.newest) {
			t.Errorf("%q: Newest = %s, want %s", tc.path, tc.node.Newest, tc.newest)
		}
		if !tc.node.Oldest.Equal(tc.oldest) {
			t.Errorf("%q: Oldest = %s, want %s", tc.path, tc.node.Oldest, tc.oldest)
		}
	}
}

// TestBuildLeafAndParent covers a node that is a key itself and holds children:
// memory/goals and memory/goals/completed/goal/1 coexist.
func TestBuildLeafAndParent(t *testing.T) {
	root := build([]Row{
		{Key: "memory/goals", Bytes: 100, Modified: date(2026, 2, 1)},
		{Key: "memory/goals/completed/goal/1", Bytes: 10, Modified: date(2026, 1, 1)},
		{Key: "memory/goals/completed/goal/2", Bytes: 20, Modified: date(2026, 3, 1)},
	})

	goals := child(child(root, "memory"), "goals")
	if goals == nil {
		t.Fatal("memory/goals not found")
	}
	if !goals.Leaf {
		t.Error("memory/goals must be a leaf: a key ends exactly there")
	}
	if goals.Keys != 3 {
		t.Errorf("goals.Keys = %d, want 3 (its own key plus two below)", goals.Keys)
	}
	if goals.Bytes != 130 {
		t.Errorf("goals.Bytes = %d, want 130", goals.Bytes)
	}

	completed := child(goals, "completed")
	if completed == nil || completed.Keys != 2 || completed.Bytes != 30 {
		t.Fatalf("completed = %+v, want 2 keys and 30 bytes", completed)
	}
	if !completed.Newest.Equal(date(2026, 3, 1)) {
		t.Errorf("completed.Newest = %s, want 2026-03-01", completed.Newest)
	}
}

// TestBuildSkipsEmptySegments documents what happens to sloppy keys: "a//b",
// "a/b/" and "" must not produce a node with an empty name.
func TestBuildSkipsEmptySegments(t *testing.T) {
	root := build([]Row{
		{Key: "a//b", Bytes: 1},
		{Key: "a/b/", Bytes: 2},
		{Key: "", Bytes: 3},
	})

	if root.Leaf {
		t.Error("an empty key must not make the root a leaf")
	}
	if got, want := names(root), []string{"a"}; !equalStrings(got, want) {
		t.Fatalf("root children = %v, want %v", got, want)
	}
	a := child(root, "a")
	if got, want := names(a), []string{"b"}; !equalStrings(got, want) {
		t.Fatalf("a children = %v, want %v: an empty segment became a node", got, want)
	}
	b := child(a, "b")
	if b == nil || !b.Leaf || b.Path != "a/b" {
		t.Fatalf("a/b = %+v, want a leaf with path \"a/b\"", b)
	}
	if strings.Contains(b.Path, "//") || strings.HasSuffix(b.Path, "/") {
		t.Errorf("a/b: Path = %q, want a clean path", b.Path)
	}
}

// TestSortTree checks every ordering key and the tiebreaker: equal sizes must
// keep the name order produced by build, or the output would jump between runs.
func TestSortTree(t *testing.T) {
	// Two nodes of 100 B ("alpha", "beta") prove the stable tiebreaker.
	rows := []Row{
		{Key: "big/x", Bytes: 900, Modified: date(2026, 1, 1)},
		{Key: "mid/x", Bytes: 500, Modified: date(2026, 11, 1)},
		{Key: "beta/x", Bytes: 100, Modified: date(2026, 6, 1)},
		{Key: "alpha/x", Bytes: 100, Modified: date(2026, 6, 1)},
		{Key: "tiny/1", Bytes: 1, Modified: date(2026, 12, 1)},
		{Key: "tiny/2", Bytes: 1, Modified: date(2026, 12, 1)},
		{Key: "tiny/3", Bytes: 1, Modified: date(2026, 12, 1)},
	}

	for _, tc := range []struct {
		key  string
		want []string
	}{
		{"name", []string{"alpha", "beta", "big", "mid", "tiny"}},
		{"size", []string{"big", "mid", "alpha", "beta", "tiny"}},
		{"count", []string{"tiny", "alpha", "beta", "big", "mid"}},
		{"age", []string{"big", "alpha", "beta", "mid", "tiny"}},
	} {
		got := names(sortTree(build(rows), tc.key))
		if !equalStrings(got, tc.want) {
			t.Errorf("sortTree(%q) = %v, want %v", tc.key, got, tc.want)
		}
	}
}

// TestSortTreeDeep checks that sorting reaches the nested levels, not only the
// root, because the tree is read level by level.
func TestSortTreeDeep(t *testing.T) {
	root := sortTree(build([]Row{
		{Key: "a/small/x", Bytes: 1},
		{Key: "a/large/x", Bytes: 100},
	}), "size")

	if got, want := names(child(root, "a")), []string{"large", "small"}; !equalStrings(got, want) {
		t.Errorf("a children = %v, want %v", got, want)
	}
}

// TestBuildEmptyInput keeps the empty database honest: an empty tree, no panic.
func TestBuildEmptyInput(t *testing.T) {
	root := build(nil)
	if root == nil {
		t.Fatal("build(nil) returned nil")
	}
	if len(root.Children) != 0 || root.Keys != 0 || root.Bytes != 0 {
		t.Errorf("build(nil) = %+v, want an empty root", root)
	}
	if !root.Newest.IsZero() || !root.Oldest.IsZero() {
		t.Errorf("build(nil): Newest/Oldest = %s/%s, want zero times", root.Newest, root.Oldest)
	}
}

// TestBuildUnparsableTimeFallback checks that a row without a usable timestamp
// still counts and weighs, and does not drag Oldest to the zero time.
func TestBuildUnparsableTimeFallback(t *testing.T) {
	root := build([]Row{
		{Key: "a/x", Bytes: 7}, // Modified is the zero time
		{Key: "a/y", Bytes: 3, Modified: date(2026, 5, 5)},
	})

	a := child(root, "a")
	if a.Keys != 2 || a.Bytes != 10 {
		t.Errorf("a: Keys/Bytes = %d/%d, want 2/10", a.Keys, a.Bytes)
	}
	if !a.Newest.Equal(date(2026, 5, 5)) {
		t.Errorf("a.Newest = %s, want 2026-05-05", a.Newest)
	}
	if !a.Oldest.Equal(date(2026, 5, 5)) {
		t.Errorf("a.Oldest = %s, want 2026-05-05: a zero time must be ignored", a.Oldest)
	}
}
