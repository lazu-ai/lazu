# Lazu Brand

`brand/` 是 Lazu 产品界面与品牌约束的唯一来源。这里只保存当前锁定规范和必要的生成脚本，不保留已废止的旧方案、一次性迁移账本、生成预览或本地设计产物（历史版本由 Git 保存）。

## 阅读顺序

1. `BRAND.md`：当前锁定方向（**G2 · 2026-11-29**）与决议索引。
2. `foundations/color-system.md`：G2 纯白/纯黑双主题、双层边框纪律、清亮青绿证据色与零强调条红线。
3. `foundations/console-system.md`：Console 当前的 G2 壳层、总览、用量三视图、弹窗与各页面规范。
4. `foundations/public-web-system.md`：公开官网、模型目录、登录页、Docs B 工作台与博客的 G2 建筑蓝图规范。
5. 与任务直接相关的其他 `foundations/*.md`（`component-contracts.md`、`feedback-system.md`、`paper-states.md`、`logo-system.md`、`api-keys.md`、`team-projects.md`、`model-ops-ledger.md`、`emails.md`）。
6. `tokens/`：机器可读的颜色、排版、圆角、阴影与动效约束。

若子文档细则与 `BRAND.md` 冲突，以 `BRAND.md` 为准。

## 目录边界

- `assets/`：Logo、字体与可复现生成脚本。
- `foundations/`：当前产品生效的正式规范（已废止旧方案直接删除，不留历史草稿）。
- `tokens/`：生产代码同步使用的 canonical tokens。
- `SKILL.md`：供设计任务读取本目录的最小入口。

生产组件实现位于 `apps/web/src/components/ui/`，生成后的 Web token 位于 `apps/web/src/styles/brand.generated.css`。二者是 Brand 的消费者，不是第二套设计规范。

## 维护规则

- 保留当前锁定决议或生产代码明确引用的最小资产与规范。
- 废止的旧设计方案、未被选中的方向板、一次性截图测试和本地探索产物应直接删除；删除前核对引用，历史由 Git 保存。
- 本地审查产物统一放到 `.local-results/`，任务结束后删除。
- 删除 Brand 文件前先搜索代码、文档和 `CONTRIBUTING.md` 的引用并同步清理。
