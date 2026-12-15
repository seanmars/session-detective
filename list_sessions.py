# /// script
# requires-python = ">=3.11"
# dependencies = ["rich"]
# ///
"""列出本機所有 Claude Code session 的資訊.

用法:
    uv run list_sessions.py                 # 表格輸出
    uv run list_sessions.py --json          # JSON 輸出
    uv run list_sessions.py -p mreq -n 20   # 過濾專案路徑, 只顯示最新 20 筆
"""

import argparse
import json
import os
import sys
from dataclasses import asdict, dataclass
from datetime import datetime
from pathlib import Path

from rich.console import Console
from rich.table import Table


@dataclass
class SessionInfo:
    session_id: str
    project: str
    title: str
    first_prompt: str
    started_at: str
    ended_at: str
    user_prompts: int
    assistant_turns: int
    model: str
    git_branch: str
    version: str
    size_kb: float
    file: str


def projects_dir() -> Path:
    config_dir = os.environ.get("CLAUDE_CONFIG_DIR")
    base = Path(config_dir) if config_dir else Path.home() / ".claude"
    return base / "projects"


def prompt_text(record: dict) -> str:
    """回傳使用者親自輸入的文字. tool result 和系統注入的訊息回傳空字串."""
    if record.get("isMeta") or record.get("isSidechain"):
        return ""
    content = record.get("message", {}).get("content")
    if isinstance(content, list):
        content = " ".join(
            block.get("text", "")
            for block in content
            if isinstance(block, dict) and block.get("type") == "text"
        )
    if not isinstance(content, str):
        return ""
    text = content.strip()
    # "<" 開頭的是 slash command 或 system-reminder 等包裝標籤
    return "" if text.startswith("<") else text


def local_time(timestamp: str) -> str:
    if not timestamp:
        return ""
    return datetime.fromisoformat(timestamp).astimezone().strftime("%Y-%m-%d %H:%M")


def parse_session(path: Path) -> SessionInfo:
    title = first_prompt = cwd = model = branch = version = ""
    first_ts = last_ts = ""
    user_prompts = 0
    assistant_ids: set[str] = set()

    with path.open(encoding="utf-8", errors="replace") as f:
        for line in f:
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                continue
            if not isinstance(record, dict):
                continue

            kind = record.get("type")
            if kind == "custom-title":
                title = record.get("customTitle") or title
            elif kind == "ai-title":
                title = title or record.get("aiTitle", "")
            elif kind == "summary":
                title = title or record.get("summary", "")

            if kind not in ("user", "assistant"):
                continue

            timestamp = record.get("timestamp", "")
            if timestamp:
                first_ts = first_ts or timestamp
                last_ts = timestamp
            cwd = cwd or record.get("cwd", "")
            branch = record.get("gitBranch") or branch
            version = record.get("version") or version

            if kind == "user":
                text = prompt_text(record)
                if text:
                    user_prompts += 1
                    first_prompt = first_prompt or text
            else:
                message = record.get("message", {})
                assistant_ids.add(message.get("id") or record.get("uuid", ""))
                found = message.get("model", "")
                if found and found != "<synthetic>":
                    model = found

    return SessionInfo(
        session_id=path.stem,
        project=cwd or path.parent.name,
        title=title,
        first_prompt=" ".join(first_prompt.split())[:200],
        started_at=local_time(first_ts),
        ended_at=local_time(last_ts),
        user_prompts=user_prompts,
        assistant_turns=len(assistant_ids),
        model=model,
        git_branch=branch,
        version=version,
        size_kb=round(path.stat().st_size / 1024, 1),
        file=str(path),
    )


def collect_sessions(root: Path) -> list[SessionInfo]:
    # 只取專案目錄的第一層, 不包含 subagent 的 transcript
    sessions = [parse_session(path) for path in root.glob("*/*.jsonl")]
    # 排除沒有任何對話的空 session
    sessions = [s for s in sessions if s.user_prompts or s.assistant_turns]
    sessions.sort(key=lambda s: s.ended_at, reverse=True)
    return sessions


def print_table(sessions: list[SessionInfo]) -> None:
    table = Table(title=f"Claude sessions ({len(sessions)})", show_lines=False)
    table.add_column("Last active", no_wrap=True)
    table.add_column("Session", no_wrap=True)
    table.add_column("Project", overflow="fold")
    table.add_column("Title / first prompt", overflow="ellipsis", max_width=50, no_wrap=True)
    table.add_column("User", justify="right")
    table.add_column("Asst", justify="right")
    table.add_column("Model", no_wrap=True)
    table.add_column("Version", no_wrap=True)
    table.add_column("KB", justify="right")

    for s in sessions:
        table.add_row(
            s.ended_at,
            s.session_id[:8],
            s.project,
            s.title or s.first_prompt,
            str(s.user_prompts),
            str(s.assistant_turns),
            s.model.removeprefix("claude-"),
            s.version,
            f"{s.size_kb:,.0f}",
        )
    Console().print(table)


def main() -> None:
    parser = argparse.ArgumentParser(description="列出本機所有 Claude Code session")
    parser.add_argument("--json", action="store_true", help="以 JSON 輸出完整欄位")
    parser.add_argument("-p", "--project", help="只顯示專案路徑包含此字串的 session")
    parser.add_argument("-n", "--limit", type=int, help="只顯示最新 N 筆")
    args = parser.parse_args()

    sys.stdout.reconfigure(encoding="utf-8")

    root = projects_dir()
    if not root.is_dir():
        sys.exit(f"找不到 session 目錄: {root}")

    sessions = collect_sessions(root)
    if args.project:
        keyword = args.project.lower()
        sessions = [s for s in sessions if keyword in s.project.lower()]
    if args.limit:
        sessions = sessions[: args.limit]

    if args.json:
        print(json.dumps([asdict(s) for s in sessions], ensure_ascii=False, indent=2))
    else:
        print_table(sessions)


if __name__ == "__main__":
    main()
