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

## 4. Review#1 返工修复记录（第二轮，REQ-4 分支 4db0171 之后）

### 4.1 M1：409 JOB_BUSY「打开当前任务」已实现

- 新增 `web/src/views/jobBusy.ts`（`isJobBusy` 判定 + `openCurrentTask` 定位跳转）与 `source-interactions.confirmOpenCurrentTask` 确认框（「查看当前任务」按钮）；`describeError` 的 JOB_BUSY 文案保持不变。
- 接入三处提交类动作 catch：发现页「立即采集」、输入页「试算」与「同步并写入」（JOB_BUSY 分支优先于 TRIAL_STALE）、同步列表「立即同步」。
- 定位方式登记：`GET P/runs` 后端只支持 `kind` 过滤、不支持 `status`（handlers_runs.go handleListRuns），本轮不改后端——前端取 `GET P/runs?limit=100`（created_at DESC）按 `queued/running` 客户端定位 run 跳 `/sync/:run_id`；无可定位 run（定位请求失败或列表为空）跳 `/sync` 列表（结论列已区分「进行中」）。
- 测试：vitest 六条（发现页定位跳详情/无可定位跳列表+取消确认不查 runs、输入页试算+写入两条、同步列表两条）+ e2e 一条（discover.spec JOB_BUSY → /sync/r-live）。

### 4.2 Minors 落地口径

1. **429 退避**：`describeError` 读取 `details.retry_after_seconds`（handlers_session.go 登录限速返回该字段），显示「请等待 N 秒后重试」；非数值/缺失回退通用文案。vitest 断言含数值、非数值两条。
2. **设备页签「采集范围」列**：只读列，取 `draft.savedSelectionIds`（已保存采集配置），54 是 / 59 否。vitest 断言列头与两行取值。
3. **七份页签列保真**：
   - 已实现（数据均来自已加载的 records 响应，客户端派生，零后端变更）：设备模型页签「设备数」（按 `model_id` 聚合 devices 记录）、模型分类页签「设备数」（按 `model_category` 聚合）、关系类型页签「关系数」（按 `relation_type` 聚合）、设备关系行详情两端「名称（模型）」。vitest 断言列头与关系详情模型名。
   - **登记未实现——设备模型行详情「维护方式」**：CMDB 上游 device_models 的字段对象仅含 `name/label/type/required/unique`（采集器 `internal/connectors/cmdb/client.go` 原样透传，testdata/snapshot/cmdb.json 同），响应不含维护方式数据；待 CMDB 暴露该属性后前端补列。
4. **转换预览随草稿自动刷新**：草稿指纹（实体/字段/关系映射、证据地址模板、采集勾选）watch + 800ms debounce 触发 `POST S/preview`；首次进入预览页签或草稿变过时立即刷新；「按当前草稿预览」手动按钮保留。同时补左列关键词/实体类型筛选与超 20 条分页、顶部汇总补「关系候选」。**关系候选口径登记**：preview 响应 counts 只有 `entities/skipped/warnings`（service_m2.go previewConversion），无关系候选键——由前端按当前草稿计算（关系类型已映射且端点组合合法、两端设备都在勾选范围），与后端跳过规则同口径。vitest 三条（首次进入自动预览、草稿变化 debounce 自动刷新、手动按钮+汇总含关系候选）。
5. **写入内容页签保真**：补「复制实体 JSON」「复制关系 JSON」（clipboard API，失败降级选中文本提示 ⌘C）、「查看记录里每个键的含义」折叠区（cmdb-ui.md 5.2 十个键逐一解释）、「查看最终生效的配置」折叠区（已保存 selection/mapping JSON，有未保存修改时注明「试算按已保存的配置算」）。**登记未实现——实体/关系行详情「看这条记录怎么来的」入口**：`GET R/results` 记录不含原始记录引用（compose.buildEntity 产出键仅 `__domain__/__entity_type__/__entity_id__/业务字段` 等，无 RecordRef），无法从结果行定位转换预览的原始记录；需后端在 results 记录中携带 RecordRef 后补入口。vitest 断言复制按钮调用 clipboard 且 JSON 含实体/关系与「未写入 uModel」标注、两个折叠区存在。
6. **页头「上次采集用时」**：store 新增 `loadLastCollect`（`GET P/runs?kind=collection&limit=1`），取最近一条 collection run，仅当其 `status=succeeded` 且带 `started_at/finished_at` 才显示用时（取 `started_at→finished_at`，run summary 无 elapsed 字段；非成功 run 不显示用时），≥60 秒显示「N 分 M 秒」；采集成功后以本轮 run 就地更新。vitest 断言「上次采集用时 26 秒」。
7. **触顶警示**：records 50 页上限（发现页按 kind 置位、采集配置/映射页取并集）与 results 上限（输入页 20 页、同步详情 10 页）触顶时显示「数据超过读取上限，仅显示部分数据」；同步列表 GET P/runs 20 页上限同警示。vitest 四条（发现页/采集配置/计划集/同步列表，均断言触顶警示与实际读取页数）。
8. **连接弹窗逐字段语义**：用户名填了改动而密码留空 → 提示「修改用户名需同时输入密码」并阻止提交（连接与凭据都不发 PUT）；用户名留空且密码留空 → 凭据保持不变（跳过凭据 PUT）；仅输密码 → 按原语义连同用户名一起提交（SecretInput 允许空用户名+密码）。vitest 两条（阻止提交零 PUT、留空用户名跳过凭据 PUT）。
9. **同步列表分页**：`limit=100` 一次取完改为 `GET P/runs` cursor 分页循环（20 页上限，触顶警示），与 records 分页同模式。vitest 两条（两页游标合并渲染、触顶 20 页警示）。
10. **bootstrap 子加载失败可见**：`Promise.allSettled` 结果聚合，任一子加载 rejected 时把「部分共享状态加载失败（N 项）：原因…请刷新页面重试」写入 `bootstrapError`（SourceLayout 全局警示，不再吞错）。vitest 断言 selection/mapping 双失败时 bootstrapError 含两条原因。

