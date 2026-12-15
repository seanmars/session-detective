# /// script
# requires-python = ">=3.11"
# ///
"""Compare the scratch store with the ccusage and tokscale exports in out/ (task 11).

    uv run prototype/reconcile/compare.py
"""
import json
import sqlite3
import sys
from collections import defaultdict
from pathlib import Path

HERE = Path(__file__).parent
DAYS = [f"2026-12-{d:02d}" for d in range(9, 15)]
FIELDS = ("input", "output", "cache_write", "cache_read")
LIMIT = 0.01

sys.stdout.reconfigure(encoding="utf-8")

# ours[(source, day, model)] = [input, output, cache_write, cache_read]
ours = defaultdict(lambda: [0, 0, 0, 0])
db = sqlite3.connect(f"file:{(HERE / 'store.db').as_posix()}?mode=ro", uri=True)
for source, day, model, *tok in db.execute(
    """SELECT source, day, model, sum(coalesce(input_tokens,0)), sum(coalesce(output_tokens,0)),
              sum(coalesce(cache_write_tokens,0)), sum(coalesce(cache_read_tokens,0))
       FROM request WHERE day BETWEEN ? AND ? GROUP BY 1, 2, 3""", (DAYS[0], DAYS[-1])):
    ours[(source, day, model)] = tok

SOURCE = {"claude": "claude-code", "antigravity": "antigravity", "antigravity-cli": "antigravity", "antigravity-extension": "antigravity"}

ccusage = defaultdict(lambda: [0, 0, 0, 0])
for row in json.loads((HERE / "out" / "ccusage.json").read_text(encoding="utf-8"))["daily"]:
    day = row.get("date") or row.get("period")
    for agent in row.get("agents", []):
        source = SOURCE.get(agent["agent"])
        if not source:
            continue
        for m in agent["modelBreakdowns"]:
            t = ccusage[(source, day, m["modelName"])]
            for i, key in enumerate(("inputTokens", "outputTokens", "cacheCreationTokens", "cacheReadTokens")):
                t[i] += m.get(key, 0)

# tokscale reports reasoning apart from output. The store's output holds both, as Claude Code's does.
tokscale = defaultdict(lambda: [0, 0, 0, 0])
for day in DAYS:
    for e in json.loads((HERE / "out" / f"tokscale-{day[-2:]}.json").read_text(encoding="utf-8"))["entries"]:
        source = SOURCE.get(e["client"])
        if not source:
            continue
        t = tokscale[(source, day, e["model"])]
        reasoning = e["reasoning"] if source == "antigravity" else 0
        for i, v in enumerate((e["input"], e["output"] + reasoning, e["cacheWrite"], e["cacheRead"])):
            t[i] += v


def compare(name, theirs):
    bad = rows = 0
    for key in sorted(set(ours) | set(theirs)):
        if key[0] not in ("claude-code", "antigravity"):
            continue
        rows += 1
        a, b = ours.get(key, [0, 0, 0, 0]), theirs.get(key, [0, 0, 0, 0])
        diffs = []
        for field, x, y in zip(FIELDS, a, b):
            if x != y and abs(x - y) > LIMIT * max(x, y):
                diffs.append(f"{field}: ours {x} vs {y} ({(x - y) / max(y, 1):+.1%})")
        if diffs:
            bad += 1
            print(f"  DIFF {key}: " + "; ".join(diffs))
    exact = sum(1 for k in set(ours) | set(theirs) if k[0] in ("claude-code", "antigravity") and list(ours.get(k, [0]*4)) == list(theirs.get(k, [0]*4)))
    print(f"{name}: {rows} day/model rows, {rows - bad} within 1% ({exact} exact), {bad} over 1%\n")


print("first ccusage row keys:", sorted(json.loads((HERE / "out" / "ccusage.json").read_text(encoding="utf-8"))["daily"][0].keys()))
compare("ccusage", ccusage)
compare("tokscale", tokscale)
