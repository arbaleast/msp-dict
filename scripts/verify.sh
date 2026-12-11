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

# 工作流 YAML 语法校验：按可移植优先级探测解析器；CI 严格模式禁止静默跳过。
YAML_PARSER="none"
YAML_STATUS="SKIP"
YAML_DETAIL=""
check_workflow_yaml() {
  local files=("$@")
  if [[ ${#files[@]} -eq 0 ]]; then
    echo "[verify.sh] YAML: 未发现 workflow 文件，跳过（视为通过）"
    return 0
  fi
  if command -v actionlint >/dev/null 2>&1; then
    YAML_PARSER="actionlint"
    actionlint "${files[@]}"
    return $?
  fi
  if command -v python3 >/dev/null 2>&1 && python3 -c 'import yaml' >/dev/null 2>&1; then
    YAML_PARSER="python3/yaml.safe_load"
    python3 -c 'import sys, yaml
for f in sys.argv[1:]:
    with open(f, encoding="utf-8") as fh:
        yaml.safe_load(fh)' "${files[@]}"
    return $?
  fi
  if command -v ruby >/dev/null 2>&1; then
    YAML_PARSER="ruby/YAML.load_file"
    ruby -ryaml -e 'ARGV.each { |f| YAML.load_file(f) }' "${files[@]}"
    return $?
  fi
  if command -v node >/dev/null 2>&1 && node -e 'require("js-yaml")' >/dev/null 2>&1; then
    YAML_PARSER="node/js-yaml"
    node -e 'const y=require("js-yaml"),fs=require("fs");for(const f of process.argv.slice(1))y.load(fs.readFileSync(f,"utf8"));' "${files[@]}"
    return $?
  fi
  if [[ "${CI:-}" == "true" || "${GITHUB_ACTIONS:-}" == "true" ]]; then
    echo "[verify.sh] YAML ERROR: CI 严格模式下未找到 actionlint/python3+PyYAML/ruby/js-yaml，拒绝静默跳过。" >&2
    return 1
  fi
  YAML_PARSER="go-minimal（降级/非完整解析）"
  "$GO_EXEC" run "$REPO_ROOT/scripts/check_yaml.go" "${files[@]}"
  return $?
}

YAML_START="$(date +%s%N 2>/dev/null || date +%s)"
wf_files=()
while IFS= read -r f; do wf_files+=("$f"); done < <(find .github/workflows -maxdepth 1 -type f \( -name '*.yml' -o -name '*.yaml' \) 2>/dev/null | sort)
if [[ "$EXIT_CODE" -eq 0 ]]; then
  check_workflow_yaml "${wf_files[@]}"
  YAML_CODE=$?
  YAML_STATUS="PASS"
  if [[ "$YAML_CODE" -ne 0 ]]; then
    YAML_STATUS="FAIL"
    EXIT_CODE="$YAML_CODE"
  fi
fi
YAML_END="$(date +%s%N 2>/dev/null || date +%s)"
YAML_MS=$(( (YAML_END - YAML_START) / 1000000 ))
YAML_SEC="$(awk "BEGIN {printf \"%.2f\", $YAML_MS / 1000}")"
echo "[verify.sh] YAML:  $YAML_STATUS (parser=$YAML_PARSER, files=${#wf_files[@]}, ${YAML_SEC}s)"

# 纯 Go 文档离线断链与契约检查（全程零网络）。
DOCS_STATUS="SKIP"
DOCS_DETAIL=""
if [[ "$EXIT_CODE" -eq 0 ]]; then
  DOCS_START="$(date +%s%N 2>/dev/null || date +%s)"
  DOCS_DETAIL="$("$GO_EXEC" run "$REPO_ROOT/scripts/check_docs.go" 2>&1)"
  DOCS_CODE=$?
  DOCS_END="$(date +%s%N 2>/dev/null || date +%s)"
  DOCS_MS=$(( (DOCS_END - DOCS_START) / 1000000 ))
  DOCS_SEC="$(awk "BEGIN {printf \"%.2f\", $DOCS_MS / 1000}")"
  DOCS_STATUS="PASS"
  if [[ "$DOCS_CODE" -ne 0 ]]; then
    DOCS_STATUS="FAIL"
    EXIT_CODE="$DOCS_CODE"
    echo "$DOCS_DETAIL" >&2
  else
    echo "$DOCS_DETAIL"
  fi
  echo "[verify.sh] Docs: $DOCS_STATUS (${DOCS_SEC}s)"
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
DOCS_SUMMARY="$(printf '%s' "$DOCS_DETAIL" | tail -n 1)"

cat >"$META_FILE" <<EOF
{
  "status": "$STATUS",
  "exit_code": $EXIT_CODE,
  "duration_sec": $DURATION_SEC,
  "passed": $PASSED,
  "failed": $FAILED,
  "skipped": $SKIPPED,
  "summary_line": "$SUMMARY_LINE",
  "yaml_status": "$YAML_STATUS",
  "yaml_parser": "$YAML_PARSER",
  "yaml_files": ${#wf_files[@]},
  "yaml_duration_sec": $YAML_SEC,
  "docs_status": "$DOCS_STATUS",
  "docs_summary": "$DOCS_SUMMARY",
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
