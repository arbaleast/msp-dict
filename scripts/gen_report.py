#!/usr/bin/env python3
"""Generate a self-contained single-page HTML acceptance report (offline, zero CDN)."""

from __future__ import annotations

import argparse
import datetime as dt
import html
import json
import subprocess
import sys
from pathlib import Path
from typing import Any


def run_git(repo_root: Path, *args: str) -> str:
    proc = subprocess.run(
        ["git", "-C", str(repo_root), *args],
        capture_output=True,
        text=True,
        check=False,
    )
    return proc.stdout.strip()


def find_repo_root() -> Path:
    proc = subprocess.run(
        ["git", "rev-parse", "--show-toplevel"],
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode == 0 and proc.stdout.strip():
        return Path(proc.stdout.strip())
    return Path(__file__).resolve().parent.parent


def load_verify_data(repo_root: Path) -> tuple[dict[str, Any], str]:
    report_dir = repo_root / ".dsh-reports"
    meta_file = report_dir / "last-verify.json"
    log_file = report_dir / "last-verify.log"
    meta: dict[str, Any] = {}
    if meta_file.is_file():
        try:
            meta = json.loads(meta_file.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            meta = {}
    raw_log = log_file.read_text(encoding="utf-8", errors="replace") if log_file.is_file() else ""
    return meta, raw_log


def collect_diff_stat(repo_root: Path, diff_ref: str | None) -> tuple[str, str]:
    if diff_ref:
        stat = run_git(repo_root, "diff", "--stat", diff_ref)
        return diff_ref, stat
    # Prefer working tree diff if dirty; otherwise compare HEAD~1..HEAD
    wt_stat = run_git(repo_root, "diff", "--stat", "HEAD")
    untracked = run_git(repo_root, "ls-files", "--others", "--exclude-standard")
    if wt_stat or untracked:
        parts = []
        if wt_stat:
            parts.append(wt_stat)
        if untracked:
            parts.append("Untracked files:\n" + "\n".join(f"  + {ln}" for ln in untracked.splitlines()))
        return "working tree vs HEAD", "\n\n".join(parts)
    head_stat = run_git(repo_root, "diff", "--stat", "HEAD~1..HEAD")
    if head_stat:
        return "HEAD~1..HEAD", head_stat
    return "HEAD", run_git(repo_root, "show", "--stat", "--format=", "HEAD")


def render_list(items: list[str], empty_text: str, css_class: str) -> str:
    if not items:
        return f'<p class="muted">{html.escape(empty_text)}</p>'
    lis = "\n".join(f'<li class="{css_class}">{html.escape(item)}</li>' for item in items)
    return f'<ul class="finding-list">{lis}</ul>'


def build_html(
    *,
    repo_name: str,
    branch: str,
    commit_short: str,
    commit_subject: str,
    generated_at: str,
    status: str,
    diff_scope: str,
    diff_stat: str,
    verify_meta: dict[str, Any],
    verify_log: str,
    reviewer_model: str,
    blockers: list[str],
    warns: list[str],
    nits: list[str],
    tradeoffs: str,
) -> str:
    is_pass = status.upper() == "PASS"
    badge_class = "badge-pass" if is_pass else "badge-blocked"
    badge_text = "PASS" if is_pass else "BLOCKED"

    v_status = str(verify_meta.get("status", "UNKNOWN"))
    v_passed = verify_meta.get("passed", 0)
    v_failed = verify_meta.get("failed", 0)
    v_errors = verify_meta.get("errors", 0)
    v_skipped = verify_meta.get("skipped", 0)
    v_duration = verify_meta.get("duration_sec", "-")
    v_cmd = verify_meta.get("command", "scripts/verify.sh")
    v_summary = verify_meta.get("summary_line", "尚未执行 scripts/verify.sh")

    plain_summary = (
        f"[{badge_text}] {repo_name} @ {branch} ({commit_short}) | "
        f"Tests: {v_passed} passed, {v_failed} failed ({v_duration}s) | "
        f"Reviewer: {reviewer_model} | "
        f"BLOCKER: {len(blockers)}, WARN: {len(warns)}, NIT: {len(nits)}"
    )

    return f"""<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>验收报告 · {html.escape(repo_name)} ({html.escape(commit_short)})</title>
<style>
  :root {{
    --bg: #0f172a;
    --card: #1e293b;
    --border: #334155;
    --text: #e2e8f0;
    --muted: #94a3b8;
    --pass: #10b981;
    --pass-bg: rgba(16, 185, 129, 0.14);
    --blocked: #ef4444;
    --blocked-bg: rgba(239, 68, 68, 0.14);
    --warn: #f59e0b;
    --nit: #38bdf8;
    --accent: #6366f1;
  }}
  * {{ box-sizing: border-box; }}
  body {{
    margin: 0;
    padding: 24px;
    background: var(--bg);
    color: var(--text);
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "PingFang SC", "Microsoft YaHei", sans-serif;
    line-height: 1.6;
  }}
  .container {{ max-width: 1020px; margin: 0 auto; }}
  .header {{
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 20px 24px;
    margin-bottom: 20px;
  }}
  .header h1 {{ margin: 0 0 6px; font-size: 20px; }}
  .meta-row {{ display: flex; flex-wrap: wrap; gap: 16px; font-size: 13px; color: var(--muted); }}
  .meta-row code {{ color: var(--text); background: rgba(15, 23, 42, 0.6); padding: 2px 6px; border-radius: 4px; }}
  .badge {{
    font-weight: 700;
    font-size: 14px;
    letter-spacing: 0.08em;
    padding: 8px 16px;
    border-radius: 999px;
    border: 1px solid currentColor;
  }}
  .badge-pass {{ color: var(--pass); background: var(--pass-bg); }}
  .badge-blocked {{ color: var(--blocked); background: var(--blocked-bg); }}
  .grid {{ display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 12px; margin-bottom: 20px; }}
  .stat-card {{
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 14px 16px;
  }}
  .stat-label {{ font-size: 12px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }}
  .stat-value {{ font-size: 22px; font-weight: 700; margin-top: 4px; }}
  .card {{
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 18px 22px;
    margin-bottom: 18px;
  }}
  .card h2 {{
    margin: 0 0 12px;
    font-size: 16px;
    display: flex;
    justify-content: space-between;
    align-items: center;
  }}
  pre {{
    margin: 0;
    padding: 14px;
    background: #0b1220;
    border: 1px solid var(--border);
    border-radius: 8px;
    overflow-x: auto;
    font-size: 12.5px;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    color: #cbd5e1;
  }}
  details summary {{
    cursor: pointer;
    color: var(--nit);
    font-size: 13px;
    margin-top: 10px;
    user-select: none;
  }}
  .finding-group {{ margin-bottom: 14px; }}
  .finding-group h3 {{ margin: 0 0 6px; font-size: 13.5px; }}
  .finding-list {{ margin: 0; padding-left: 20px; }}
  .finding-list li {{ margin-bottom: 4px; font-size: 13.5px; }}
  .f-blocker {{ color: #fca5a5; }}
  .f-warn {{ color: #fcd34d; }}
  .f-nit {{ color: #bae6fd; }}
  .muted {{ color: var(--muted); font-size: 13px; margin: 4px 0; }}
  .btn {{
    background: var(--accent);
    color: #fff;
    border: none;
    border-radius: 6px;
    padding: 6px 12px;
    font-size: 12.5px;
    cursor: pointer;
  }}
  .btn:hover {{ opacity: 0.9; }}
  .checklist label {{
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 6px 0;
    font-size: 13.5px;
    cursor: pointer;
  }}
  .footer {{ text-align: center; font-size: 12px; color: var(--muted); margin-top: 20px; }}
</style>
</head>
<body>
<div class="container">
  <div class="header">
    <div>
      <h1>工程闭环验收报告 · {html.escape(repo_name)}</h1>
      <div class="meta-row">
        <span>分支: <code>{html.escape(branch)}</code></span>
        <span>Commit: <code>{html.escape(commit_short)}</code> ({html.escape(commit_subject)})</span>
        <span>生成时间: <code>{html.escape(generated_at)}</code></span>
      </div>
    </div>
    <div style="display:flex;align-items:center;gap:10px;">
      <button class="btn" id="copySummaryBtn" type="button">复制摘要</button>
      <span class="badge {badge_class}">{badge_text}</span>
    </div>
  </div>

  <div class="grid">
    <div class="stat-card">
      <div class="stat-label">客观验证状态</div>
      <div class="stat-value" style="color:{'var(--pass)' if v_status == 'PASS' else 'var(--blocked)'};">{html.escape(v_status)}</div>
    </div>
    <div class="stat-card">
      <div class="stat-label">单测通过 / 失败</div>
      <div class="stat-value">{html.escape(str(v_passed))} / {html.escape(str(v_failed + v_errors))}</div>
    </div>
    <div class="stat-card">
      <div class="stat-label">验证耗时</div>
      <div class="stat-value">{html.escape(str(v_duration))}s</div>
    </div>
    <div class="stat-card">
      <div class="stat-label">异构评审 BLOCKER</div>
      <div class="stat-value" style="color:{'var(--pass)' if len(blockers) == 0 else 'var(--blocked)'};">{len(blockers)}</div>
    </div>
  </div>

  <div class="card">
    <h2>变更概览 <span class="muted">范围: {html.escape(diff_scope)}</span></h2>
    <pre>{html.escape(diff_stat or "(无变更差异)")}</pre>
  </div>

  <div class="card">
    <h2>客观验证结果（verify.sh） <span class="muted">跳过: {html.escape(str(v_skipped))}</span></h2>
    <p class="muted">命令: <code>{html.escape(str(v_cmd))}</code></p>
    <p class="muted">摘要: <code>{html.escape(str(v_summary))}</code></p>
    <details>
      <summary>展开 / 折叠原始测试日志（.dsh-reports/last-verify.log）</summary>
      <pre style="margin-top:8px;">{html.escape(verify_log or "(未找到 last-verify.log)")}</pre>
    </details>
  </div>

  <div class="card">
    <h2>异构对抗评审（cross-review） <span class="muted">评审模型: {html.escape(reviewer_model)}</span></h2>
    <div class="finding-group">
      <h3 style="color:var(--blocked);">BLOCKER（阻断项 · {len(blockers)}）</h3>
      {render_list(blockers, "无阻断项。", "f-blocker")}
    </div>
    <div class="finding-group">
      <h3 style="color:var(--warn);">WARN（警告项 · {len(warns)}）</h3>
      {render_list(warns, "无警告项。", "f-warn")}
    </div>
    <div class="finding-group">
      <h3 style="color:var(--nit);">NIT（微调项 · {len(nits)}）</h3>
      {render_list(nits, "无微调项。", "f-nit")}
    </div>
    <div class="finding-group">
      <h3>方案取舍与说明</h3>
      <p class="muted">{html.escape(tradeoffs or "无额外取舍说明。")}</p>
    </div>
  </div>

  <div class="card checklist">
    <h2>人工终审签字清单（HITL）</h2>
    <label><input type="checkbox"> 已核对变更范围与 Git diff，无越界修改</label>
    <label><input type="checkbox"> 已确认客观单测全绿且无跳过/弱断言</label>
    <label><input type="checkbox"> 已审阅异构评审意见与方案取舍，允许合并/推送</label>
  </div>

  <div class="footer">
    Self-contained offline HTML report · generated by scripts/gen_report.py (zero external CDN)
  </div>
</div>
<script>
(function () {{
  var summary = {json.dumps(plain_summary, ensure_ascii=False)};
  var btn = document.getElementById("copySummaryBtn");
  if (!btn) return;
  btn.addEventListener("click", function () {{
    if (navigator.clipboard && navigator.clipboard.writeText) {{
      navigator.clipboard.writeText(summary).then(function () {{
        btn.textContent = "已复制";
        setTimeout(function () {{ btn.textContent = "复制摘要"; }}, 1800);
      }});
    }}
  }});
}})();
</script>
</body>
</html>
"""


def main() -> int:
    parser = argparse.ArgumentParser(description="生成单页自包含 HTML 验收报告")
    parser.add_argument("--status", choices=["PASS", "BLOCKED"], default=None, help="报告状态（默认根据 verify 与 blocker 自动判定）")
    parser.add_argument("--diff-ref", default=None, help="指定 git diff 范围（默认工作区或 HEAD~1..HEAD）")
    parser.add_argument("--reviewer-model", default="未指定（待 cross-review）", help="异构评审模型 ID")
    parser.add_argument("--blocker", action="append", default=[], help="BLOCKER 条目（可重复）")
    parser.add_argument("--warn", action="append", default=[], help="WARN 条目（可重复）")
    parser.add_argument("--nit", action="append", default=[], help="NIT 条目（可重复）")
    parser.add_argument("--tradeoffs", default="", help="方案取舍与遗留说明")
    parser.add_argument("--review-json", default=None, help="可选 JSON 文件路径，包含 reviewer_model/blockers/warns/nits/tradeoffs")
    parser.add_argument("--output", default=None, help="自定义输出路径（默认 .dsh-reports/report-<YYYYMMDD-HHMMSS>.html）")
    args = parser.parse_args()

    repo_root = find_repo_root()
    verify_meta, verify_log = load_verify_data(repo_root)

    reviewer_model = args.reviewer_model
    blockers = list(args.blocker)
    warns = list(args.warn)
    nits = list(args.nit)
    tradeoffs = args.tradeoffs

    if args.review_json:
        rj = json.loads(Path(args.review_json).read_text(encoding="utf-8"))
        reviewer_model = rj.get("reviewer_model", reviewer_model)
        blockers.extend(rj.get("blockers", []))
        warns.extend(rj.get("warns", []))
        nits.extend(rj.get("nits", []))
        if rj.get("tradeoffs"):
            tradeoffs = rj["tradeoffs"]

    if args.status:
        final_status = args.status
    else:
        verify_ok = verify_meta.get("exit_code") == 0
        final_status = "PASS" if (verify_ok and not blockers) else "BLOCKED"

    branch = run_git(repo_root, "rev-parse", "--abbrev-ref", "HEAD") or "detached"
    commit_short = run_git(repo_root, "rev-parse", "--short", "HEAD") or "unknown"
    commit_subject = run_git(repo_root, "log", "-1", "--pretty=%s") or ""
    diff_scope, diff_stat = collect_diff_stat(repo_root, args.diff_ref)

    now = dt.datetime.now()
    generated_at = now.strftime("%Y-%m-%d %H:%M:%S")
    report_dir = repo_root / ".dsh-reports"
    report_dir.mkdir(parents=True, exist_ok=True)
    out_path = Path(args.output) if args.output else report_dir / f"report-{now.strftime('%Y%m%d-%H%M%S')}.html"

    content = build_html(
        repo_name=repo_root.name,
        branch=branch,
        commit_short=commit_short,
        commit_subject=commit_subject,
        generated_at=generated_at,
        status=final_status,
        diff_scope=diff_scope,
        diff_stat=diff_stat,
        verify_meta=verify_meta,
        verify_log=verify_log,
        reviewer_model=reviewer_model,
        blockers=blockers,
        warns=warns,
        nits=nits,
        tradeoffs=tradeoffs,
    )
    out_path.write_text(content, encoding="utf-8")
    print(str(out_path))
    return 0


if __name__ == "__main__":
    sys.exit(main())
