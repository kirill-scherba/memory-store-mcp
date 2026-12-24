#!/usr/bin/env python3
"""Backfill the author of existing memory records.

Every record saved after the author change carries "author" in its JSON value.
Older records have none; without it an agent reads someone else's event and tells
it as its own. The author is derived from the key path where the path says it
for certain (memory/user/<who>/..., memory/agent/<who>/..., memory/belochka/...,
memory/baron/...); everything else becomes "unknown" — a guess is worse than a
blank, and the record says so.

Dry run by default: pass --apply to write. A copy of the database is made next
to it before writing (sqlite backup API, safe while AnyText holds the DB).
"""

import argparse
import hashlib
import json
import os
import sqlite3
import sys
import time

DEFAULT_DB = os.path.expanduser("~/.config/teonet/anytext/memory/memory.db")

# Key prefixes whose path names the author without doubt.
AUTHORED_AGENTS = {"baron", "belochka", "svetik", "manager", "master", "colleague"}


def author_for(key: str) -> str:
    parts = key.split("/")
    if len(parts) >= 3 and parts[0] == "memory":
        if parts[1] == "user" and parts[2]:
            return parts[2]
        if parts[1] in ("agent", "agents") and parts[2] in AUTHORED_AGENTS:
            return parts[2]
        if parts[1] == "belochka":
            return "belochka"
        if parts[1] == "baron":
            return "baron"
    return "unknown"


def backup(db_path: str) -> str:
    out_dir = os.path.join(os.path.dirname(db_path), "backups")
    os.makedirs(out_dir, exist_ok=True)
    out = os.path.join(out_dir, time.strftime("%Y-%m-%d-%H%M%S") + "-before-author-backfill.db")
    src = sqlite3.connect(db_path)
    dst = sqlite3.connect(out)
    with dst:
        src.backup(dst)
    dst.close()
    src.close()
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("db", nargs="?", default=DEFAULT_DB)
    ap.add_argument("--apply", action="store_true", help="write the changes (default: dry run)")
    args = ap.parse_args()

    con = sqlite3.connect(f"file:{args.db}?mode=ro", uri=True)
    rows = con.execute("select key, value from kv_data where key like 'memory/%'").fetchall()
    con.close()

    stat = {}
    todo = []
    for key, raw in rows:
        if key.endswith("/"):
            continue
        try:
            value = json.loads(raw)
        except Exception:
            stat["skipped-not-json"] = stat.get("skipped-not-json", 0) + 1
            continue
        if not isinstance(value, dict):
            stat["skipped-not-object"] = stat.get("skipped-not-object", 0) + 1
            continue
        if value.get("author"):
            stat["already"] = stat.get("already", 0) + 1
            continue
        author = author_for(key)
        stat[author] = stat.get(author, 0) + 1
        value["author"] = author
        todo.append((json.dumps(value, ensure_ascii=False).encode(), key))

    for k in sorted(stat):
        print(f"{k}: {stat[k]}")
    print(f"to update: {len(todo)}")
    if not args.apply:
        print("dry run — pass --apply to write")
        return 0

    saved = backup(args.db)
    print(f"backup: {saved}")

    con = sqlite3.connect(args.db)
    with con:
        for blob, key in todo:
            con.execute(
                "update kv_data set value = ?, checksum = ? where key = ?",
                (blob, hashlib.md5(blob).hexdigest(), key),
            )
    con.close()
    print(f"updated: {len(todo)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