### 4.3 Nits 与 AC 对齐

- `useRunPolling.ts` 头注释 onUnmounted → onScopeDispose（与实现一致）。
- RunDetailView 失败横幅只陈述 run 本身（「运行失败（code）：详见步骤与来源」），轮询错误经独立的 `poll-error` 警示呈现，不拼接混淆。vitest 断言轮询失败时 poll-error 出现、终态 failed 后横幅不含轮询错误文本。
- DiscoverView 测试连接结果 el-alert 移入连接弹窗内部（原弹窗外页面层渲染移除）。
- CatalogTable `loadAll` 稳定引用：DiscoverView 以 computed 缓存取数函数（仅页签切换换引用），消除父组件内联箭头函数每次渲染触发的冗余 reload。
- Makefile `web-check` 的 `npm install` → `npm ci`（AC17：严格按 web/package-lock.json 安装，锁不一致即失败）；注释同步更新。
- 纯展示列自动化断言说明：设备模型/模型分类的「设备数」、关系类型的「关系数」列与关系详情两端模型已由一条页签遍历断言覆盖列头与详情内容；「采集范围」列含逐行取值断言。字段目录的「模型数/设备数」列为第一轮既有实现（快照 catalog 自带 models/devices 计数），本轮未改动、沿用原页签渲染冒烟覆盖。

### 4.4 e2e 与夹具

- mock-api 补 `kind=collection&limit=1`（上次采集用时：26 秒）、无 kind 的 `GET P/runs`（进行中 r-live）、`runs/r-live` 详情与 `busyCollections` 开关（POST collections 返回 409 JOB_BUSY）；rc-1 终态响应补 `started_at/finished_at`。
- discover.spec 补一条 JOB_BUSY 用例；既有用例新增页头「上次采集用时」断言。

## 5. Review#2 修复记录（第三轮，a02be78 之后）

### 5.1 e2e session 用例 flaky（Tester#2 唯一 failed）

- 现象与根因：`session.spec.ts` 在 snapshot-head 可见后立即置位 `mock.state.expireNext`，而 DiscoverView onMounted 在 `draft.bootstrap()` 之后还有尾部预取 `void loadKind('devices')`；mock 的 expireNext 分支位于所有具体路由之前，该尾部请求若在置位后才到达会被抢先消耗、返回 401 → client 跳 /login → SourceLayout 卸载 → `nav-sync` 消失，点击超时（定向复测约 9–13% 复现）。
- 修法（mock 侧路径作用域，用例意图「会话过期后下一次导航 → 登录回跳」不变）：expireNext 只作用于目标请求——排除 GET records 尾部预取（`path.endsWith('/records')`），导航后的首个业务请求（同步页 GET runs）必吃到 401。未用重试/跳过掩盖。
- 验证：session.spec.ts 定向连跑 20 次 0 fail；全套 e2e 连跑 3 轮全 passed（逐轮结果见本轮验证报告）。

### 5.2 Reviewer#2 minor 修复

1. **关系候选计数逐对校验**（MappingView relationCandidateCount）：由类型级合法（`legalTypes.has(type)`）升级为逐对校验——排除「不转换」端点（空类型不产生实体候选，关系随之跳过）+ 对每对设备做 `links.some(l => l.type === type && shortOf(l.src) === srcKind && shortOf(l.dst) === dstKind)`（对齐 convert.go convertRelations 跳过规则与 isLegalPair 语义）。vitest 新增一条四步断言：范围外不计入 → 两端勾选但组合不合法仍 0（类型级口径会多计为 1）→ 映射改 runs_on 后计入 1 → 默认行「不转换」回落 0；该断言对旧实现复测失败（判别力已验证）。
2. **InputView resultsTruncated 并发覆盖竞态**：fetchResults 由直接赋值改为累积置位（`resultsTruncated.value = resultsTruncated.value || truncated`，与 CollectView 同口径），并在 loadTrialResults 开始时复位为 false。vitest 新增一条：仅 entities 触顶（relations 20 页正常取完）时警示仍在——两分片同轮数使 relations 后完成，旧直接赋值实现下断言失败（判别力已验证）。

### 5.3 Nits

- sourceDraft.ts loadLatestTrial/loadLastCollect 缩进 2 空格 → 4 空格（与其余 action 一致）。
- §4.2.6 措辞更正（已就地改述）：实现为「取最近一条 collection run，仅当其 succeeded 才显示用时」，登记措辞对齐实现。
- DiscoverView loadActiveRows 注释按实际机制改述：外层 getter 无响应式依赖、引用恒定（不触发 CatalogTable 的 loadAll watch 重复 reload）；页签切换由 `:key` 重挂载经 watch immediate 重新取数。
- InputView copyRelationsJson 降级路径由选合并块 payload-json 改为选独立关系块：写入内容页签新增 `id="relations-json"` / `data-testid="payload-relations-json"` 的关系 JSON 块（与 cmdb-ui.md 5.2「各显示一个 JSON 块」方向对齐）。
- §4.1「vitest 五条」计数更正为六条（发现页 2 + 输入页 2 + 同步列表 2，括号内清单不变）。
