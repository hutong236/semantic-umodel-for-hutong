# REQ-4 · 任务清单与完成状态

> 按依赖顺序分 commit 交付；验证命令见各条，全部在 worktree 根执行。

## 1. 骨架

- [x] 六条路由（/sources/cmdb/{discover,collect,mapping,input}、/sync、/sync/:runId）+ SourceLayout + StageNav（四步状态、置灰、指标随草稿、未保存注明）
- [x] stores：sourceDraft（连接/快照/两份草稿/脏状态/trial 资格）、run（列表与详情缓存）
- [x] useRunPolling：2s 起步、连续失败退避至 10s、终态或离页（onScopeDispose）停止
- [x] 错误信封 → 文案映射（api/errors.ts，412 按 details 细分）

## 2. 共享组件

- [x] CatalogTable（本地筛选/分页/行详情插槽，数据经 records 分页接口读取）
- [x] RuleEditor（有序候选路径：添加/删除/上移/下移，可搜索下拉）

## 3. 五页

- [x] Discover：连接表单/弹窗与逐项校验、测试连接不落库、立即采集 202 轮询、失败保留旧快照标红原因、七份只读页签
- [x] Collect：复选勾选 + 已选清单/类型计数/相关关系统计、空选择阻止、If-Match 保存、412 服务端差异、缺失设备警告
- [x] Mapping：四页签一起保存、默认行与不转换、必填开关锁定、取值情况实时计算、关系端点置灰、三条件保存、428/412（model/snapshot 细分）/503、cached 禁保存、转换预览（POST S/preview）
- [x] Input：前置条件行、试算 202 轮询、结论条五页签、写入内容 JSON（标注未写入 uModel）、过期置灰、confirm_workspace 弹窗（5.5 三件事文案）、Idempotency-Key 跳转 /sync/:runId
- [x] SyncList + RunDetail：结论区分、2s 轮询退避、steps/batches/issues/results/diff/lineage/neighbors、readback、partial/unknown 横幅

## 4. 测试

- [x] vitest（进 CI）：五页核心状态 + 三条件请求头逐项断言 + 轮询启停/退避/离页 + 错误信封文案 + 401 拦截；既有 16 用例不回归（合计 63）
- [x] Playwright e2e（本地 Chromium）：7 组 13 条（auth/discover/collect/mapping/input/runDetail/session），page.route mock /api/v1/*

## 5. Go 测试债（M2a 登记）

- [x] runner.go dispatch goroutine：r.execute 错误落一行 Warn + recover（sync.WaitGroup.Go）
- [x] internal/api sources_test.go newM2 与 m2_rework_test.go runner 补 t.Cleanup(runner.Shutdown)
- [x] ①TestCMDBBatchRejectedPartial（rejected→partial、停发、不推基线）②TestM2SyncCollectFailureStopsRound（sync 级采集 503 整轮停止）③TestCMDBTrialSourceNotEnabled（未启用来源试算分支 eligible=false + TRIAL_STALE）

## 6. CI 与工程

- [x] scripts/ci.sh 末尾追加 make web-check（仅追加）
- [x] Makefile web-e2e target（本地 Playwright，不进 CI）
- [x] vite.config.ts 代理目标 SYNC_DEV_API_TARGET 可配（默认行为不变）
- [x] package.json @playwright/test devDependency + e2e script；.gitignore 排除 Playwright 产物

## 7. 规格与文档

- [x] openspec/specs/cmdb-ui-pages/spec.md 主规格（openspec validate --specs --strict 16 passed）
- [x] openspec/changes/archive/REQ-4/（proposal、tasks、delta、decisions）
- [x] README：web-check/web-e2e 运行方式与 AC13 全程界面操作验收路径
