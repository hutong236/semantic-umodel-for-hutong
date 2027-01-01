# REQ-4 · M2b CMDB 前端五页 — Proposal

## What

交付 M2 的前端部分（REQ-4 / M2b）：

1. **骨架**：六条登录后路由 `/sources/cmdb/{discover,collect,mapping,input}`、`/sync`、`/sync/:run_id`，共享 SourceLayout + StageNav（四步状态、置灰规则、指标随草稿实时更新、未保存注明）；来源状态缓存 stores（sourceDraft/run）与 `useRunPolling` 轮询 composable（2s 起步、连续失败退避至 10s、终态或离页停止）。
2. **共享组件**：CatalogTable（目录表格：筛选、分页、行详情）、RuleEditor（有序候选路径编辑器）、错误信封 → 文案映射（401/403/409/429/412/428/410/500/503）。
3. **发现页**：连接表单/弹窗（逐项校验）、测试连接（不落库）、立即采集（202 → 轮询 GET R，失败保留旧快照数据时间并标红原因）、七份只读数据页签（页签带条数、行详情按 cmdb-ui.md 2.3）。
4. **采集配置页**：复选勾选 + 已选清单/按类型计数/相关关系统计、空选择阻止、If-Match 保存、412 草稿保留并展示服务端差异、不在原始数据的设备警告清单。
5. **映射配置页**：实体/字段/关系/转换预览四页签一起保存；「其余设备模型」默认行与「不转换」；必填开关（app_code/service_key 固定开）+ 有序候选路径 + 实时取值情况；关系端点组合置灰；三条件保存（If-Match + If-Model-Match + If-Snapshot-Match）；428/412（details.model/snapshot 细分文案）/503 分别呈现且草稿保留；模型 cached 禁保存。
6. **输入页**：前置条件显示、试算 202 轮询、结论条 + 实体/关系/跳过的关系/提示与错误/写入内容页签（GET R/results 组装 JSON，标注「试算结果，未写入 uModel」）、资格失效标「已过期」并置灰写入、确认弹窗（ElMessageBox.prompt 输入 confirm_workspace 精确匹配、文案含 cmdb-ui.md 5.5 三件事）、确认后携带 Idempotency-Key 跳转 /sync/:run_id。
7. **同步页**：RunList 结论区分（已写入/未写入/部分写入/结果未知）与 RunDetail（轮询、steps/batches/issues/results/diff/lineage/neighbors、summary.readback、partial 与 unknown 横幅区分）。
8. **Playwright e2e**（本地 Chromium、`page.route` mock `/api/v1/*`、不进 CI）：登录/守卫回跳/登出、发现页全链路、采集配置勾选保存、映射三条件头与 412、输入试算与确认写入、运行详情 partial/readback、401 会话过期重登，共 7 组 13 条。
9. **CI 与工程**：`scripts/ci.sh` 末尾追加 `make web-check`；Makefile 新增 `web-e2e` target；`web/vite.config.ts` 代理目标改为 `process.env.SYNC_DEV_API_TARGET ?? 'http://127.0.0.1:8080'`（M1/M2a 登记的携带项）。
10. **Go 测试债**（M2a 登记，零后端行为变更）：`internal/jobs/runner.go` dispatch goroutine 对 `r.execute` 错误落 Warn + recover；`internal/api` 两个 harness runner 补 `t.Cleanup(runner.Shutdown)`；三个 PARTIAL 场景显式断言（writer rejected→partial 的 sync 级、sync 级采集 503、未启用来源试算分支）。
11. **规格层**：新增能力 `cmdb-ui-pages` 主规格 + 归档本目录。

## Why

roadmap M2 的前端退出条件（cmdb-ui.md 五页可操作、e2e 主链路）要求在 M2a 后端 API 之上补齐界面纵切；`make web-check` 进 CI 是 M1 登记的携带项，Playwright e2e 与 AC13 真实回读分工（e2e mock 上游，真实联调由 AC13 承担）。

## Impact

- 新增 web/src：api/{types,errors}.ts、stores/{sourceDraft,run}.ts、composables/useRunPolling.ts、components/{SourceLayout,StageNav,CatalogTable,RuleEditor}.vue、views/{Discover,Collect,Mapping,Input,SyncList,RunDetail}View.vue 与 source-interactions.ts；既有 client.ts 增加 headers/Idempotency-Key 兼容扩展，router 增六条路由。
- web/e2e + playwright.config.ts + @playwright/test devDependency；`scripts/ci.sh`、`Makefile`、`.gitignore`、`vite.config.ts` 工程改动。
- Go 侧仅测试与 runner 可观测性 nit：无 API、契约、迁移变更（docs/development/openapi.yaml 零变更）。
- contracts.py 的 `Prototype default rules: 12` 与既有 15 个能力规格零改动；新增 cmdb-ui-pages 后 `openspec validate --specs --strict` 16 项全过。
