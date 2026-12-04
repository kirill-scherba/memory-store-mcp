# memtree — a tree inspector for the memory store

Implemented 2026-12-04 on branch `feat/memtree`, target `cmd/memtree`.

Status: the whole specification below is built — tree, `--sort`, `--min-bytes`, `--stale`,
`--similar`, `--json`, `--version`, optional path prefix — with 34 unit tests and golden files in
`cmd/memtree/testdata/`. Installed as `~/go/bin/memtree`; announced to every agent in
`~/.config/opencode/AGENTS.md`, section 7. Not exposed as an MCP tool: see "Why not MCP" at the end.

The section "Why" below is the original case for writing it, kept as the record of what the tool
was expected to find. On the live store it found 63 groups / 134 spellings of like-named branches and
6 933 keys / 2.5 MB untouched for 90+ days.

## Why

The live anytext database holds **14 464 keys / 5.7 MB of values** (70 MB file, 16 MB WAL,
42 MB vector index). Nothing in the toolset shows its shape, and the shape is the problem:

- **`support` has 124 spellings in 34 parent paths.** 914 keys / 364 KB are scattered over
  `memory/project/anytext/support/runs/…`, `…/support-runs/…`, `…/support/run-…`,
  `…/support_…`, `memory/anytext/support/runs/…`, `memory/projects/anytext/support/…`,
  `memory/{support,runs,run,log,operations}/…`, plus typos: `memory/project/anystext/support/`
  and `memory/project/anytext-gu/support-`. One support run is written to three places at
  once; each writer looks for its own key, each reader for another. That is silent data loss.
- **`orchestrator/registry` appends instead of upserting.** 1 320 keys, 543 unique prefixes,
  numeric suffixes `/1 /2 /26 /30`, last write 2026-10-20. 709 KB of duplicates in a dead branch.
- **`memory/auto` is unreadable by name.** 3 138 keys / 888 KB named
  `memory/auto/2026-11-18/44c6d53d` — a third of the store, reachable only by embedding.
- 49 checksum-duplicate groups (98 keys) — the smallest of the problems.

`memory_list` answers none of this: 14 464 alphabetical lines hide that `support` appears
914 times between `suggest` and `session`. A tree with sizes and dates puts the 34 `support*`
nodes on one screen, and `anystext` next to `anytext` becomes obvious because they are neighbours.

## Deliverable

A standalone binary, no MCP, no cobra, no new dependencies:

```
cmd/memtree/
    main.go        flags, DB open, output
    tree.go        pure model: Build, Sort, aggregation, similarity   <- the interesting part
    tree_test.go
    render.go      byte/age formatting + tree drawing                <- the pretty part
    render_test.go
```

`modernc.org/sqlite` is already in `go.mod`, so `database/sql` + that driver is enough.
`main.go` stays thin; everything worth testing lives in `tree.go` and `render.go` behind
pure functions — no `os.Exit`, no globals, no clock reads inside them.

## Data it reads

Exactly one query:

```sql
SELECT key, length(value), modified_at, checksum FROM kv_data;
```

- `key` — S3-like flat string, `/` is the separator. A key ending in `/` is itself a folder
  marker (rare here).
- `modified_at` — RFC 3339 (`2026-12-04T06:22:31Z`) in new rows, legacy
  `2006-01-02 15:04:05` in old ones. Parse both. Unparsable → zero time, do not fail: count
  the rows and print `N rows with unparsable timestamp` in the footer.
- Open **read-only**, the store may be running in WAL mode:
  `file:<path>?mode=ro&_pragma=busy_timeout(5000)`.
- DB path: `--db`, else `$MEMORY_DB`, else `~/.config/teonet/anytext/memory/memory.db`.

## Tree semantics

- A node is one path segment. Children are addressed by segment.
- A key's last segment is a **leaf** (it carries bytes, timestamp, checksum).
- Every node aggregates over all leaves below it: `Keys`, `Bytes`, `Newest`, `Oldest`.
- A node can be a leaf **and** a parent: `memory/goals` and `memory/goals/completed/…` coexist.
- The root is the artificial node `""`; its children are the top segments
  (`memory`, `session`, `orchestrator`, `config`, …).
- Sorting: folders first, then by the chosen key.

## CLI

```
memtree [flags]

  --db PATH        database file (default: $MEMORY_DB, then the anytext store)
  --depth N        levels below root to show (default 2, 0 = unlimited)
  --sort KEY       name | size | count | age (default: size, biggest first)
  --min-bytes N    hide nodes with fewer bytes than N
  --stale DUR      mark nodes whose newest leaf is older than DUR (90d, 6mo)
  --similar        group branch names by normalized form (see below)
  --json           machine-readable output instead of the tree
```

Exit code 0 on success, 1 on a database error. The tool never writes anything.

### Sample

Illustrative, not real numbers:

```
$ memtree --depth 2 --stale 90d

memory                                      13 902    5.4 MB     today
├── project                                  8 301    3.9 MB     today
│   └── memory-store                         7 945    3.3 MB      12d
├── auto                                     3 138    888 KB      7mo  stale
├── mail                                       581    140 KB       6d
└── technical                                  133     71 KB      3mo  stale
orchestrator                                 1 323    709 KB      3mo  stale
└── registry                                 1 323    709 KB      3mo  stale
session                                        424    261 KB     today
```

