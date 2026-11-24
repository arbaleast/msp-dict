#!/usr/bin/env bash
set -uo pipefail

# Worktree-compatible repository root discovery
REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
GIT_COMMON_DIR="$(git -C "$REPO_ROOT" rev-parse --git-common-dir 2>/dev/null || echo "$REPO_ROOT/.git")"
if [[ "$GIT_COMMON_DIR" != /* ]]; then
  GIT_COMMON_DIR="$REPO_ROOT/$GIT_COMMON_DIR"
fi
COMMON_ROOT="$(cd "$GIT_COMMON_DIR/.." 2>/dev/null && pwd || echo "$REPO_ROOT")"
WORKSPACE_ROOT="$(cd "$COMMON_ROOT/../.." 2>/dev/null && pwd || echo "")"

# Discover usable Python interpreter with pytest (prefers project venv, worktree-safe)
resolve_python() {
  local candidates=()
  if [[ -n "${PYTHON_BIN:-}" ]]; then
    candidates+=("$PYTHON_BIN")
  fi
  candidates+=(
    "$REPO_ROOT/.venv/bin/python3"
    "$REPO_ROOT/.venv/bin/python"
    "$REPO_ROOT/.tmp/venv/bin/python3"
    "$REPO_ROOT/.tmp/venv/bin/python"
    "$COMMON_ROOT/.venv/bin/python3"
    "$COMMON_ROOT/.venv/bin/python"
    "$COMMON_ROOT/.tmp/venv/bin/python3"
    "$COMMON_ROOT/.tmp/venv/bin/python"
  )
  if [[ -n "$WORKSPACE_ROOT" ]]; then
    candidates+=(
      "$WORKSPACE_ROOT/projects/downloads/python-3.12.15/bin/python3"
      "$WORKSPACE_ROOT/projects/downloads/python-3.12.15/bin/python"
    )
  fi
  local sys_py3 sys_py
  sys_py3="$(command -v python3 2>/dev/null || true)"
  sys_py="$(command -v python 2>/dev/null || true)"
  [[ -n "$sys_py3" ]] && candidates+=("$sys_py3")
  [[ -n "$sys_py" ]] && candidates+=("$sys_py")

  # First pass: prefer an interpreter that actually has pytest installed
  local c
  for c in "${candidates[@]}"; do
    if [[ -x "$c" ]] && "$c" -m pytest --version >/dev/null 2>&1; then
      echo "$c"
      return 0
    fi
  done

  # Second pass: fallback to any executable python
  for c in "${candidates[@]}"; do
    if [[ -x "$c" ]]; then
      echo "$c"
      return 0
    fi
  done

  return 1
}

PYTHON_EXEC="$(resolve_python || true)"
if [[ -z "$PYTHON_EXEC" ]]; then
  echo "[verify.sh] ERROR: 未找到可用的 Python 解释器（需已安装 pytest）。" >&2
  exit 127
fi

PYTHON_VER="$("$PYTHON_EXEC" --version 2>&1 || echo "unknown")"
REPORT_DIR="$REPO_ROOT/.dsh-reports"
mkdir -p "$REPORT_DIR"
LOG_FILE="$REPORT_DIR/last-verify.log"
META_FILE="$REPORT_DIR/last-verify.json"

START_NS="$(date +%s%N 2>/dev/null || date +%s)"
TS_ISO="$(date -Iseconds)"

cd "$REPO_ROOT"
echo "[verify.sh] Repo:   $REPO_ROOT"
echo "[verify.sh] Python: $PYTHON_EXEC ($PYTHON_VER)"
echo "[verify.sh] Cmd:    $PYTHON_EXEC -m pytest tests -q"

"$PYTHON_EXEC" -m pytest tests -q >"$LOG_FILE" 2>&1
EXIT_CODE=$?

END_NS="$(date +%s%N 2>/dev/null || date +%s)"
if [[ "$START_NS" =~ ^[0-9]{13,}$ && "$END_NS" =~ ^[0-9]{13,}$ ]]; then
  DURATION_MS=$(( (END_NS - START_NS) / 1000000 ))
else
  DURATION_MS=$(( (END_NS - START_NS) * 1000 ))
fi
DURATION_SEC="$("$PYTHON_EXEC" -c "print(f'{$DURATION_MS / 1000:.2f}')")"

# Parse pytest summary & write structured JSON metadata
"$PYTHON_EXEC" - "$LOG_FILE" "$META_FILE" "$EXIT_CODE" "$DURATION_SEC" "$PYTHON_EXEC" "$PYTHON_VER" "$TS_ISO" <<'PYEOF'
import json, re, sys
from pathlib import Path

log_path, meta_path, exit_code, duration_sec, py_bin, py_ver, ts_iso = sys.argv[1:8]
exit_code = int(exit_code)
text = Path(log_path).read_text(encoding="utf-8", errors="replace")
lines = [ln.strip() for ln in text.splitlines() if ln.strip()]
summary_line = lines[-1] if lines else ""

def extract(pattern: str) -> int:
    m = re.search(pattern, summary_line)
    return int(m.group(1)) if m else 0

meta = {
    "status": "PASS" if exit_code == 0 else "FAIL",
    "exit_code": exit_code,
    "duration_sec": float(duration_sec),
    "passed": extract(r"(\d+)\s+passed"),
    "failed": extract(r"(\d+)\s+failed"),
    "errors": extract(r"(\d+)\s+error"),
    "skipped": extract(r"(\d+)\s+skipped"),
    "summary_line": summary_line,
    "python_bin": py_bin,
    "python_version": py_ver,
    "command": f"{py_bin} -m pytest tests -q",
    "timestamp": ts_iso,
    "log_file": str(Path(log_path).name),
}
Path(meta_path).write_text(json.dumps(meta, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
PYEOF

SUMMARY_LINE="$(tail -n 1 "$LOG_FILE" 2>/dev/null || true)"
if [[ "$EXIT_CODE" -eq 0 ]]; then
  echo "[verify.sh] PASS (${DURATION_SEC}s) — ${SUMMARY_LINE}"
  echo "[verify.sh] Log: $LOG_FILE"
else
  echo "[verify.sh] FAIL (exit=${EXIT_CODE}, ${DURATION_SEC}s) — ${SUMMARY_LINE}" >&2
  echo "[verify.sh] Full log saved to: $LOG_FILE" >&2
  tail -n 30 "$LOG_FILE" >&2 || true
fi

exit "$EXIT_CODE"
