// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
)

// similarGroup is one set of sibling branches that look like the same thing.
type similarGroup struct {
	parent string  // path of the common parent, "" for the root
	key    string  // the name they share after normalization
	kind   string  // "normalized", "typo" or "truncated"
	nodes  []*Node // the real siblings, biggest first
	keys   int     // leaves in the whole group
	bytes  int64   // value bytes in the whole group
}

// foldSegment lowercases a name and drops the separators, so
// "anytext-gui" and "anytext_gui" become comparable.
func foldSegment(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer("-", "", "_", "").Replace(s)
}

// normalizeSegment folds a name and strips what makes two spellings of the same
// thing differ: a trailing plural "s" and the word "run"/"runs".
// support, support-runs, support_run and support-run all become "support".
func normalizeSegment(s string) string {
	f := strings.TrimSuffix(foldSegment(s), "s") // goals -> goal, runs -> run
	for {
		trimmed := strings.TrimSuffix(f, "run")
		if trimmed == f || len(trimmed) < 4 {
			break // keep "run" itself and short names whole
		}
		f = trimmed
	}
	return f
}

// editDistanceAtMost1 reports whether a and b differ by one insertion, deletion
// or substitution. It walks the common prefix once and compares the tails.
func editDistanceAtMost1(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > 1 {
		return false
	}
	i := 0
	for i < len(b) && a[i] == b[i] {
		i++
	}
	if len(a) == len(b) {
		return a[i+1:] == b[i+1:] // substitution
	}
	return a[i+1:] == b[i:] // insertion in a
}

// dateLike matches the generated folder names of the store, which differ by one
// digit and would otherwise flood the typo report.
var dateLike = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// generated reports names that carry no meaning to compare: dates and numbers.
func generated(name string) bool {
	if dateLike.MatchString(name) {
		return true
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return name != ""
}

// similar walks the tree and returns the groups of sibling branches that look
// like the same thing, biggest first. Only siblings are compared: a node can
// collide with its neighbours, not with the whole tree.
func similar(root *Node) []similarGroup {
	var groups []similarGroup

	var walk func(n *Node)
	walk = func(n *Node) {
		if len(n.Children) > 1 {
			groups = append(groups, groupSiblings(n)...)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)

	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].bytes != groups[j].bytes {
			return groups[i].bytes > groups[j].bytes
		}
		return groups[i].key < groups[j].key
	})
	return groups
}

// groupSiblings finds the three kinds of sameness among the children of one
// node. Stronger signals claim a node first, so a pair is reported once.
func groupSiblings(parent *Node) []similarGroup {
	var groups []similarGroup
	used := make(map[*Node]bool)

	// 1. Same name after normalization.
	byNorm := make(map[string][]*Node)
	var order []string
	for _, c := range parent.Children {
		k := normalizeSegment(c.Name)
		if _, ok := byNorm[k]; !ok {
			order = append(order, k)
		}
		byNorm[k] = append(byNorm[k], c)
	}
	for _, k := range order {
		if nodes := byNorm[k]; len(nodes) > 1 {
			groups = append(groups, newSimilarGroup(parent.Path, k, "normalized", nodes))
			for _, n := range nodes {
				used[n] = true
			}
		}
	}

	// Only branches are worth comparing by name: a leaf is a date or an id.
	var cand []*Node
	for _, c := range parent.Children {
		if !used[c] && len(c.Children) > 0 && !generated(c.Name) {
			cand = append(cand, c)
		}
	}

	// 2. A typo: one edit apart. Greedy from the first (name-sorted) child, so
	// the result does not depend on map order.
	for i := 0; i < len(cand); i++ {
		if used[cand[i]] || shortName(cand[i].Name) {
			continue // "go" and "to" are one edit apart and mean nothing
		}
		group := []*Node{cand[i]}
		for j := i + 1; j < len(cand); j++ {
			if used[cand[j]] {
				continue
			}
			if editDistanceAtMost1(foldSegment(cand[i].Name), foldSegment(cand[j].Name)) {
				group = append(group, cand[j])
			}
		}
		if len(group) > 1 {
			for _, n := range group {
				used[n] = true
			}
			groups = append(groups, newSimilarGroup(parent.Path, foldSegment(cand[i].Name), "typo", group))
		}
	}

	// 3. A truncated name: one is a prefix of the other by one to three
	// characters. "s", "run" and "runs" are excluded: that is normalization.
	for i := 0; i < len(cand); i++ {
		if used[cand[i]] {
			continue
		}
		group := []*Node{cand[i]}
		for j := i + 1; j < len(cand); j++ {
			if used[cand[j]] || !truncatedPair(cand[i].Name, cand[j].Name) {
				continue
			}
			group = append(group, cand[j])
		}
		if len(group) > 1 {
			for _, n := range group {
				used[n] = true
			}
			groups = append(groups, newSimilarGroup(parent.Path, foldSegment(cand[i].Name), "truncated", group))
		}
	}

	return groups
}

