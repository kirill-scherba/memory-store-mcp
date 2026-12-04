// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	appName    = "memtree" // used in usage and --version: the binary name, not a title
	appVersion = "0.1.0"
)

// Row represents a single row in the memory database
type Row struct {
	Key      string    // S3-like key, "/" separates segments
	Bytes    int64     // length of the stored value
	Modified time.Time // zero when the timestamp could not be parsed
	Checksum string
}

// Node represents a node in the memory tree
type Node struct {
	Name     string // segment: "memory", "project", …
	Path     string // full path: "memory/project" — очень упростит рендер и --similar
	Keys     int    // leaves under it, including itself
	Bytes    int64
	Newest   time.Time
	Oldest   time.Time
	Leaf     bool    // a key ends exactly here
	Children []*Node // sorted by name after Build
	Parent   *Node
}

// branch is one rendered line of the tree.
type branch struct {
	path   string    // full path, for machines
	level  int       // depth below the root, for machines
	indent string    // connectors of the ancestors
	conn   string    // connector of this node
	label  string    // node name, "*" when the node is a key itself
	keys   int       // leaves below it
	bytes  int64     // value bytes below it
	newest time.Time // newest value below it
	oldest time.Time // oldest value below it
	leaf   bool      // the node is a key itself
	cut    bool      // children exist but fall outside the visible depth
	stale  bool      // nothing below it was written within the stale threshold
}

// config holds the configuration for the application
type config struct {
	db       string        // database file path
	depth    int           // levels below root (0 = unlimited)
	sort     string        // sort keys by (size|count|age)
	minBytes int64         // hide branches smaller than this
	stale    time.Duration // mark branches not written for longer than this
	staleStr string        // original string for stale
	similar  bool          // report sibling branches that look alike instead of the tree
	json     bool          // print JSON instead of the tree
	version  bool          // print the version and exit
	prefix   string        // subtree to start from, from the single positional argument
}

// parseAge parses "90d", "6w", "6mo" or "1y" into a duration. Only whole
// numbers are accepted: a threshold is a decision, not a measurement.
func parseAge(s string) (time.Duration, error) {
	const day = 24 * time.Hour
	for _, u := range []struct {
		suffix string
		unit   time.Duration
	}{
		{"mo", 30 * day}, // before the single letters, "mo" ends with "o"
		{"d", day},
		{"w", 7 * day},
		{"y", 365 * day},
	} {
		if !strings.HasSuffix(s, u.suffix) {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(s, u.suffix))
		if err != nil {
			return 0, fmt.Errorf("invalid age %q: a number is expected before %q", s, u.suffix)
		}
		if n <= 0 {
			return 0, fmt.Errorf("invalid age %q: must be positive", s)
		}
		return time.Duration(n) * u.unit, nil
	}
	return 0, fmt.Errorf("invalid age %q: use 90d, 6w, 6mo or 1y", s)
}

// parseArgs parses command-line arguments and returns a config struct
func parseArgs(argv []string) (c config, err error) {

	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.BoolVar(&c.version, "version", false, "print version and exit")

	fs.StringVar(&c.db, "db", "", "database file")
	fs.IntVar(&c.depth, "depth", 2, "levels below root (0 = unlimited)")
	fs.StringVar(&c.sort, "sort", "size", "sort keys by (name|size|count|age)")
	fs.Int64Var(&c.minBytes, "min-bytes", 0, "hide branches smaller than N bytes")
	fs.StringVar(&c.staleStr, "stale", "", "mark branches not written for 90d, 6w, 6mo or 1y")
	fs.BoolVar(&c.similar, "similar", false, "report sibling branches that look like the same thing")
	fs.BoolVar(&c.json, "json", false, "print JSON instead of the tree")
	if err = fs.Parse(argv); err != nil {
		return
	}

	// An optional single path starts the tree (or the similarity report) lower.
	// Flags must come before it: the standard flag package stops at the first
	// positional argument.
	if fs.NArg() > 1 {
		return c, fmt.Errorf("flags must come before the path: unexpected %q", fs.Arg(1))
	}
	if fs.NArg() == 1 {
		c.prefix = strings.TrimSuffix(fs.Arg(0), "/")
	}

	// Parse the stale duration if provided
	if c.staleStr != "" {
		if c.stale, err = parseAge(c.staleStr); err != nil {
			return c, err
		}
	}

	// Validate the sort option
	switch c.sort {
	case "name", "size", "count", "age":
	default:
		return c, fmt.Errorf("unknown sort %q: name, size, count or age", c.sort)
	}

	// Check if --db flag is provided
	if c.db == "" {
		// If not provided, check the MEMORY_DB environment variable
		c.db = os.Getenv("MEMORY_DB")
	}
	// If still empty, set a default path
	if c.db == "" {
		c.db = defaultDBPath()
	}

	return
}

// defaultDBPath returns the default database path
func defaultDBPath() (configDir string) {

	// Get default config directory for the user
	configDir, err := os.UserConfigDir()
	if err != nil {
		// fallback to temp directory if UserConfigDir fails
		configDir = os.TempDir()
	}

	configDir = fmt.Sprintf("%s/teonet/anytext/memory/memory.db", configDir)

	return configDir
}