`--depth 0` prints the whole thing — that is the "show me everything" mode and it is allowed
to be long.

## `--similar`: the reason this tool is worth writing

Normalize every branch name and group the ones that collide:

1. lowercase;
2. drop the separators `-` and `_`;
3. drop a trailing `s` and the words `runs` / `run` — they all mean "runs of a thing";
4. keep the remaining path, compare the normalized string.

Report as groups, biggest group first, with the real branch paths, key counts and byte sizes:

```
similar: 6 groups

anytext/support  (9 spellings, 914 keys, 364 KB)
  memory/project/anytext/support/runs      179 keys   68 KB   2026-12-04
  memory/project/anytext/support-runs      175 keys   73 KB   2026-12-04
  memory/project/anytext/support/run-       50 keys   19 KB   2026-12-04
  memory/project/anytext/support_            5 keys    2 KB   2026-11-20
  memory/project/anystext/support            ?        ?       ?      <- typo
  memory/project/anytext-gu/support-         ?        ?       ?      <- truncated
```

Acceptance on the live database: `memtree --similar` shows the `anystext` and `anytext-gu`
spellings and the three run paths in one group.

This is the only part with real algorithmic content: normalization, grouping, stable ordering
and a readable report. Do it after the plain tree works, on top of the same model.

## Formatting rules

- **bytes**: base 1024 — `0 B`, `999 B`, `1.5 KB`, `5.7 MB`; one decimal below 10 units,
  none above.
- **age**: from *now*, injected as a parameter — tests must not depend on the clock.
  `today`, `3d`, `6w`, `11mo` (weeks up to 8, then months, then years).
- **connectors**: `├── `, `└── `, `│   `, `    `; the last child uses `└── `.
- **columns**: name padded to the widest visible name, `Keys` right in 6, `Bytes` right in 8,
  `Age` right in 6, then `stale` when the flag fires.
- No color in version one.

## Tests that must be green

1. `Build` over `a/b/c`, `a/b/d`, `a/e/`, `f` — structure and parent links.
2. Aggregation of `Keys`, `Bytes`, `Newest`, `Oldest` on every level.
3. A node that is both leaf and parent (`memory/goals` + `memory/goals/completed/x`).
4. `humanBytes`: `0`, `1023`, `1024`, `1536`, `10*1024`, `5.7*1024*1024`.
5. `formatAge` against a fixed `now`.
6. Render golden string for a 6-key fixture with a fixed `now` (one multi-line compare).
7. Unparsable timestamp: no panic, counted in the footer.
8. `--depth 2` on a 4-level fixture prints exactly the expected lines.
9. `normalize("memory/project/anytext/support-runs")` ==
   `normalize("memory/project/anytext/support/runs/")` — and the typo `anystext` does **not**
   match `anytext` unless you decide it should (then say so in a test by name).

## Do not

- Do not touch `memory/`, the MCP tool list, `cmd/memory-cli`, or the database. Read-only.
- Do not add cobra; `flag` from the standard library is enough for six flags.
- Do not let the renderer build the tree; if the tree cannot be tested without drawing it,
  the split is wrong.

## After the first version works

- `memtree --duplicates` — group leaves by `checksum`.
- `memtree --empty` — leaves with a 0-byte value.
- `memtree memory/project/` — start at a prefix instead of the root.
- Then the three cleanups the tool exposes (normalize `support`, fix registry upsert,
  retention for `auto`) become their own tasks.

## Definition of done

`go vet ./cmd/memtree` clean, `go test ./cmd/memtree` green, and on the live database
`memtree --similar` shows the `support` mess with the typos, without a single hand-written
SQL query.

## Why not MCP

`memtree` stays a CLI. The reasons are structural, not stylistic:

- **The consumer is a person at a terminal, not a model.** The value is one screen with columns
  and a `stale` marker; through MCP that screen arrives as JSON in a tool result, and the model
  spends tokens re-printing it.
- **Volume.** `--depth 0` is 2 165 lines and `--json --depth 2` is 70 objects the store grows into
  thousands. An MCP tool result of that size either overflows the context or gets truncated in the
  middle of a path, which is worse than not answering.
- **It reads the schema directly.** The tool depends on `kv_data(key, value, modified_at,
  checksum)`, which is keyvalembd's private layout, not the MCP contract. Inside the server that
  coupling would be invisible; in a separate binary a schema change breaks one tool loudly.
- **Read-only is enforceable only from outside.** The server owns the database and can migrate it;
  `memtree` opens `mode=ro` and has no code that writes. A "tool of the same server" cannot make
  that promise.

What *would* belong in MCP is a question the tree answers rather than a copy of it: `memory_shape`
(one aggregate line per namespace: keys, bytes, newest), or `memory_duplicates <prefix>` returning
groups of like-named keys. Both are small results, both take their answer from the same `Build`
model, and both are useful to an agent in the middle of a session. The tree rendering stays here.
