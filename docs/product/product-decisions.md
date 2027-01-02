# V1 产品规则与验收入口

Go + Vue 3 + SQLite 是已选方案。下表将分散在各子系统的建议整理为本版开发默认值。它们可以按实测调整，未新增用户确认记录。参考工程、历史计划和线上采样仅用于解释数据。冲突时按此表及其专项设计执行，HTTP 字段以 [OpenAPI](../development/openapi.yaml) 为准，存储约束见 [DDL](../development/001-init.sql)。

| 决策 | 可交付行为 | 复核依据 |
|---|---|---|
| G4、S2 | 一实例一个活动目标，一个采集、试算、同步或模型应用任务。同步重采全部启用源，采集、转换、模型检查任一失败，远端零提交。批间无原子保证 | [运行与恢复](sync-exception-handling.md)，拒绝把部分成功标成完成 |
| D10 | 仅 Update，消失项报告差异。无自动删除、过期或远端回滚 | 比较上次完整基线，核查残留 |
| D14、MA1–3 | 线上模型为准。协议解析固定，业务映射和提供方可配。相同目标及兼容指纹恢复对应规则 | [映射规范](mapping-rule-spec.md)、[版本管理](config-lifecycle.md) |
| Q4 | 初始暂停，启用后默认 300 秒，最短 60 秒，整轮重试 0，重试延迟默认 60 秒。切换目标后暂停 | 手工冲突 409，定时冲突记 skipped |
| Q14 | 首个消费角色为值班运维。控制台查本地完整图，外部用户直接查 uModel | [结果与查询](composition-result-ui.md) |
| Q15 | 沿用有 app_code 的线上模型。旧 CLI 初始化前先导出并比对，缺字段禁止覆盖 | M2 隔离工作空间回读。此仓库不修改外部 CLI |
| L6 | xxl-job-admin 保留 discovered，不与 yshop-xxljob 自动归一 | 有 CMDB 或业务方证据后管理员显式加别名 |
| 模型 M1、M-E1 | 非空指标清单按配置元素名每轮整体更新。无指标时不提交空元素，记录警告，保留远端已有定义。首次缺失且有数据时先创建，引用缺失且无法创建时阻断 | 纯列表及随之变化的版本不破坏兼容性，存储、关联或字段类型变化须重验 |
| T1、T5 | 采样仅留推导所需字段。calls 的观测时间用采集时刻，最后交互写 last_interaction_time | 查证据中两种时间 |
| A1–A4 | 当前与历史按页码采集，事件增量入库，恢复优先，未恢复的 recover_time 为 0 | [数据生命周期](data-lifecycle.md)，验证重叠与失败恢复 |
| 规则对齐 | 原型默认映射与合成规则须通过 OpenAPI 的 `Mapping`、`Composition` 校验。CMDB 的界面固定项不写入配置；夜莺字段用 `paths` 和标签块 `tags`；派生关系的属性与关系映射同为字段规则 | [原型规则与契约对齐](../development/09-contract-alignment.md)，`contracts.py` 的原型默认规则校验 |
| 派生规则 | 派生函数注册名固定为 `identityStatus`、`alertStatus`、`correlationStatus`；`FieldOwner` 按 `mode` 分支，`fallback` 只允许一层，`'*'` 为整体替换的默认规则；`derivedRelations[]` 的目标形状、根参数泛化、`perSource` 取值与字段目录 M3 随原型收口 | [派生规则清单](derived-rules.md)，`FieldOwner` 正反例由 `contracts.py` 校验 |
| 视觉口径（BUG-5） | 前端视觉权威为 `docs/product/prototype/`（styles.css 设计系统 + app.js 布局外壳）；实现策略为 Element Plus + 全局 token 映射（`web/src/styles/index.css`，主色 #2563eb 系、固定 light 不做深色适配），行为与文案零变更。两项有意偏离原型：顶栏写入目标为只读徽标（切换操作仍留在设置页，新增切换控件属行为变更不做）；侧栏只渲染 CMDB 来源组（其余来源未接入，不渲染假入口） | [原型样式](prototype/styles.css)，`web/src/styles/index.css`，`web/e2e/shell.spec.ts`（深色模式无黑底 + 全局壳可见性回归） |
| 返工（BUG-5 第 2 轮） | 三项最小返工：(1) CollectView 内层布局类 `.layout` 改名 `collect-grid`，解除与全局壳 `.layout`（`height:100vh`）的类名耦合，采集页不再被强制一屏高；(2) store `bootstrap` 采用 single-flight（进行中 promise 复用）而非仅删 SourceLayout 调用——首屏 AppShell、SourceLayout 与页面视图三方并发调用，`targetsLoaded` 守卫只拦完成态，仅删壳层调用后源页仍剩「AppShell+视图」并发重复，故保留两处调用、在 store 内收敛为单趟（1 /targets + 8 子 GET）；(3) 侧栏 CMDB 状态点 err 优先于 ok，对齐原型 app.js `sidebar()` 的 `collectError ? 'err' : 'ok'` 判定顺序 | [原型 app.js](prototype/app.js)，`web/src/styles/index.css`，`web/src/stores/sourceDraft.ts` |
| 读取适配（BUG-6） | 首次真实读取适配：查询响应为 `data.data` 行式数组，`data.header` 按列声明 kind/domain/name/version/spec，元素按列名定位解析；`entity_set_link` 的关系类型取 `entity_link_type` 短名（contains/affects，与映射规则、派生关系与端点校验同口径），端点取 `src`/`dest` 的实体集全名；其余 kind（event_set、log_set、metric_set、trace_set、storage_link、data_link、external_storage、victoriametrics 等）不入模型元素，完整响应保留在 Document。匿名 query 未配凭据也可查询，为 observe.io 服务侧行为，登记不修。夹具为实测 30 元素的代表性裁剪（22 行，其他 kind 16→8、每 kind 恰一行），形状覆盖完整 | [模型读取](umodel-model.md)，`internal/model/model.go`（真实形状解析）与 `internal/model/testdata/aiops-query-real.json`（实测形状夹具） |
| 实体类型列三态（BUG-7） | 采集配置页「实体类型」列只按已保存映射计算并消歧三态：无任何已保存映射规则（`savedMapping` 为空或无实体条目，后端对未保存过的映射回 200 `{}`）→ 全列显示「未映射」（配置缺口，右侧标签走 info 灰），不再显示「不转换」；有已保存映射 → 命中规则显示实体类型名，显式规则或默认行不转换显示「不转换」（此时语义为已保存配置的有意决策）；映射草稿有未保存修改时提示「映射有未保存的修改，本列按已保存配置计算」 | 原型固定样本映射恒已保存致「未映射」状态从未出现，属设计盲区消解；`web/src/views/CollectView.vue`，`web/tests/collectPage.spec.ts`，`internal/api/handlers_sources.go`（`getConfigComponent` 未保存回空对象） |
| 前端镜像解析同口径（BUG-8） | BUG-6 遗漏的另一半：映射页实体类型/关系类型下拉来自前端镜像解析器（`web/src/api/types.ts` 的 `modelElements`/`parseModel`，与 `internal/model.ParseQueryResponse` 同口径），BUG-6 只改了 Go 侧，前端仍只认 M2a 推断旧形状，真实响应下下拉为空。现与 Go 侧 `rowEnvelopeElements`/`elementLabel` 同口径：`data.data` 行式信封按 `data.header` 列名定位提取（非字符串列名置空名、位置对齐不压缩，`data.data` 空数组返回空列表，无有效行走旧形状兜底）；实体集 label 走 `el.label → spec.label → spec.display_name` 链（双语对象 zh_cn 优先、en_us 兜底），fields 取 `spec.fields`（字段显示名同样双语归一，回退 `f.label`/`f.name`，跳过无名与 `__` 前缀协议字段）；关系 type 取 `entity_link_type` 短类型（兼容 `relation_type`），src/dst 取 `src`/`dest` 端点对象的实体集全名，缺端点或缺类型不入；其余 kind 不入。`data`/`items`/`elements`/`result` 旧推断形状保留为兼容回退，旧形状用例零改动 | 上文「读取适配（BUG-6）」行，`internal/model/model.go`（Go 参照实现），`web/tests/modelParse.spec.ts`（直接读取同一份实测夹具 `internal/model/testdata/aiops-query-real.json`），映射页 `MappingView.vue` 消费方零改动 |
| 连接 GET ETag（BUG-9） | GET /sources/cmdb/connection 的两个分支（已配置 200 与未配置 404）都携带 ETag=目标修订，与 selection/mapping GET 同口径——来源配置的 If-Match 基线是目标共享修订而非连接自身版本，这是设计口径不是缺陷。缺陷即响应漏 ETag：前端 loadConnection 读不到现行修订 → 回退 bootstrap 时的 targetRevision，用户先在设置页保存 settings/schedule（每次写推进共享修订）再保存连接 → If-Match 陈旧必 412，412 重读仍无 ETag 重试必败，凭据 PUT 连锁永不执行（configured:false）。前端加固：loadConnection 失败路径顺带重读活动目标修订（404 错误响应的 ETag 进不了 getWithETag 的返回路径，client.ts 对 !ok 直接抛错），保证成功路径（响应 ETag）与失败路径（targetRevision）都有现行修订来源。通用口径：跨组件写（settings/schedule/凭据等推进目标修订）之后保存来源配置，须先重读拿新修订再做 If-Match | `internal/api/handlers_sources.go`（handleGetConnection 两分支补 setETag），`web/src/stores/sourceDraft.ts`（loadConnection/refreshTargetRevision），`internal/api/sources_connection_etag_test.go`（未配置 404 带 ETag、已配置 GET 带 ETag、旧 ETag 412 与重读闭环） |

## 开发与验收顺序

从[总览](overview-ui.md)选目标，通过来源发现、采集配置、映射配置、输入三阶段四入口完成接入。按[权限矩阵](security-permissions.md)操作。结果页追踪字段，按[身份与质量](identity-quality.md)处理异常。按[验收场景](acceptance-scenarios.md)区分离线模拟、服务端契约和授权环境联调。阶段门槛见[开发计划](../development/04-roadmap.md)。

各来源的 logic 记录事实及默认业务规则，engineering 定义采集边界与变量，ui 描述默认 aiops 交互。历史编号按文件区分，例如指标逻辑 M1 与模型 M1 不是同一项。未采到的当前事件、Jaeger 依赖响应和服务别名只列为验证项，不虚构实测结果。