// loadRows loads rows from the SQLite database at the given path. The second
// result counts rows whose timestamp could not be parsed; they are kept, with a
// zero Modified time, so that nothing disappears from the tree silently.
func loadRows(path string) (r []Row, bad int, err error) {

	// Open the SQLite database in read-only mode with a busy timeout
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, 0, fmt.Errorf("open %s: %w", path, err)
	}
	defer db.Close()

	// One read transaction gives a consistent snapshot: the count and the rows are
	// then guaranteed to describe the same state, even while the store is written.
	tx, err := db.Begin()
	if err != nil {
		return nil, 0, fmt.Errorf("begin %s: %w", path, err)
	}
	defer tx.Rollback() //nolint:errcheck // no writes, rollback after commit is a no-op

	// The tree must cover the whole table, so remember its size for the check below
	var total int
	if err = tx.QueryRow(`SELECT count(*) FROM kv_data`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count %s: %w", path, err)
	}

	// Query the database for key, value length, modified time, and checksum
	rows, err := tx.Query(`SELECT key, COALESCE(length(value), 0), modified_at, checksum FROM kv_data`)
	if err != nil {
		return nil, 0, fmt.Errorf("query %s: %w", path, err)
	}
	defer rows.Close()

	// Iterate over the rows and scan the results into Row structs
	for rows.Next() {
		var row Row
		var modified string
		if err := rows.Scan(&row.Key, &row.Bytes, &modified, &row.Checksum); err != nil {
			return nil, 0, fmt.Errorf("scan %s: %w", path, err)
		}
		if row.Modified, err = parseTimestamp(modified); err != nil {
			bad++ // kept with a zero time: the row still counts and weighs
		}
		r = append(r, row)
	}
	// Check for any errors encountered during iteration
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate %s: %w", path, err)
	}

	// A short read is not a normal state: either the schema moved or the query
	// stopped early, and a tree built from it would lie without saying so.
	if len(r) != total {
		return nil, 0, fmt.Errorf("%s: read %d rows, table has %d", path, len(r), total)
	}

	if err = tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit %s: %w", path, err)
	}

	return r, bad, nil
}

// parseTimestamp accepts the RFC 3339 timestamps written by current versions and
// the legacy "2006-01-02 15:04:05" form kept by old rows.
func parseTimestamp(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unparsable timestamp %q", s)
}

// build constructs a tree of Nodes from the given rows. Children are sorted by
// name (deterministic result) and aggregates are computed, so the returned tree
// is ready to render.
func build(rows []Row) *Node {

	root := &Node{}

	for _, row := range rows {
		if row.Key == "" {
			continue // an empty key is not a path
		}
		node := root
		for segment := range strings.SplitSeq(row.Key, "/") {
			if segment == "" {
				continue // "a/b/" or "a//b": an empty segment is not a node
			}
			child := findChild(node, segment)
			if child == nil {
				child = &Node{
					Name:   segment,
					Path:   path.Join(node.Path, segment),
					Parent: node,
				}
				node.Children = append(node.Children, child)
			}
			node = child
		}
		// The key ends here: the node owns these numbers, its children add theirs
		node.Leaf = true
		node.Bytes = row.Bytes
		node.Newest = row.Modified
		node.Oldest = row.Modified
	}

	sortByName(root)
	aggregate(root)

	return root
}

// findChild returns the child with the given name, or nil.
func findChild(node *Node, name string) *Node {
	for _, child := range node.Children {
		if child.Name == name {
			return child
		}
	}
	return nil
}

// sortByName orders every level alphabetically.
func sortByName(n *Node) {
	sort.Slice(n.Children, func(i, j int) bool { return n.Children[i].Name < n.Children[j].Name })
	for _, child := range n.Children {
		sortByName(child)
	}
}

// aggregate computes Keys, Bytes, Newest and Oldest over every subtree. A node
// may hold its own key, so build seeds those fields and this pass only adds the
// children: call it exactly once per tree.
func aggregate(n *Node) {
	for _, child := range n.Children {
		aggregate(child)
		n.Bytes += child.Bytes
		n.Keys += child.Keys
		if child.Newest.After(n.Newest) {
			n.Newest = child.Newest
		}
		if !child.Oldest.IsZero() && (n.Oldest.IsZero() || child.Oldest.Before(n.Oldest)) {
			n.Oldest = child.Oldest
		}
	}
	if n.Leaf {
		n.Keys++
	}
}

