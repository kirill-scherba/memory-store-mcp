// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"encoding/json"
	"io"
	"time"
)

// treeEntry is one branch as machines see it: the same set of lines the text
// renderer prints, without the drawing.
type treeEntry struct {
	Path   string `json:"path"`
	Depth  int    `json:"depth"`
	Keys   int    `json:"keys"`
	Bytes  int64  `json:"bytes"`
	Oldest string `json:"oldest,omitempty"`
	Newest string `json:"newest,omitempty"`
	Leaf   bool   `json:"leaf"`            // the node is a key itself
	Stale  bool   `json:"stale,omitempty"` // nothing below it was written recently
	Cut    bool   `json:"cut,omitempty"`   // children exist but are hidden by --depth
}

// similarEntry is one group of sibling branches that look alike.
type similarEntry struct {
	Parent    string        `json:"parent"`
	Key       string        `json:"key"`
	Kind      string        `json:"kind"`
	Keys      int           `json:"keys"`
	Bytes     int64         `json:"bytes"`
	Spellings []similarNode `json:"spellings"`
}

// similarNode is one real branch inside a group.
type similarNode struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Keys   int    `json:"keys"`
	Bytes  int64  `json:"bytes"`
	Newest string `json:"newest,omitempty"`
}

// renderJSON writes the tree as a flat array: a consumer rebuilds the hierarchy
// from the paths, and the array survives a diff between two runs.
func renderJSON(w io.Writer, root *Node, o renderOpts) error {
	entries := make([]treeEntry, 0, 64)
	for _, b := range visible(root, o) {
		e := treeEntry{
			Path:   b.path,
			Depth:  b.level,
			Keys:   b.keys,
			Bytes:  b.bytes,
			Leaf:   b.leaf,
			Stale:  b.stale,
			Cut:    b.cut,
			Oldest: formatTimestamp(b.oldest),
			Newest: formatTimestamp(b.newest),
		}
		entries = append(entries, e)
	}
	return writeJSON(w, entries)
}

// renderSimilarJSON writes the similarity report as an array of groups.
func renderSimilarJSON(w io.Writer, groups []similarGroup) error {
	entries := make([]similarEntry, 0, len(groups))
	for _, g := range groups {
		e := similarEntry{
			Parent: g.parent,
			Key:    g.key,
			Kind:   g.kind,
			Keys:   g.keys,
			Bytes:  g.bytes,
		}
		for _, n := range g.nodes {
			e.Spellings = append(e.Spellings, similarNode{
				Path:   n.Path,
				Name:   n.Name,
				Keys:   n.Keys,
				Bytes:  n.Bytes,
				Newest: formatTimestamp(n.Newest),
			})
		}
		entries = append(entries, e)
	}
	return writeJSON(w, entries)
}

// writeJSON marshals v with indentation, so the output is readable in a diff as
// well as by a program.
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// formatTimestamp prints a full RFC 3339 timestamp for machines. A zero time is
// an empty string, so omitempty hides it.
func formatTimestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
