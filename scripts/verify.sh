#!/usr/bin/env bash
set -uo pipefail

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"

resolve_go() {
  local candidates=()
  if [[ -n "${GO_BIN:-}" ]]; then
    candidates+=("$GO_BIN")
  fi
  candidates+=("/usr/local/go/bin/go")
  local sys_go
  sys_go="$(command -v go 2>/dev/null || true)"
  [[ -n "$sys_go" ]] && candidates+=("$sys_go")

  for c in "${candidates[@]}"; do
    if [[ -x "$c" ]] && "$c" version >/dev/null 2>&1; then
      echo "$c"
      return 0
    fi
  done
  return 1
}

GO_EXEC="$(resolve_go || true)"
if [[ -z "$GO_EXEC" ]]; then
  echo "[verify.sh] ERROR: 未找到可用的 Go 工具链。" >&2
  exit 127
fi

GO_VER="$("$GO_EXEC" version 2>&1 || echo "unknown")"
REPORT_DIR="$REPO_ROOT/.dsh-reports"
mkdir -p "$REPORT_DIR"
LOG_FILE="$REPORT_DIR/last-verify.log"
META_FILE="$REPORT_DIR/last-verify.json"

START_NS="$(date +%s%N 2>/dev/null || date +%s)"
TS_ISO="$(date -Iseconds)"

cd "$REPO_ROOT"
echo "[verify.sh] Repo: $REPO_ROOT"
echo "[verify.sh] Go:   $GO_EXEC ($GO_VER)"
echo "[verify.sh] Cmd:  $GO_EXEC test -buildvcs=false -v ./..."

"$GO_EXEC" test -buildvcs=false -v ./... >"$LOG_FILE" 2>&1
EXIT_CODE=$?

if [[ "$EXIT_CODE" -eq 0 ]]; then
  "$GO_EXEC" build -buildvcs=false -o "$REPO_ROOT/.tmp/msp-dict" ./cmd/msp-dict >>"$LOG_FILE" 2>&1
  EXIT_CODE=$?
fi

END_NS="$(date +%s%N 2>/dev/null || date +%s)"
if [[ "$START_NS" =~ ^[0-9]{13,}$ && "$END_NS" =~ ^[0-9]{13,}$ ]]; then
  DURATION_MS=$(( (END_NS - START_NS) / 1000000 ))
else
  DURATION_MS=$(( (END_NS - START_NS) * 1000 ))
fi
DURATION_SEC="$(awk "BEGIN {printf \"%.2f\", $DURATION_MS / 1000}")"

PASSED=$(grep -c '^--- PASS:' "$LOG_FILE" 2>/dev/null || true)
FAILED=$(grep -c '^--- FAIL:' "$LOG_FILE" 2>/dev/null || true)
SKIPPED=$(grep -c '^--- SKIP:' "$LOG_FILE" 2>/dev/null || true)
STATUS="PASS"
if [[ "$EXIT_CODE" -ne 0 ]]; then
  STATUS="FAIL"
fi
SUMMARY_LINE="${PASSED} passed, ${FAILED} failed, ${SKIPPED} skipped in ${DURATION_SEC}s"

cat >"$META_FILE" <<EOF
{
  "status": "$STATUS",
  "exit_code": $EXIT_CODE,
  "duration_sec": $DURATION_SEC,
  "passed": $PASSED,
  "failed": $FAILED,
  "skipped": $SKIPPED,
  "summary_line": "$SUMMARY_LINE",
  "go_bin": "$GO_EXEC",
  "go_version": "$GO_VER",
  "command": "$GO_EXEC test -buildvcs=false -v ./...",
  "timestamp": "$TS_ISO",
  "log_file": "$(basename "$LOG_FILE")"
}
EOF

if [[ "$EXIT_CODE" -eq 0 ]]; then
  echo "[verify.sh] PASS (${DURATION_SEC}s) — ${SUMMARY_LINE}"
  echo "[verify.sh] Log: $LOG_FILE"
else
  echo "[verify.sh] FAIL (exit=${EXIT_CODE}, ${DURATION_SEC}s) — ${SUMMARY_LINE}" >&2
  tail -n 30 "$LOG_FILE" >&2 || true
fi

exit "$EXIT_CODE"