// collect appends the visible lines of the subtree to out. A node that holds no
// children is a single key and is not printed as a line, except at the top
// level, where every namespace must stay visible. left is the number of levels
// still allowed, 0 means no limit.
// func collect(n *Node, indent, conn string, isTop bool, left int, out *[]branch) {
func collect(n *Node, indent, conn string, isTop bool, left, level int, o renderOpts, out *[]branch) {
	if o.minBytes > 0 && n.Bytes < o.minBytes {
		return // too small to be worth a line
	}
	b := branch{
		path:   n.Path,
		level:  level,
		indent: indent,
		conn:   conn,
		label:  n.Name,
		keys:   n.Keys,
		bytes:  n.Bytes,
		newest: n.Newest,
		oldest: n.Oldest,
		leaf:   n.Leaf,
		stale:  o.stale > 0 && !n.Newest.IsZero() && o.now.Sub(n.Newest) > o.stale,
	}
	if n.Leaf {
		b.label += "*"
	}
	*out = append(*out, b)

	if len(n.Children) == 0 {
		return
	}
	if left == 1 {
		(*out)[len(*out)-1].cut = true
		return
	}

	next := indent
	if !isTop {
		if conn == "├── " {
			next += "│   "
		} else {
			next += "    "
		}
	}
	if left > 0 {
		left--
	}
	for _, child := range n.Children {
		if len(child.Children) == 0 {
			continue // a key is a number in Keys, not a line of its own
		}
		c := "├── "
		if child == n.Children[len(n.Children)-1] {
			c = "└── "
		}
		collect(child, next, c, false, left, level+1, o, out)
	}
}

// renderOpts carries what the formatter needs; it is filled from config by the
// caller, so the renderer never learns about flags.
type renderOpts struct {
	depth    int
	minBytes int64
	stale    time.Duration
	now      time.Time
}

// render writes the tree as aligned columns. The whole prefix (indent,
// connector and name) is padded to one width, so the numbers line up even
// though the branches start at different depths.
// visible lists the lines the tree would print: the same depth, filter and
// threshold the text renderer uses.
func visible(root *Node, o renderOpts) []branch {
	var lines []branch
	for _, child := range root.Children {
		collect(child, "", "", true, o.depth, 0, o, &lines)
	}
	return lines
}

func render(w io.Writer, root *Node, o renderOpts) {
	lines := visible(root, o)

	width := 0
	for _, b := range lines {
		if n := len(b.indent) + len(b.conn) + len(b.label); n > width {
			width = n
		}
	}
	for _, b := range lines {
		mark := ""
		if b.stale {
			mark = "  stale"
		}
		if b.cut {
			mark += " …"
		}
		prefix := b.indent + b.conn + b.label
		fmt.Fprintf(w, "%-*s %6d %8s %6s%s\n", width, prefix,
			b.keys, humanBytes(b.bytes), formatAge(o.now, b.newest), mark)
	}
}

// humanBytes formats a byte count with a binary unit: "5.7 MB", "888 KB".
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 3 {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	if v < 10 {
		return fmt.Sprintf("%.1f %cB", v, "KMGT"[exp])
	}
	return fmt.Sprintf("%.0f %cB", v, "KMGT"[exp])
}

// formatAge describes how old the newest value below a node is.
func formatAge(now, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < 24*time.Hour:
		return "today"
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d < 56*24*time.Hour:
		return fmt.Sprintf("%dw", int(d.Hours()/24/7))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo", int(d.Hours()/24/30))
	default:
		return fmt.Sprintf("%dy", int(d.Hours()/24/365))
	}
}

// sortTree orders every level by the requested key. build has already put the
// children in name order, and SliceStable keeps it as the tiebreaker, so equal
// sizes still come out in a fixed order.
func sortTree(n *Node, key string) *Node {
	for i, c := range n.Children {
		n.Children[i] = sortTree(c, key)
	}
	switch key {
	case "name":
		// build already put the children in name order; nothing to reorder
	case "count":
		sort.SliceStable(n.Children, func(i, j int) bool { return n.Children[i].Keys > n.Children[j].Keys })
	case "age":
		sort.SliceStable(n.Children, func(i, j int) bool { return n.Children[i].Newest.Before(n.Children[j].Newest) })
	default: // size
		sort.SliceStable(n.Children, func(i, j int) bool { return n.Children[i].Bytes > n.Children[j].Bytes })
	}

	return n
}

func main() {

	// Parse command-line arguments
	cfg, err := parseArgs(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return // the flag package has already printed the usage
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Version needs no database: answer it before touching the store
	if cfg.version {
		fmt.Printf("%s v%s\n", appName, appVersion)
		return
	}

	// Load rows from the database
	rows, bad, err := loadRows(cfg.db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading rows: %v\n", err)
		os.Exit(1)
	}
	if bad > 0 {
		fmt.Fprintf(os.Stderr, "Warning: %d rows with unparsable timestamp\n", bad)
	}

	tree := build(rows)

	if cfg.prefix != "" {
		start := findByPath(tree, cfg.prefix)
		if start == nil {
			fmt.Fprintf(os.Stderr, "Error: no such path in the store: %s\n", cfg.prefix)
			os.Exit(1)
		}
		tree = start
	}

	opts := renderOpts{
		depth:    cfg.depth,
		minBytes: cfg.minBytes,
		stale:    cfg.stale,
		now:      time.Now(),
	}

	if cfg.similar {
		groups := similar(tree)
		if cfg.json {
			err = renderSimilarJSON(os.Stdout, groups)
		} else {
			renderSimilar(os.Stdout, groups)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	tree = sortTree(tree, cfg.sort)
	if cfg.json {
		err = renderJSON(os.Stdout, tree, opts)
	} else {
		render(os.Stdout, tree, opts)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
