# 通用约定：提交、产物与文档

> 只写跨模块复用、且 `AGENTS.md` 未展开的结论；技术正文在 `docs/content/docs/`，本文件不复述。

## 1. 提交

- 以 Conventional Commits 为主：`<type>(<scope>): <subject>`，常用 `feat` / `fix` / `docs` / `refactor` / `chore` / `test` / `ci`；subject 以中文为主。
- 一次提交只含一个主题；改二进制语义或 CLI 行为时，提交说明写清「旧行为 → 新行为」及原因。
- 自动化提交（如版本回写）由 CI 以 bot 身份完成，见 `docs/content/docs/dev/release.md`。

## 2. 代码与产物

- 纯 Go 标准库：`go.mod` 不随意引入外部 `require` 依赖；Go/测试纪律见 `AGENTS.md`。
- 词源缓存进 `.cache/`，构建与调试产物进 `.tmp/`（DAT 在 `.tmp/dist/`）；仓库根与源码树不落生成物，例外是 `CHANGELOG.md`。详情见 `docs/content/docs/dev/development.md`。
- 大体积 `.dat`/`.txt`/摘要 JSON 不提交，按 `.gitignore` 处理。

## 3. 文档

- 写作格式、OINK 组件与三类骨架见 `docs/content/docs/dev/writing-guide.md`。
- 文档所有权与路由见 `AGENTS.md`；CI/发布口径以 `docs/content/docs/dev/release.md` 为单一事实来源。
