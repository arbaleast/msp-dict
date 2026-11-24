#!/usr/bin/env bash
set -euo pipefail

# Worktree-compatible Git hook installer
REPO_ROOT="$(git rev-parse --show-toplevel)"
HOOK_PATH="$(git -C "$REPO_ROOT" rev-parse --git-path hooks/pre-push)"
if [[ "$HOOK_PATH" != /* ]]; then
  HOOK_PATH="$REPO_ROOT/$HOOK_PATH"
fi

mkdir -p "$(dirname "$HOOK_PATH")"
chmod +x "$REPO_ROOT/scripts/verify.sh" "$REPO_ROOT/scripts/install-hooks.sh"

cat >"$HOOK_PATH" <<'HOOK'
#!/usr/bin/env bash
set -uo pipefail

# Hard verification gate before git push (worktree-compatible, no silent skip)
REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
VERIFY_SCRIPT="$REPO_ROOT/scripts/verify.sh"

echo "[pre-push] 正在执行推送前硬门禁校验: $VERIFY_SCRIPT"

if [[ ! -x "$VERIFY_SCRIPT" ]]; then
  echo "[pre-push] BLOCKED: 未找到可执行校验脚本 $VERIFY_SCRIPT，已拒绝 git push。" >&2
  exit 1
fi

"$VERIFY_SCRIPT"
STATUS=$?

if [[ "$STATUS" -ne 0 ]]; then
  echo "[pre-push] BLOCKED: 客观验证门禁未通过（exit=$STATUS），已强制拦截 git push。请修复测试后再推送。" >&2
  exit "$STATUS"
fi

echo "[pre-push] PASS: 验证门禁通过，允许推送。"
exit 0
HOOK

chmod +x "$HOOK_PATH"
echo "[install-hooks.sh] 已安装并激活 pre-push 硬门禁: $HOOK_PATH"
