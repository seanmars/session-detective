# /// script
# requires-python = ">=3.11"
# ///
"""Build one golden-file fixture per Claude Code CLI version from the local transcripts.

A fixture keeps the record structure that the adapter reads and nothing else: no prompt,
no response, no tool input, no path. Session, message and request IDs become placeholders.

    uv run internal/claudecode/testdata/extract.py

It writes <version>.jsonl for each version that has no fixture yet. Then run
`go test ./internal/claudecode -update` to write the matching <version>.golden.json.
"""

import json
import os
import re
from pathlib import Path

OUT = Path(__file__).parent
MAIN_LINES = 30  # records from a main transcript
SUBAGENT_LINES = 10  # records from a subagent transcript
OTHER_TYPES = 3  # records of types the adapter ignores, so a fixture shows that it ignores them


def projects_dir() -> Path:
    config_dir = os.environ.get("CLAUDE_CONFIG_DIR")
    return (Path(config_dir) if config_dir else Path.home() / ".claude") / "projects"


class Placeholders:
    def __init__(self) -> None:
        self.seen: dict[tuple[str, str], str] = {}

    def of(self, kind: str, value):
        if not isinstance(value, str) or not value:
            return value
        key = (kind, value)
        if key not in self.seen:
            self.seen[key] = f"{kind}-{sum(1 for k in self.seen if k[0] == kind) + 1}"
        return self.seen[key]


def sanitize(record: dict, ids: Placeholders) -> dict | None:
    kind = record.get("type")
    out: dict = {"type": kind}
    if "sessionId" in record:
        out["sessionId"] = ids.of("session", record["sessionId"])
    if kind in ("assistant", "user"):
        for key in ("timestamp", "version", "effort", "isSidechain"):
            if key in record:
                out[key] = record[key]
        if "cwd" in record:
            out["cwd"] = "C:\\work\\project"
    if kind == "assistant":
        message = record.get("message") or {}
        out["requestId"] = ids.of("req", record.get("requestId"))
        out["message"] = {
            "id": ids.of("msg", message.get("id")),
            "model": message.get("model"),
            "usage": message.get("usage"),  # numbers and tier names only
        }
    if kind == "ai-title":
        out["aiTitle"] = "fixture title"
    if kind == "custom-title":
        out["customTitle"] = "fixture custom title"
    return out


def take(path: Path, version: str, limit: int, ids: Placeholders) -> list[dict]:
    """The first records of this version in path, sanitized."""
    kept, others, started = [], 0, False
    with path.open(encoding="utf-8", errors="replace") as f:
        for line in f:
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                continue
            if not isinstance(record, dict):
                continue
            kind = record.get("type")
            if kind in ("assistant", "user"):
                if record.get("version") != version:
                    if started:
                        break
                    continue
                started = True
            elif not started:
                continue
            elif kind not in ("ai-title", "custom-title"):
                if others >= OTHER_TYPES:
                    continue
                others += 1
            kept.append(sanitize(record, ids))
            if len(kept) >= limit:
                break
    return kept


def versions_in(path: Path) -> set[str]:
    found = set()
    with path.open(encoding="utf-8", errors="replace") as f:
        for line in f:
            match = re.search(r'"version":"(\d+\.\d+\.\d+)"', line)
            if match and '"type":"assistant"' in line:
                found.add(match.group(1))
    return found


def main() -> None:
    main_file: dict[str, Path] = {}
    subagent_file: dict[str, Path] = {}
    for path in sorted(projects_dir().glob("**/*.jsonl")):
        target = subagent_file if "subagents" in path.parts else main_file
        for version in versions_in(path):
            target.setdefault(version, path)

    for version in sorted(set(main_file) | set(subagent_file)):
        out = OUT / f"{version}.jsonl"
        if out.exists():
            print(f"keep   {out.name}")
            continue
        ids = Placeholders()
        records = []
        if version in main_file:
            records += take(main_file[version], version, MAIN_LINES, ids)
        if version in subagent_file:
            records += take(subagent_file[version], version, SUBAGENT_LINES, ids)
        with out.open("w", encoding="utf-8", newline="\n") as f:
            for record in records:
                f.write(json.dumps(record, ensure_ascii=False, separators=(",", ":")) + "\n")
        print(f"write  {out.name}  ({len(records)} records)")


if __name__ == "__main__":
    main()