// shortName reports names too short to compare by edit distance.
func shortName(name string) bool {
	return len([]rune(foldSegment(name))) < 6
}

// truncatedPair reports whether the folded names differ by a short tail, which
// is how a cut name looks: "anytext-gu" against "anytext-gui".
func truncatedPair(a, b string) bool {
	fa, fb := foldSegment(a), foldSegment(b)
	if len(fa) > len(fb) {
		fa, fb = fb, fa
	}
	if len(fa) < 6 || len(fb)-len(fa) > 3 {
		return false
	}
	rest, ok := strings.CutPrefix(fb, fa)
	if !ok {
		return false
	}
	switch rest {
	case "s", "run", "runs":
		return false // that is a spelling variant, not a cut
	}
	return true
}

// newSimilarGroup fills the totals of a group and orders its nodes by size.
func newSimilarGroup(parent, key, kind string, nodes []*Node) similarGroup {
	g := similarGroup{parent: parent, key: key, kind: kind, nodes: append([]*Node(nil), nodes...)}
	for _, n := range g.nodes {
		g.keys += n.Keys
		g.bytes += n.Bytes
	}
	sort.SliceStable(g.nodes, func(i, j int) bool {
		if g.nodes[i].Bytes != g.nodes[j].Bytes {
			return g.nodes[i].Bytes > g.nodes[j].Bytes
		}
		return g.nodes[i].Name < g.nodes[j].Name
	})
	return g
}

// findByPath returns the node with the exact path, or nil.
func findByPath(root *Node, p string) *Node {
	if p == "" {
		return root
	}
	if root.Path == p {
		return root
	}
	for _, c := range root.Children {
		if found := findByPath(c, p); found != nil {
			return found
		}
	}
	return nil
}

// renderSimilar writes the report: one block per group, biggest group first.
func renderSimilar(w io.Writer, groups []similarGroup) {
	if len(groups) == 0 {
		fmt.Fprintln(w, "similar: nothing found")
		return
	}

	spellings := 0
	for _, g := range groups {
		spellings += len(g.nodes)
	}
	fmt.Fprintf(w, "similar: %d groups, %d spellings\n", len(groups), spellings)

	for _, g := range groups {
		title := g.key
		if g.parent != "" {
			title = g.parent + "/" + g.key
		}
		fmt.Fprintf(w, "\n%s  (%s, %d spellings, %d keys, %s)\n",
			title, g.kind, len(g.nodes), g.keys, humanBytes(g.bytes))

		width := 0
		for _, n := range g.nodes {
			if len(n.Name) > width {
				width = len(n.Name)
			}
		}
		for _, n := range g.nodes {
			fmt.Fprintf(w, "  %-*s %6d %8s  %s\n", width, n.Name,
				n.Keys, humanBytes(n.Bytes), formatDate(n.Newest))
		}
	}
}

// formatDate prints the newest timestamp of a group entry as a plain date: a
// report about structure wants an absolute day, not "6w".
func formatDate(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Format("2006-01-02")
}
