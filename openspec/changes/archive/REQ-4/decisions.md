# REQ-4 · 决策记录（ruling log）

> 登记Gate A 审批包第 3 节的 8 条默认建议的落地口径、测试债定位与实现中新增的偏差与取舍。

## 1. Gate A 八条默认建议的落地口径

| # | 决策 | 本单落地 |
|---|---|---|
| 1 | Input 确认弹窗补 confirm_workspace | `ElMessageBox.prompt`（复用 Settings confirmSwitch 模式）要求输入目标工作空间名，前端不匹配即拦截（不消耗幂等键）；文案含 cmdb-ui.md 5.5 三件事（整轮同步重新采集全部启用来源、本页试算数只是本子系统部分、进行中不可重复触发）。vitest + e2e 双覆盖（不匹配零请求、匹配携带 Idempotency-Key） |
| 2 | Mapping 保存 412 细分文案 | 按 `details.changed` 区分：`model`→「模型已更新，请刷新页面后核对，草稿已保留（不会自动覆盖本地编辑）」；`snapshot`→「原始数据已更新，请重新采集；草稿已保留」；428 缺条件→提示并自动重读修订/模型/快照（api/errors.ts describeMappingConflict，vitest 逐项断言） |
| 3 | StageNav 输入步状态 | 读 `GET P/runs?kind=trial&limit=1` 最近一条：`summary.eligible` + `stale_reasons` + 与当前快照 ID 对比判定 可写入/已过期/错误；另结合两份配置已保存且无未保存修改 |
| 4 | 采集进行中来源级状态行 | CMDB 单来源一行（「采集中（阶段）…」，阶段取轮询 run.phase）；失败标红原因横幅；与 cmdb-ui.md 2.2「七份数据各一行状态」的粒度差异登记为已知偏差 |
| 5 | 写入内容页签 | 前端组装：`GET R/results?part=entities|relations&source=cmdb` 分页读取 + note「试算结果，未写入 uModel」+ run_id/workspace/source；提供下载 JSON；键含义折叠说明与「与上一轮比较」页签（GET R/diff?against=baseline，无基线提示） |
| 6 | e2e 后端策略 | Playwright `page.route` mock `/api/v1/*`（web/e2e/mock-api.ts 有状态 mock），不依赖真实 Go 服务与 CMDB 上游；真实端到端由 AC13 承担 |
| 7 | PARTIAL 断言落点 | ① rejected→partial 与 ③ 未启用来源试算按任务语义落在 `internal/jobs/cmdb_test.go`（TestCMDBBatchRejectedPartial / TestCMDBTrialSourceNotEnabled）；② sync 级采集 503 落在 `internal/api/m2_rework2_test.go`（TestM2SyncCollectFailureStopsRound，走 API 层受理→轮询） |
| 8 | 无 guidelines 文档 | 仓库无 frontend/backend guidelines 文档（已确认），按 cmdb-ui.md + 架构 §2.2 + 03-api.md 既有约定执行；前端沿用 M1 模式（interactions 注入、stubFetch 测试、data-testid） |

## 2. 实现中的新增决策与偏差

1. **测试连接成功文案**：cmdb-ui.md 2.1 写「连接成功，读到 62 个设备模型」；后端 `POST S/test` 仅返回 `{ok, issues, latency_ms}`（无模型数）。界面按 API 实际返回显示「连接成功（用时 N 毫秒）」；失败显示 issues 里的接口/HTTP 状态/原因。登记为已知偏差（后端可后续在 details 中补模型计数）。
2. **转换预览右侧区块**：cmdb-ui.md 4.4 右侧含「字段怎么来的（取自/原始值/说明）」「由程序生成的字段」等富区块；`POST S/preview` 仅返回 counts/examples/issues。界面按 examples（record/kind/key/fields）+ 该记录 issues 呈现「它变成了什么」，字段级来源明细待后续 API 扩展（登记已知偏差；行级 lineage 入口在 RunDetail 已提供）。
3. **stores 随骨架提交**：StageNav 需要按草稿实时计算指标，sourceDraft store 与骨架同 commit 交付（与调度「stores/轮询在共享组件之后」的顺序略有差异，属依赖顺序调整，内容不变）。
4. **轮询清理用 onScopeDispose**：`useRunPolling` 以 `onScopeDispose(stop)` 替代 `onUnmounted`——组件 setup 中两者等价（effectScope 随组件卸载销毁），同时让独立 effectScope（vitest）也能覆盖；行为满足「离页停止」。
5. **client.ts 兼容扩展**：RequestOptions 增加 `headers`（If-Model-Match/If-Snapshot-Match/Idempotency-Key 载体），post/put 增加可选尾参；既有调用与语义不变（M1 兼容）。
6. **401 跳登录携带回跳**：`setUnauthorizedHandler` 在 router 装配后重设为 `router.push(login?redirect=当前页)`，登录成功后回到原页面（AC16；默认行为由 window.location.assign 升级为路由跳转，M1 Login 页逻辑不变）。
7. **关系映射端点置灰口径**：可产生实体集 = 实体映射条目类型 ∪ 默认行类型 ∪ `service`（设备可归为服务，与原型 pages-common 校验口径一致）；关系类型选项在没有「两端都可由 CMDB 产生」的关系元素组合时置灰（has_dataset/affects 因此不可选）。
8. **RunDetail 初始页签懒加载兜底**：loadRun 完成后自动加载当前激活页签（steps），页签切换时按需取数；diff/lineage/neighbors 保持显式入口（lineage/neighbors 需用户输入 object_id）。
9. **vitest 目录限定**：`vite.config.ts` test.include 限定 `tests/**`，避免 Playwright 的 e2e/*.spec.ts 被 vitest 误收集；e2e 由 `make web-e2e` 单独执行。
10. **collect 记录读取策略**：发现页/采集配置/映射页对 records 采用「limit=100 游标循环取全量 + 表格本地筛选分页」（读取本身走 records 分页接口，禁止截断上限 50 页）；服务端 `filter` 等值过滤保留在接口能力中，界面筛选以本地为准（样本规模 ≤ 数百条）。

## 3. 已知风险

- CI 时长 +1–3 分钟；npm/typecheck 失败会挡 PR（npm ci + lockfile 缓解）。
- e2e 不进 CI，靠人工回归（关键断言已下沉 vitest；AC13 时强制走一遍）。
- 三条件头拼装错误风险由 vitest 逐项断言缓解（mappingPage.spec）。
- 预览右侧与采集状态行的粒度偏差见上文 2.1/2.2，待后续 API/界面增强。
