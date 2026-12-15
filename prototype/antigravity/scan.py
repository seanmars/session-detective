# /// script
# requires-python = ">=3.11"
# ///
"""Feasibility prototype for the Antigravity source (task 3).

It opens every conversation DB read-only, decodes gen_metadata.data as raw protobuf,
and reports which fields can be extracted. It prints no conversation content.

    uv run prototype/antigravity/scan.py
"""

import sqlite3
import sys
from collections import Counter
from datetime import datetime
from pathlib import Path

SOURCES = {
    "antigravity-cli": Path.home() / ".gemini" / "antigravity-cli" / "conversations",
    "antigravity-ide": Path.home() / ".gemini" / "antigravity" / "conversations",
}
SENTINEL = 2**64 - 1


def varint(buf: bytes, i: int) -> tuple[int, int]:
    value = shift = 0
    while True:
        byte = buf[i]
        i += 1
        value |= (byte & 0x7F) << shift
        shift += 7
        if byte < 0x80:
            return value, i


def fields(buf: bytes) -> list[tuple[int, int, object]]:
    """Decode one protobuf message into (field number, wire type, value). Returns [] when it is not a message."""
    out, i = [], 0
    try:
        while i < len(buf):
            key, i = varint(buf, i)
            number, wire = key >> 3, key & 7
            if wire == 0:
                value, i = varint(buf, i)
            elif wire == 1:
                value, i = buf[i : i + 8], i + 8
            elif wire == 5:
                value, i = buf[i : i + 4], i + 4
            elif wire == 2:
                size, i = varint(buf, i)
                value, i = buf[i : i + size], i + size
            else:
                return []
            out.append((number, wire, value))
    except IndexError:
        return []
    return out


def first(msg: list, number: int, wire: int):
    return next((v for n, w, v in msg if n == number and w == wire), None)


def text(value) -> str:
    return value.decode("utf-8", "replace") if isinstance(value, bytes) else ""


def step_timestamps(conn: sqlite3.Connection) -> dict[str, int]:
    """Map response id -> unix seconds, from steps of type 15 (metadata.#1 = Timestamp, metadata.#9.#11 = response id)."""
    out = {}
    for (blob,) in conn.execute("SELECT metadata FROM steps WHERE step_type = 15 AND metadata IS NOT NULL"):
        meta = fields(blob)
        seconds = first(fields(first(meta, 1, 2) or b""), 1, 0)
        response_id = text(first(fields(first(meta, 9, 2) or b""), 11, 2))
        if seconds and response_id:
            out[response_id] = seconds
    return out


def main() -> None:
    sys.stdout.reconfigure(encoding="utf-8")
    rows = Counter()
    have = Counter()
    totals = Counter()
    models, labels, label_keys, ts_source = Counter(), Counter(), Counter(), Counter()
    seen_global: set[str] = set()
    by_day_model: dict[tuple[str, str], Counter] = {}
    dup_in_file = dup_across_files = 0

    for source, root in SOURCES.items():
        dbs = sorted(root.glob("*.db"))
        rows[f"{source} dbs"] = len(dbs)
        for db in dbs:
            try:
                conn = sqlite3.connect(f"file:{db.as_posix()}?mode=ro", uri=True)
                gens = conn.execute("SELECT idx, data FROM gen_metadata ORDER BY idx").fetchall()
                stamps = step_timestamps(conn)
                conn.close()
            except sqlite3.Error as exc:
                rows[f"{source} unreadable dbs"] += 1
                print(f"unreadable: {db.name}: {exc}")
                continue
            if gens:
                rows[f"{source} dbs with gen_metadata"] += 1

            seen_file: set[str] = set()
            for _idx, blob in gens:
                rows["gen_metadata rows"] += 1
                chat = fields(first(fields(blob), 1, 2) or b"")
                usage = fields(first(chat, 4, 2) or b"")
                if not usage:
                    rows["rows without usage"] += 1
                    continue

                response_id = text(first(usage, 11, 2))
                if response_id:
                    have["response id"] += 1
                    if response_id in seen_file:
                        dup_in_file += 1
                        continue
                    if response_id in seen_global:
                        dup_across_files += 1
                        continue
                    seen_file.add(response_id)
                    seen_global.add(response_id)
                rows["requests after dedup"] += 1

                tok = {
                    "input": first(usage, 2, 0),
                    "output_total": first(usage, 3, 0),
                    "cache_write": first(usage, 4, 0),
                    "cache_read": first(usage, 5, 0),
                    "thinking": first(usage, 9, 0),
                    "response": first(usage, 10, 0),
                }
                for name, value in tok.items():
                    if value is not None:
                        have[name] += 1
                        totals[name] += value
                if (tok["output_total"] or 0) == (tok["thinking"] or 0) + (tok["response"] or 0):
                    have["output_total == thinking + response"] += 1

                model = text(first(chat, 19, 2))
                label = text(first(chat, 21, 2))
                if model:
                    have["model (#19)"] += 1
                if label:
                    have["display label (#21)"] += 1
                models[model or "(none)"] += 1
                labels[label or "(none)"] += 1

                kv = {}
                for number, wire, value in chat:
                    if number == 20 and wire == 2:
                        pair = fields(value)
                        kv[text(first(pair, 1, 2))] = text(first(pair, 2, 2))
                label_keys.update(kv.keys())
                if kv.get("request_id"):
                    have["request_id label"] += 1
                if kv.get("parent_cascade_id"):
                    have["parent_cascade_id label (subagent)"] += 1

                timing = fields(first(chat, 9, 2) or b"")
                direct = first(fields(first(timing, 4, 2) or b""), 1, 0)
                if direct:
                    seconds, origin = direct, "chatModel.#9.#4"
                elif response_id in stamps:
                    seconds, origin = stamps[response_id], "steps by response id"
                else:
                    seconds, origin = None, "none"
                if first(timing, 2, 0) == SENTINEL:
                    have["#9.#2 sentinel (agy >= 1.1.18 layout)"] += 1
                ts_source[origin] += 1

                day = datetime.fromtimestamp(seconds).strftime("%Y-%m-%d") if seconds else "unknown"
                bucket = by_day_model.setdefault((day, model or label or "(none)"), Counter())
                for name in ("input", "response", "thinking", "cache_write", "cache_read"):
                    bucket[name] += tok[name] or 0

    n = rows["requests after dedup"]
    print("counts:")
    for key, value in rows.items():
        print(f"  {key}: {value}")
    print(f"  duplicate response ids in one file: {dup_in_file}, across files: {dup_across_files}")
    print(f"\nfield availability over {n} requests:")
    for key, value in have.items():
        print(f"  {key:42s} {value:6d}  ({100 * value / n if n else 0:.1f}%)")
    print("\ntimestamp source:", dict(ts_source))
    print("\ntoken totals:", dict(totals))
    print("\nmodel (#19) values:", models.most_common(25))
    print("\ndisplay label (#21) values:", labels.most_common(25))
    print("\nlabel keys (#20):", sorted(label_keys))
    print("\nlast 10 day/model rows (local time): input / response / thinking / cache_write / cache_read")
    for key in sorted(by_day_model)[-10:]:
        b = by_day_model[key]
        print(f"  {key[0]}  {key[1]:36s} {b['input']:9d} {b['response']:8d} {b['thinking']:8d} {b['cache_write']:9d} {b['cache_read']:10d}")


if __name__ == "__main__":
    main()
