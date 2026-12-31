# 默认映射（aiops）的字段来源

> 开发与联调请先读[V1 决策表](product-decisions.md)。字段缺失、来源优先级和端点去重见[映射规则](mapping-rule-spec.md)，验收数据见[场景表](acceptance-scenarios.md)。

> 本表记录历史样本与 aiops 默认字段对应。Go 连接器输出字段目录，Vue 3 通过预览展示命中路径。显式映射与合成规则优先于本表默认值。旧工程的本地文件路径和 .env 仅用于追溯实测来源，新平台按[全局设置](global-settings.md)管理凭据。

本文是默认映射（aiops）的字段来源与实测值的唯一记录，此前的 Excel 版本已于 2026-12-28 删除。2026-12-31 模型驱动改造后，字段来源不再是写死的规则：每个字段由哪个来源提供，配置在 aiops 默认映射和合成规则里（[模型适配](model-adaptation.md) 第 3、5 节），本文按默认映射记录每个字段的取值路径和实测值。数据来自 2026-12-25 对 observe.io 环境的实测，口径见第 1 节。本文覆盖五个子系统：CMDB、OpenSearch（日志）、VictoriaMetrics（指标）、Jaeger（Trace）、夜莺（告警）；Kubernetes 当前不接入。模型本身的定义见 [UModel 模型设计](umodel-model.md)，模型驱动的机制见 [模型适配](model-adaptation.md)。

2026-12-28 各子系统又做了一次只读采集，数字记在各自业务处理逻辑文档的第 9 节：[CMDB](cmdb-logic.md)、[日志](log-logic.md)、[指标](metric-logic.md)、[Trace](trace-logic.md)、[夜莺](alert-logic.md)。两天数据有出入的地方，以 12-28 的为准，例如日志在 24 小时窗口内发现的服务从 2 个变成 8 个。

## 读表约定

各表描述默认候选。合成时按配置归属和回退规则选择最终值，原始记录和最终值分开展示。字符串列的空串示例不适用于 JSON、时间或布尔字段。实测样本和演示夹具的数量按来源分列。

## 1. 口径说明

| 项 | 说明 |
|---|---|
| 数据采集时间 | cmdb=1798187474（12-25 16:31:14）；log=1798187475（12-25 16:31:15）；metric=1798187477（12-25 16:31:17）；trace=1798187478（12-25 16:31:18）；alert=1798187513（12-25 16:31:53） |
| 配置与凭据来源 | 使用当前 Python /Users/hutong/hutong_mac/code/my_code/semantic-umodel-main/config.toml；凭据自动读取同目录 .env（CMDB/夜莺 login 登录、Log/Metric Basic 认证均成功）。全程只读采集（未加 --apply），未向 UModel 写入任何数据，也未修改项目 data/state.sqlite3。 |
| 字段取值口径 | “当前子系统实际值”列优先取按 Pipeline 真实顺序（cmdb → log → metric → trace → alert）在 /tmp 隔离临时 SQLite 上回放 5 份 dry-run 快照得到的跨源合并实体值（等价于一次 --apply 成功后写入 UModel 的实体内容）；若该源本身有未合并特征值差异，已在“当前实测覆盖情况”和“备注和说明”两列单独说明。 |
| 告警补充样本口径 | Alert 本次默认 lookback_seconds=86400（24小时）dry-run 实测 0 个实体（夜莺活跃告警接口 total=0，近 24h 历史查询窗口内无记录，最近告警触发于约 44 小时前）。为让 alert 字段有真实值可参照，第 3.5 节的示例值额外读取了夜莺近 7 天 history 接口真实返回的事件，并逐字段套用 alert.py 的同一映射规则（episode、tags_dict、service_labels、is_recovered 判断）计算得到，已在“当前实测覆盖情况”列标注。 |
| 实测发现的夜莺分页注意点 | 在只读探测更大窗口（近 7 天，total=130 > page_size=100）时发现：当前夜莺 history 接口第 2 页（limit=100, offset=100）返回了与第 1 页完全相同的 100 条 ID（疑似该部署忽略 offset 参数），触发本工具防死循环保护 'API pagination did not advance'，整轮告警同步报错且不推进游标、不写入部分数据。默认 24h 窗口告警数少于 100 时不触发；若内网告警量大且夜莺版本不支持 offset 翻页，需关注此行为。 |
| 与线上工作空间的差别（2026-12-28 补充） | 表中的实例数是按上面的口径回放得到的合并结果，不是线上工作空间的实际数量。2026-12-28 实测，线上 ymall 工作空间有 application 1 个、service 13 个、resource 2 个、dataset 3 个、alert 53 个。 |
| 与新产品的差别（2026-12-28 补充，2026-12-31 修订） | 本文记录的是参考工程的取值和合并结果，也是 aiops 默认映射的实测依据。新产品的同步结构改为各子系统原始数据入库、按实体合成后一次写入，见[同步引擎](sync-engine.md)。每个字段的取值路径配置在默认映射里，归属配置在合成规则里；表中“保护字段”“最后写入的源”“合并后”说的都是参考工程的做法；新产品按合成规则取值：`source` 取提供方优先级里第一个给出完整候选的，保活时间按实体类型配置。 |

## 2. 默认映射的实体类型与来源总览

### 2.1 实体类型一览

| 实体类型 | 中文说明 | 模型声明字段数 | 明细表总字段行数 | 各源 dry-run 产生实例数（单源未合并） | 模拟 --apply 合并后唯一实体数 | 主要写入子系统 |
|---|---|---|---|---|---|---|
| `aiops.application` | 应用（业务应用） | 11 | 21 | cmdb: 1, log: 1, metric: 1, trace: 1 | 1 | CMDB（主责）+ 所有产出已知服务的非 CMDB 源自动补齐（GraphBuilder.service） |
| `aiops.service` | 服务（微服务） | 16 | 26 | log: 2, metric: 9, trace: 8 | 10 | CMDB、Log、Metric、Trace、Alert 五个源都可写（写入子集字段不同） |
| `aiops.resource` | 资源（DB/K8s等） | 13 | 21 | cmdb: 2 | 2 | 仅 CMDB |
| `aiops.dataset` | 数据集（元数据） | 10 | 18 | log: 1, metric: 1, trace: 1 | 3 | Log、Metric、Trace（Alert 不写 dataset 实体） |
| `aiops.alert` | 告警（告警事件） | 14 | 22 | 各源均为 0 | 0（默认24h窗口）；补充近7天样本合并后 5 个 | Alert（夜莺 n9e） |

### 2.2 各实体类型的 CMDB 更新范围与合并规则

| 实体类型 | CMDB 更新范围与分类规则 | 跨源合并与覆盖要点 |
|---|---|---|
| `aiops.application` | CMDB 分类条件：category ∈ application_type_values（默认 ['application']）或 model_id ∈ application_model_ids（当前 ['22']）。逻辑 key='cmdb:'+设备id。实测 54 号设备 model_category='marketing_system'，因 model_id=22 命中识别为应用；display_name='电子商城'，owner/department 因原始 field_values 无键未写入。非 CMDB 源在 known 服务且配了 application_cmdb_id='54' 时也自动补建同一 cmdb:54 实体。 | 若 CMDB 先写入（执行顺序 cmdb 第一），source、display_name 等 8 个保护字段保持 CMDB 值不被后续源覆盖；last_observed_time、keep_alive 会被后续源刷新。实测合并后唯一 1 个应用实体（UUID 0f597b...），observed_sources 汇集 4 源。 |
| `aiops.service` | CMDB 分类条件：category ∈ service_type_values（当前 ['service','microservice','服务']）或 model_id ∈ service_model_ids（当前 []）。逻辑 key 取 service_key_field='field_values.service_name' 再经 aliases 映射；display_name 覆写为 CMDB name；identity_status='verified'。实测本次纳入 3 台设备 0 台满足服务条件（全库 59 台也没有匹配 service_type_values 的设备），所以当前服务 100% 由非 CMDB 源写入。新产品只按设备模型判定是否为服务，业务键取字段映射里 `service_key` 的候选路径，见 [CMDB 工程化](cmdb-engineering.md) 5.4。 | 同一 service_key 跨源算出同一 UUID。非 CMDB 源写各自 `service_name_<source>` 与观测字段；source 和 `__keep_alive_seconds__` 会被最后写入的非 CMDB 源覆盖（实测 yshop-mall source='trace'、keep_alive=90000），observed_sources 合并为 ['log','metric','trace']。identity_status 非 CMDB 源为 mapped（在 service_keys 内）或 discovered。 |
| `aiops.resource` | 既不是 service 也不是 application 的剩余纳入设备全部归为 resource，逻辑 key='cmdb:'+设备id，resource_type=model_category。实测 59 号（jm-poc, k8s）与 60 号（电子商城数据库01, database）两台。 | 只有 CMDB 写资源实体，不存在非 CMDB 源抢写；CMDB 内非空字段直接写入并刷新 `__last_observed_time__`。字段值若为 None 则不写该键（不是写成 null）。只增/改不删除，也不调用过期接口；uModel v0.6.0 的过期清理是空实现，消失的设备不会被删除，只有带时间范围的查询才过滤掉保活已过期的记录。 |
| `aiops.dataset` | CMDB 不写数据集实体。Log 逻辑名取 index_pattern（app-log-*）；Metric 固定 'service-metrics'；Trace 固定 'service-traces'；实体 key 统一加源前缀 f'{source}:{name}'。 | 各源 dataset key 不同（带源名前缀），互不合并。字段存在性差异大：Log 写 fields（原始 field_caps）；Metric 写 fields（标签类型字典）和 metric_names；Trace 两者都不写（实测覆盖见第 3.4 节）。 |
| `aiops.alert` | CMDB 不写告警实体。事件 key：rule_id、hash、trigger_time 三者非空时为 'episode:{rule_id}:{hash}:{trigger_time}'，否则回退 '{active\|history}:{id}'。时间窗口 start=max(end-lookback_seconds, cursor.last_success_at-overlap_seconds)，只有 Alert 使用增量游标拉取（active 接口不传 stime/etime，history 传 stime/etime）。 | 跨当前表与历史表通过 episode key 合并同一告警事件；status/source_event_id 等字段后处理记录覆盖先处理记录。无服务标签时 correlation_status='unmatched' 不猜服务。当前默认 24h 窗口 dry-run 实测 0 条（夜莺当前活跃告警 0，最近告警约 44 小时前触发）；第 3.5 节的实际值展示的是近 7 天夜莺真实历史事件按本工具映射规则计算的结果。 |

## 3. 实体字段明细

五个实体集共 108 个字段行：模型已声明的 64 个、代码会写入但模型未声明的 4 个、uModel 写入协议字段 40 个。一个字段有多个实测值时用 `<br>` 分隔；字段名和协议字段用反引号标出。其中 `aiops.application` 的 `app_code` 是 2026-12-28 给模型新加的字段，参考工程没有写入过。

### 3.1 aiops.application（应用（业务应用），21 行）

| 实体类型 | 实体说明 | 字段名 | 字段类型 | 模型Schema声明情况 | 取值来源（子系统/程序） | 原始取值路径 / 配置项 | 当前子系统实际值（实测代表值） | 当前实测覆盖情况 | 备注和说明 |
|---|---|---|---|---|---|---|---|---|---|
| `aiops.application` | 应用（业务应用） | `id` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | UUIDv5(workspace, environment, 'application', key) | 0f597b3349a35192a0f5439db2fe0558 | 合并后 1/1 个实体含此字段 | 与 `__entity_id__` 完全相同；不是 CMDB 设备 ID，CMDB 数字 id 存在 cmdb_id 字段。基础 5 个实体集均有此字段。 |
| `aiops.application` | 应用（业务应用） | `display_name` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | CMDB：fields.name（当前 name 字段）；非 CMDB 自动建应用：identity.application_name | 电子商城 | 合并后 1/1 个实体含此字段 | 当前 54 号 CMDB 设备 name='电子商城'，identity.application_name 也是 '电子商城'。CMDB 先写入且属 CMDB 保护字段（previous.source=='cmdb' 时后续源不覆盖）。 |
| `aiops.application` | 应用（业务应用） | `environment` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | platform.environment | prod | 合并后 1/1 个实体含此字段 | 配置项固定写入，不是上游子系统字段。 |
| `aiops.application` | 应用（业务应用） | `source` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 首次写入源名称 / 跨源合并保护规则 | cmdb | 合并后 1/1 个实体含此字段 | previous.source=='cmdb' 时 source 在保护列表中，后续源不能覆盖；当前 54 号应用先由 CMDB 建立，所以合并后保持 'cmdb'。 |
| `aiops.application` | 应用（业务应用） | `observed_sources` | json_array | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 各源 source 字段取并集后排序 | ["cmdb", "log", "metric", "trace"] | 合并后 1/1 个实体含此字段 | 单源 dry-run 时只有 1 个元素（如 ['cmdb']）；--apply 跨源合并后变为多源并集，实测 ['cmdb','log','metric','trace']。不触发 `__entity_id__` 变化。 |
| `aiops.application` | 应用（业务应用） | `cmdb_id` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | CMDB：fields.id（设备 id 转字符串）；GraphBuilder：identity.application_cmdb_id | 54 | 合并后 1/1 个实体含此字段 | CMDB 原始记录自带 cmdb_id 字段（如 'CMDB-CI-0000000054'），但代码在合并前用 str(id)（如 '54'）覆盖了它。GraphBuilder 建应用时同样用 'cmdb:'+id 作为 key，因此两类方式生成同一个实体 UUID。属 CMDB 保护字段。 |
| `aiops.application` | 应用（业务应用） | `owner` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.owner → field_values.owner | （当前实例上未出现该键） | 合并后 0/1 个实体含此字段 | 当前纳入的 54 号应用 CMDB field_values 里只有 version，没有 owner 键，因此实测未写入。只有字段值非 None 才写入。属 CMDB 保护字段（一旦 CMDB 提供值，后续源不可覆盖）。 |
| `aiops.application` | 应用（业务应用） | `status` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | status_field（默认 'status'）→ 记录根下 status 字段；default_status='unknown' | online | 合并后 1/1 个实体含此字段 | 不走 [sources.cmdb.fields] 映射表，由 status_field 单独指定。当前 54 号设备 status='online'。非 CMDB 源不写此字段；属 CMDB 保护字段。 |
| `aiops.application` | 应用（业务应用） | `department` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.department → field_values.department | （当前实例上未出现该键） | 合并后 0/1 个实体含此字段 | 54 号设备 field_values 中无 department 键，当前实测未产生。非空值才写入；属 CMDB 保护字段。 |
| `aiops.application` | 应用（业务应用） | `version` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.version → field_values.version | v1.0 | 合并后 1/1 个实体含此字段 | 54 号设备 field_values.version='v1.0'，实测写入。属 CMDB 保护字段。注意这里实体属性名是 version，模型元素本身也有 version='v1.0.0'，两者不是一回事。 |
| `aiops.application` | 应用（业务应用） | `app_code` | string | 已声明（2026-12-28 新增，线上 ymall 已生效） | CMDB（配置映射或接口字段） | field_values.app_code（新产品的映射，参考工程未取用） | mall（54 号设备，实测 12-28） | 参考工程未写入；线上应用记录暂无此值 | 应用编码，与指标、日志选择器里的应用标识相同。新产品的必填字段：创建应用实体时取不到值就报错，由产品校验，uModel 不检查。见[CMDB 工程化](cmdb-engineering.md)第 9 节 E2 |
| `aiops.application` | 应用（业务应用） | `hostname` | string | 未声明（代码扩展属性） | CMDB（配置映射或接口字段） | fields.hostname → field_values.hostname | （未出现） | 当前合并 application 0 个含此字段（CMDB 对应设备无此映射值或未被归类到该类型） | 代码对 fields 中除 id/name/type/model_id 外的所有键都提取进实体属性，因此 application/service 实体 JSON 也可能带 hostname。但当前 30 元素模型只在 aiops.resource 的字段列表里声明了 hostname，application/service 模型未声明；要完整入库需同步加进模型字段。 |
| `aiops.application` | 应用（业务应用） | `ip_address` | string | 未声明（代码扩展属性） | CMDB（配置映射或接口字段） | fields.ip_address → field_values.ip_address | （未出现） | 当前合并 application 0 个含此字段（纳入设备 field_values 无 ip_address 键） | 代码同样会把 fields.ip_address 提取进 application/service 属性，但这两个实体集的模型 schema 未声明 ip_address。当前实测所有实体均未取到该值。 |
| `aiops.application` | 应用（业务应用） | `__domain__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | platform.domain | aiops | 合并后 1/1 个实体含此字段 | 写入每个实体的 domain 标识；与模型 domain 一致，UModel 实体写入必填协议字段（双下划线系统属性）。 |
| `aiops.application` | 应用（业务应用） | `__entity_type__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | f'{platform.domain}.{实体kind}' | aiops.application | 合并后 1/1 个实体含此字段 | 实体类型全名（如 aiops.service），告诉 UModel 这条实体属于哪个 entity_set 模型。 |
| `aiops.application` | 应用（业务应用） | `__entity_id__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | stable_id(workspace, environment, kind, 逻辑key) | 0f597b3349a35192a0f5439db2fe0558 | 合并后 1/1 个实体含此字段 | UModel 实体唯一主键（32 位小写 hex UUIDv5）。同一逻辑实体跨源算出相同 UUID，实现跨源合并不重复建实体。 |
| `aiops.application` | 应用（业务应用） | `__category__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'entity' | entity | 合并后 1/1 个实体含此字段 | UModel 写入协议字段，区分实体（entity）与关系（entity_link）。 |
| `aiops.application` | 应用（业务应用） | `__method__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'Update' | Update | 合并后 1/1 个实体含此字段 | UModel 写入方法协议字段，采用更新/幂等写入语义。 |
| `aiops.application` | 应用（业务应用） | `__first_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 首次观测时的 snapshot.observed_at（秒级 epoch）；跨源合并取 min | 1798187474（2026-12-25 16:31:14 北京时间） | 合并后 1/1 个实体含此字段 | 通过模型 first_observed_time_field 属性引用此字段名（不列在 fields 数组中）；代码写入整数秒级时间戳。 |
| `aiops.application` | 应用（业务应用） | `__last_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | snapshot.observed_at（秒级 epoch）；跨源合并取 max | 1798187478（2026-12-25 16:31:18 北京时间） | 合并后 1/1 个实体含此字段 | 通过模型 last_observed_time_field 属性引用此字段名（不列在 fields 数组中）；不受 CMDB 保护限制，其他源刷新会更新时间，用于判断实体新鲜度。 |
| `aiops.application` | 应用（业务应用） | `__keep_alive_seconds__` | int64（秒） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | sources.<写入源>.keep_alive_seconds | 90000 | 合并后 1/1 个实体含此字段 | 写入 UModel 的保活时长（秒）。关键实测：该字段不在 CMDB 保护列表中，跨源合并会被后写入源的 keep_alive 覆盖（例如合并后 yshop-mall 取 trace 的 90000，而非 log 的 86400）。参考工程不调用过期接口；uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录，只有带时间范围的查询才过滤掉保活已过期的记录。 |

### 3.2 aiops.service（服务（微服务），26 行）

| 实体类型 | 实体说明 | 字段名 | 字段类型 | 模型Schema声明情况 | 取值来源（子系统/程序） | 原始取值路径 / 配置项 | 当前子系统实际值（实测代表值） | 当前实测覆盖情况 | 备注和说明 |
|---|---|---|---|---|---|---|---|---|---|
| `aiops.service` | 服务（微服务） | `id` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | UUIDv5(workspace, environment, 'service', service_key) | 09b8876149a55f0ab669e7a37c861d48<br>0457c7cc2f565f019f52a67618e54bf2 | 合并后 10/10 个实体含此字段 | 以 service_key 为逻辑 key 计算的 UUIDv5，与 `__entity_id__` 相同。保证同一 workspace+environment 下跨源（log/metric/trace/CMDB）同一服务合并为同一个实体 ID。 |
| `aiops.service` | 服务（微服务） | `display_name` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 非 CMDB：归一后 service_key；CMDB：fields.name | yshop-mall<br>yshop-gateway | 合并后 10/10 个实体含此字段 | 非 CMDB 源实测为 service_key（如 yshop-mall）。若 CMDB 采到该服务，display_name 用 CMDB name 覆盖并受 CMDB 保护（后续源不可再改）。 |
| `aiops.service` | 服务（微服务） | `environment` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | platform.environment | prod | 合并后 10/10 个实体含此字段 | 配置值 'prod'，并参与 `__entity_id__` 计算。 |
| `aiops.service` | 服务（微服务） | `source` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 当前覆盖它的源名称 | trace<br>metric | 合并后 10/10 个实体含此字段 | 关键实测结论：保护列表只在 previous.source=='cmdb' 时生效；若 previous 是 log 而非 CMDB，后写的 metric/trace 会把 source 覆盖成自己的源名。因此 yshop-mall 合并后 source='trace'（最后写入的非 CMDB 源），而 obserserved_sources 记录全部来源。 |
| `aiops.service` | 服务（微服务） | `observed_sources` | json_array | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 各源 source 字段取并集后排序 | ["log", "metric", "trace"]<br>["metric", "trace"] | 合并后 10/10 个实体含此字段 | 单源 dry-run 每个实体只含本源（如 ['log']）；--apply 合并后 yshop-mall 实测为 ['log','metric','trace']，直观反映被哪几个源观测到。CMDB 若采到会并入 'cmdb'。 |
| `aiops.service` | 服务（微服务） | `service_key` | string | 已声明（基础模型） | 所有能产出服务的子系统（CMDB / Log / Metric / Trace / Alert） | CMDB: 字段映射里 `service_key` 的候选路径（预填 `field_values.service_name`），取不到就报错；Log: 聚合 bucket key.service；Metric: service_label='service_name' 标签值；Trace: processes.serviceName；Alert: tags 中 service_labels 第一个非空值；统一经 identity.aliases 归一 | yshop-mall<br>yshop-gateway | 合并后 10/10 个实体含此字段 | 服务实体唯一业务身份键，决定 `__entity_id__`。当前值如 yshop-mall、yshop-gateway 等。identity.aliases 可把别名合并到规范名（当前配置为空）。 |
| `aiops.service` | 服务（微服务） | `cmdb_id` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.id → CMDB 设备 id 转字符串 | （当前实例上未出现该键） | 合并后 0/10 个实体含此字段 | 当前实测为空：本次 CMDB 纳入设备（54/59/60）中 0 台满足服务分类（见 2.2 节 aiops.service 行），因此现有 10 个合并服务实体全部来自非 CMDB 源，未带 cmdb_id。等 CMDB 真正采到服务并合并后会写入此值。属 CMDB 保护字段。 |
| `aiops.service` | 服务（微服务） | `owner` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.owner → field_values.owner | （当前实例上未出现该键） | 合并后 0/10 个实体含此字段 | 当前合并服务上实测缺失（无 CMDB 服务来源）。CMDB 采到带 owner 的服务后会写入并受保护（非 CMDB 源不可覆盖）。如果设备 field_values 无 owner 键则不写该属性。 |
| `aiops.service` | 服务（微服务） | `status` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | status_field='status'（缺失用 default_status='unknown'） | （当前实例上未出现该键） | 合并后 0/10 个实体含此字段 | 当前合并服务上实测缺失。注意与告警实体 status（active/recovered）含义不同：服务 status 直接存 CMDB 设备状态字符串（如 online）。属 CMDB 保护字段。 |
| `aiops.service` | 服务（微服务） | `department` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.department → field_values.department | （当前实例上未出现该键） | 合并后 0/10 个实体含此字段 | 当前合并服务上实测缺失（无 CMDB 服务）。CMDB 提供后写入且属保护字段。 |
| `aiops.service` | 服务（微服务） | `version` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.version → field_values.version | （当前实例上未出现该键） | 合并后 0/10 个实体含此字段 | 当前合并服务上实测缺失（无 CMDB 服务）。属 CMDB 保护字段。 |
| `aiops.service` | 服务（微服务） | `identity_status` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 规则：source=='cmdb' → verified；key ∈ identity.service_keys → mapped；否则 discovered | mapped | 合并后 10/10 个实体含此字段 | 当前合并服务实测均为 'mapped'（因为当前服务名都在配置的 11 个 service_keys 内）。若 CMDB 写入 verified 后会受 CMDB 保护，不被非 CMDB 源改成 mapped。未列入 service_keys 的源服务会标 'discovered' 且不自动挂到应用下。 |
| `aiops.service` | 服务（微服务） | `service_name_log` | string | 已声明（基础模型） | Log（日志子系统） | 日志服务聚合 bucket['key']['service']（字段 service_field 聚合值） | yshop-mall<br>yshop-gateway | 合并后 2/10 个实体含此字段 | 仅 Log 适配器写入。模型 data_link 'service_related_to_log' 用它把服务实体和 log_set 数据集关联（fields_mapping: service_name_log → service_name）。实测 10 个合并服务中 2 个由日志源观测到而带此字段。 |
| `aiops.service` | 服务（微服务） | `service_name_metric` | string | 已声明（基础模型） | Metric（指标子系统） | series 标签 sources.metric.service_label（当前 'service_name'）的值 | yshop-mall<br>yshop-gateway | 合并后 9/10 个实体含此字段 | 仅 Metric 适配器写入。若某条 series 只有 exporter 的 service 标签而没有 service_name 标签，不会错认成业务服务（代码只读 service_label 配置的标签）。实测 10 个合并服务中 9 个有此字段。 |
| `aiops.service` | 服务（微服务） | `service_name_trace` | string | 已声明（基础模型） | Trace（Jaeger） | trace.processes[span.processID].serviceName | yshop-mall<br>yshop-gateway | 合并后 8/10 个实体含此字段 | 仅 Trace 适配器写入（exclude_services=['jaeger'] 已排除 Jaeger 自身）。模型 data_link 'service_related_to_trace' 映射用。实测 10 个合并服务中 8 个有此字段。 |
| `aiops.service` | 服务（微服务） | `service_name_alert` | string | 已声明（基础模型） | Alert（夜莺子系统） | 告警 tags 按 service_labels（当前 ['service_name','service','application']）顺序找第一个非空值 | 当前合并服务无此字段；补充近7天告警样本关联服务标签值为 'rancher-monitoring-prometheus-node-exporter'（若写入则会作为该服务的 service_name_alert） | 0/10（当前默认窗口 service 实体未产生） | 当前默认 24h 窗口未采到告警，合并服务上暂未出现此字段。补充近 7 天夜莺历史样本按相同规则取值：标签中无 service_name，命中第 2 顺位 service='rancher-monitoring-prometheus-node-exporter'，若采到会写该值并尝试关联同 key 的 service（不在 service_keys 内则标 discovered）。模型 data_link 'service_related_to_alert' 默认映射写的是 'tags.service_name'（固定值），与实际选中的 service 标签名不一致，仅作模型关联元数据声明，实体关联本身按 service_labels 执行。 |
| `aiops.service` | 服务（微服务） | `hostname` | string | 未声明（代码扩展属性） | CMDB（配置映射或接口字段） | fields.hostname → field_values.hostname | （未出现） | 当前合并 service 0 个含此字段（CMDB 对应设备无此映射值或未被归类到该类型） | 代码对 fields 中除 id/name/type/model_id 外的所有键都提取进实体属性，因此 application/service 实体 JSON 也可能带 hostname。但当前 30 元素模型只在 aiops.resource 的字段列表里声明了 hostname，application/service 模型未声明；要完整入库需同步加进模型字段。 |
| `aiops.service` | 服务（微服务） | `ip_address` | string | 未声明（代码扩展属性） | CMDB（配置映射或接口字段） | fields.ip_address → field_values.ip_address | （未出现） | 当前合并 service 0 个含此字段（纳入设备 field_values 无 ip_address 键） | 代码同样会把 fields.ip_address 提取进 application/service 属性，但这两个实体集的模型 schema 未声明 ip_address。当前实测所有实体均未取到该值。 |
| `aiops.service` | 服务（微服务） | `__domain__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | platform.domain | aiops | 合并后 10/10 个实体含此字段 | 写入每个实体的 domain 标识；与模型 domain 一致，UModel 实体写入必填协议字段（双下划线系统属性）。 |
| `aiops.service` | 服务（微服务） | `__entity_type__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | f'{platform.domain}.{实体kind}' | aiops.service | 合并后 10/10 个实体含此字段 | 实体类型全名（如 aiops.service），告诉 UModel 这条实体属于哪个 entity_set 模型。 |
| `aiops.service` | 服务（微服务） | `__entity_id__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | stable_id(workspace, environment, kind, 逻辑key) | 09b8876149a55f0ab669e7a37c861d48<br>0457c7cc2f565f019f52a67618e54bf2 | 合并后 10/10 个实体含此字段 | UModel 实体唯一主键（32 位小写 hex UUIDv5）。同一逻辑实体跨源算出相同 UUID，实现跨源合并不重复建实体。 |
| `aiops.service` | 服务（微服务） | `__category__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'entity' | entity | 合并后 10/10 个实体含此字段 | UModel 写入协议字段，区分实体（entity）与关系（entity_link）。 |
| `aiops.service` | 服务（微服务） | `__method__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'Update' | Update | 合并后 10/10 个实体含此字段 | UModel 写入方法协议字段，采用更新/幂等写入语义。 |
| `aiops.service` | 服务（微服务） | `__first_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 首次观测时的 snapshot.observed_at（秒级 epoch）；跨源合并取 min | 1798187475（2026-12-25 16:31:15 北京时间）<br>1798187477（2026-12-25 16:31:17 北京时间） | 合并后 10/10 个实体含此字段 | 通过模型 first_observed_time_field 属性引用此字段名（不列在 fields 数组中）；代码写入整数秒级时间戳。 |
| `aiops.service` | 服务（微服务） | `__last_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | snapshot.observed_at（秒级 epoch）；跨源合并取 max | 1798187478（2026-12-25 16:31:18 北京时间）<br>1798187477（2026-12-25 16:31:17 北京时间） | 合并后 10/10 个实体含此字段 | 通过模型 last_observed_time_field 属性引用此字段名（不列在 fields 数组中）；不受 CMDB 保护限制，其他源刷新会更新时间，用于判断实体新鲜度。 |
| `aiops.service` | 服务（微服务） | `__keep_alive_seconds__` | int64（秒） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | sources.<写入源>.keep_alive_seconds | 90000<br>86400 | 合并后 10/10 个实体含此字段 | 写入 UModel 的保活时长（秒）。关键实测：该字段不在 CMDB 保护列表中，跨源合并会被后写入源的 keep_alive 覆盖（例如合并后 yshop-mall 取 trace 的 90000，而非 log 的 86400）。参考工程不调用过期接口；uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录，只有带时间范围的查询才过滤掉保活已过期的记录。 |

### 3.3 aiops.resource（资源（DB/K8s等），21 行）

| 实体类型 | 实体说明 | 字段名 | 字段类型 | 模型Schema声明情况 | 取值来源（子系统/程序） | 原始取值路径 / 配置项 | 当前子系统实际值（实测代表值） | 当前实测覆盖情况 | 备注和说明 |
|---|---|---|---|---|---|---|---|---|---|
| `aiops.resource` | 资源（DB/K8s等） | `id` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | UUIDv5(workspace, environment, 'resource', 'cmdb:'+设备id) | 43a55cb814f851c5b9db8ada20f8d848<br>90a90748c048567ea4bea7ac38f4c949 | 合并后 2/2 个实体含此字段 | 与 `__entity_id__` 相同；逻辑 key 为 entity_key_prefix+'设备id'（默认 'cmdb:54' 形式，实际如 'cmdb:60'）。 |
| `aiops.resource` | 资源（DB/K8s等） | `display_name` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.name → 设备 name 字段 | 电子商城数据库01<br>jm-poc | 合并后 2/2 个实体含此字段 | 实测 '电子商城数据库01'（60号）和 'jm-poc'（59号）。非 CMDB 源不产生 resource 实体。 |
| `aiops.resource` | 资源（DB/K8s等） | `environment` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | platform.environment | prod | 合并后 2/2 个实体含此字段 | 固定写 'prod'，参与实体 UUID 计算。 |
| `aiops.resource` | 资源（DB/K8s等） | `source` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 固定 'cmdb' | cmdb | 合并后 2/2 个实体含此字段 | 资源实体只有 CMDB 写入，所以 source 永远是 'cmdb'（受保护）。 |
| `aiops.resource` | 资源（DB/K8s等） | `observed_sources` | json_array | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 各源 source 并集 | ["cmdb"] | 合并后 2/2 个实体含此字段 | 因只有 CMDB 写资源实体，实测合并后仍为 ['cmdb']。 |
| `aiops.resource` | 资源（DB/K8s等） | `cmdb_id` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.id → 设备 id（int 54/59/60）转字符串 | 60<br>59 | 合并后 2/2 个实体含此字段 | 实测 '59'、'60'。注意覆盖了 CMDB 原始记录自带的字符串 cmdb_id（'CMDB-CI-0000000060'）。属 CMDB 保护字段。 |
| `aiops.resource` | 资源（DB/K8s等） | `resource_type` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.type（当前映射 model_category）的值 | database<br>k8s | 合并后 2/2 个实体含此字段 | 实测 'database'（60号）和 'k8s'（59号）。非 service/application 类别的设备全部归为 resource，并将该 category 存为 resource_type。 |
| `aiops.resource` | 资源（DB/K8s等） | `owner` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.owner → field_values.owner | 李四 | 合并后 1/2 个实体含此字段 | 实测 60 号有值 '李四'，59 号 field_values 无 owner 键故未写入（覆盖率 1/2）。值非 None 才写入。属 CMDB 保护字段。 |
| `aiops.resource` | 资源（DB/K8s等） | `status` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | status_field='status'（缺失回退 default_status='unknown'） | online | 合并后 2/2 个实体含此字段 | 实测 60/59 均为 'online'。属 CMDB 保护字段。 |
| `aiops.resource` | 资源（DB/K8s等） | `ip_address` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.ip_address → field_values.ip_address | （当前实例上未出现该键） | 合并后 0/2 个实体含此字段 | 当前实测未取到：纳入的 54/59/60 三台设备 field_values 中都没有 ip_address 键（全库 59 台中 11 台叫 ip_address、24 台叫 'IP' 大写）。本模型在 aiops.resource 上已声明此字段，因此只要映射路径对应该设备存在的键并采到非 None 值即可入库。属非保护列表字段但其他源不写它，不会被其他源覆盖。 |
| `aiops.resource` | 资源（DB/K8s等） | `hostname` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.hostname → field_values.hostname | mall-mysql | 合并后 1/2 个实体含此字段 | 实测 60 号有值 'mall-mysql'，59 号无此键（覆盖率 1/2）。模型已在 aiops.resource 声明该字段。未列入 CMDB 保护 8 字段，但其他源不写 hostname 所以不会被覆盖。 |
| `aiops.resource` | 资源（DB/K8s等） | `department` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.department → field_values.department | 技术部 | 合并后 1/2 个实体含此字段 | 实测 60 号 '技术部'，59 号缺失（覆盖率 1/2）。属 CMDB 保护字段。 |
| `aiops.resource` | 资源（DB/K8s等） | `version` | string | 已声明（基础模型） | CMDB（配置映射或接口字段） | fields.version → field_values.version | 8.0.46 | 合并后 1/2 个实体含此字段 | 实测 60 号 '8.0.46'，59 号缺失（覆盖率 1/2）。属 CMDB 保护字段。 |
| `aiops.resource` | 资源（DB/K8s等） | `__domain__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | platform.domain | aiops | 合并后 2/2 个实体含此字段 | 写入每个实体的 domain 标识；与模型 domain 一致，UModel 实体写入必填协议字段（双下划线系统属性）。 |
| `aiops.resource` | 资源（DB/K8s等） | `__entity_type__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | f'{platform.domain}.{实体kind}' | aiops.resource | 合并后 2/2 个实体含此字段 | 实体类型全名（如 aiops.service），告诉 UModel 这条实体属于哪个 entity_set 模型。 |
| `aiops.resource` | 资源（DB/K8s等） | `__entity_id__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | stable_id(workspace, environment, kind, 逻辑key) | 43a55cb814f851c5b9db8ada20f8d848<br>90a90748c048567ea4bea7ac38f4c949 | 合并后 2/2 个实体含此字段 | UModel 实体唯一主键（32 位小写 hex UUIDv5）。同一逻辑实体跨源算出相同 UUID，实现跨源合并不重复建实体。 |
| `aiops.resource` | 资源（DB/K8s等） | `__category__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'entity' | entity | 合并后 2/2 个实体含此字段 | UModel 写入协议字段，区分实体（entity）与关系（entity_link）。 |
| `aiops.resource` | 资源（DB/K8s等） | `__method__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'Update' | Update | 合并后 2/2 个实体含此字段 | UModel 写入方法协议字段，采用更新/幂等写入语义。 |
| `aiops.resource` | 资源（DB/K8s等） | `__first_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 首次观测时的 snapshot.observed_at（秒级 epoch）；跨源合并取 min | 1798187474（2026-12-25 16:31:14 北京时间） | 合并后 2/2 个实体含此字段 | 通过模型 first_observed_time_field 属性引用此字段名（不列在 fields 数组中）；代码写入整数秒级时间戳。 |
| `aiops.resource` | 资源（DB/K8s等） | `__last_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | snapshot.observed_at（秒级 epoch）；跨源合并取 max | 1798187474（2026-12-25 16:31:14 北京时间） | 合并后 2/2 个实体含此字段 | 通过模型 last_observed_time_field 属性引用此字段名（不列在 fields 数组中）；不受 CMDB 保护限制，其他源刷新会更新时间，用于判断实体新鲜度。 |
| `aiops.resource` | 资源（DB/K8s等） | `__keep_alive_seconds__` | int64（秒） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | sources.<写入源>.keep_alive_seconds | 86400 | 合并后 2/2 个实体含此字段 | 写入 UModel 的保活时长（秒）。关键实测：该字段不在 CMDB 保护列表中，跨源合并会被后写入源的 keep_alive 覆盖（例如合并后 yshop-mall 取 trace 的 90000，而非 log 的 86400）。参考工程不调用过期接口；uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录，只有带时间范围的查询才过滤掉保活已过期的记录。 |

### 3.4 aiops.dataset（数据集（元数据），18 行）

| 实体类型 | 实体说明 | 字段名 | 字段类型 | 模型Schema声明情况 | 取值来源（子系统/程序） | 原始取值路径 / 配置项 | 当前子系统实际值（实测代表值） | 当前实测覆盖情况 | 备注和说明 |
|---|---|---|---|---|---|---|---|---|---|
| `aiops.dataset` | 数据集（元数据） | `id` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | UUIDv5(workspace, environment, 'dataset', f'{source}:{dataset_name}') | 90d9640ed4615dd58cfb06f9a6bd789a<br>d1e6294d6c9e5b5a9c59787316ae0503 | 合并后 3/3 个实体含此字段 | 逻辑 key 形如 'log:app-log-*'、'metric:service-metrics'、'trace:service-traces'，因此不同源的同名数据集不会撞 ID。 |
| `aiops.dataset` | 数据集（元数据） | `display_name` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | Log: index_pattern；Metric: 固定 'service-metrics'；Trace: 固定 'service-traces' | service-metrics<br>app-log-* | 合并后 3/3 个实体含此字段 | 实测分别为 'app-log-*'、'service-metrics'、'service-traces'。Metric 与 Trace 的 dataset 名在代码里是固定字符串（未单独做配置项）。 |
| `aiops.dataset` | 数据集（元数据） | `environment` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | platform.environment | prod | 合并后 3/3 个实体含此字段 | 固定写 'prod'。 |
| `aiops.dataset` | 数据集（元数据） | `source` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 写入该 dataset 的适配器名 | metric<br>log | 合并后 3/3 个实体含此字段 | 实测 'log' / 'metric' / 'trace'。AlertAdapter 不创建 dataset 实体（告警模型里另有一个 event_set 模型，但适配器只写 alert 实体和 affects 关系）。 |
| `aiops.dataset` | 数据集（元数据） | `observed_sources` | json_array | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 各源 source 并集 | ["metric"]<br>["log"] | 合并后 3/3 个实体含此字段 | dataset key 含源名前缀，各源 dataset 互不相同，因此实测合并后仍各自只有单一源（['log'] / ['metric'] / ['trace']）。 |
| `aiops.dataset` | 数据集（元数据） | `dataset_kind` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | Log: 'log'；Metric: 'metric'；Trace: 'trace' | metric<br>log | 合并后 3/3 个实体含此字段 | 区分数据集种类。注意与模型 kind（log_set/metric_set/trace_set）不同，这里是实体属性 dataset_kind。 |
| `aiops.dataset` | 数据集（元数据） | `model_name` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | f'{domain}.{kind}.service'（如 aiops.log.service） | aiops.metric.service<br>aiops.log.service | 合并后 3/3 个实体含此字段 | 指向该数据集对应的模型名。注意它与遥测模型元素名（log_set 的 aiops.log.service 等）一致，但与实体类型（aiops.dataset）不同。实测 'aiops.log.service' 等 3 个值。 |
| `aiops.dataset` | 数据集（元数据） | `endpoint` | string | 已声明（基础模型） | 程序取各源配置 url | sources.<log\|metric\|trace>.url | http://vmauth.observe.io<br>http://log.observe.io | 合并后 3/3 个实体含此字段 | 写入采集该数据集对应子系统的根地址。实测 'http://log.observe.io'、'http://vmauth.observe.io'、'http://jaeger.observe.io'。 |
| `aiops.dataset` | 数据集（元数据） | `fields` | json_object | 已声明（基础模型） | Log / Metric 源各自写入（Trace 不写） | Log: _field_caps 响应 fields 原样；Metric: series 标签集合转 {标签名: {'type':'string'}} | Log dataset: 共 31 个字段映射对象（含 service_name: keyword/aggregatable=true, timestamp: date 等）<br>Metric dataset: {'app_id':'string','container':'string','env':'string','namespace':'string','pod':'string','service_name':'string'}（6个标签各映射为 {'type':'string'}）<br>Trace dataset: 无此键 | 合并后 2/3 数据集含此字段（trace 数据集不含） | Log 实测为 OpenSearch 返回的 31 个字段映射对象（含 service_name.keyword.aggregatable=true）；Metric 实测为 6 个标签类型对象（app_id、container、env、namespace、pod、service_name）。TraceAdapter 未传 fields，因此 trace 的 dataset 上没有这个键。 |
| `aiops.dataset` | 数据集（元数据） | `metric_names` | json_array | 已声明（基础模型） | Metric（指标子系统） | series 标签 `__name__` 去重排序（须匹配 Prom 指标名正则） | ["app:container_cpu_limit:cores", "app:container_cpu_usage:cores", "app:container_memory_limit:bytes", "app:container_memory_working_set:bytes", "app:container_network_transmit:rate_bytes", "app:container_restarts:total"…（共 7 项） | 合并后 1/3 个实体含此字段 | 仅 Metric dataset 写入，实测 7 个真实指标名数组。Log 与 Trace 创建 dataset 时未传该参数，所以只有 1/3 数据集含此字段。 |
| `aiops.dataset` | 数据集（元数据） | `__domain__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | platform.domain | aiops | 合并后 3/3 个实体含此字段 | 写入每个实体的 domain 标识；与模型 domain 一致，UModel 实体写入必填协议字段（双下划线系统属性）。 |
| `aiops.dataset` | 数据集（元数据） | `__entity_type__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | f'{platform.domain}.{实体kind}' | aiops.dataset | 合并后 3/3 个实体含此字段 | 实体类型全名（如 aiops.service），告诉 UModel 这条实体属于哪个 entity_set 模型。 |
| `aiops.dataset` | 数据集（元数据） | `__entity_id__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | stable_id(workspace, environment, kind, 逻辑key) | 90d9640ed4615dd58cfb06f9a6bd789a<br>d1e6294d6c9e5b5a9c59787316ae0503 | 合并后 3/3 个实体含此字段 | UModel 实体唯一主键（32 位小写 hex UUIDv5）。同一逻辑实体跨源算出相同 UUID，实现跨源合并不重复建实体。 |
| `aiops.dataset` | 数据集（元数据） | `__category__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'entity' | entity | 合并后 3/3 个实体含此字段 | UModel 写入协议字段，区分实体（entity）与关系（entity_link）。 |
| `aiops.dataset` | 数据集（元数据） | `__method__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'Update' | Update | 合并后 3/3 个实体含此字段 | UModel 写入方法协议字段，采用更新/幂等写入语义。 |
| `aiops.dataset` | 数据集（元数据） | `__first_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 首次观测时的 snapshot.observed_at（秒级 epoch）；跨源合并取 min | 1798187477（2026-12-25 16:31:17 北京时间）<br>1798187475（2026-12-25 16:31:15 北京时间） | 合并后 3/3 个实体含此字段 | 通过模型 first_observed_time_field 属性引用此字段名（不列在 fields 数组中）；代码写入整数秒级时间戳。 |
| `aiops.dataset` | 数据集（元数据） | `__last_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | snapshot.observed_at（秒级 epoch）；跨源合并取 max | 1798187477（2026-12-25 16:31:17 北京时间）<br>1798187475（2026-12-25 16:31:15 北京时间） | 合并后 3/3 个实体含此字段 | 通过模型 last_observed_time_field 属性引用此字段名（不列在 fields 数组中）；不受 CMDB 保护限制，其他源刷新会更新时间，用于判断实体新鲜度。 |
| `aiops.dataset` | 数据集（元数据） | `__keep_alive_seconds__` | int64（秒） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | sources.<写入源>.keep_alive_seconds | 86400<br>90000 | 合并后 3/3 个实体含此字段 | 写入 UModel 的保活时长（秒）。关键实测：该字段不在 CMDB 保护列表中，跨源合并会被后写入源的 keep_alive 覆盖（例如合并后 yshop-mall 取 trace 的 90000，而非 log 的 86400）。参考工程不调用过期接口；uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录，只有带时间范围的查询才过滤掉保活已过期的记录。 |

### 3.5 aiops.alert（告警（告警事件），22 行）

| 实体类型 | 实体说明 | 字段名 | 字段类型 | 模型Schema声明情况 | 取值来源（子系统/程序） | 原始取值路径 / 配置项 | 当前子系统实际值（实测代表值） | 当前实测覆盖情况 | 备注和说明 |
|---|---|---|---|---|---|---|---|---|---|
| `aiops.alert` | 告警（告警事件） | `id` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | UUIDv5(workspace, environment, 'alert', episode_key) | d7d1ae1d8f6c539fa9e80f62772fcffb<br>fde386421f3353aca434b08bbddb661b | 近7天样本（按规则映射） 5/5 个实体含此字段 | 以 episode 逻辑 key 计算 UUID。当前默认 24h 窗口无实体；示例值取自近 7 天夜莺历史告警按同一 UUID 规则计算的合并结果。 |
| `aiops.alert` | 告警（告警事件） | `display_name` | string | 已声明（基础模型） | Alert（夜莺子系统） | event.rule_name（为空回退 f'alert-{event_id}'） | HostCPUHighIowait | 近7天样本（按规则映射） 5/5 个实体含此字段 | 实测样本 'HostCPUHighIowait'。属 CMDB 保护列表内字段但告警实体不与 CMDB 同名，实际不会被 CMDB 影响。 |
| `aiops.alert` | 告警（告警事件） | `environment` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | platform.environment | prod | 近7天样本（按规则映射） 5/5 个实体含此字段 | 配置 'prod'。 |
| `aiops.alert` | 告警（告警事件） | `source` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 固定 'alert' | alert | 近7天样本（按规则映射） 5/5 个实体含此字段 | 告警实体固定来自 alert 适配器。 |
| `aiops.alert` | 告警（告警事件） | `observed_sources` | json_array | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 固定 ['alert'] | ["alert"] | 近7天样本（按规则映射） 5/5 个实体含此字段 | 告警实体仅 alert 源写入，无跨源合并变化。 |
| `aiops.alert` | 告警（告警事件） | `source_event_id` | string | 已声明（基础模型） | Alert（夜莺子系统） | event.id 转字符串 | 2598<br>2596 | 近7天样本（按规则映射） 5/5 个实体含此字段 | 夜莺当前表与历史表的记录 ID 可能不同。若 episode 合并把当前/历史两条记录并成一个实体，后处理的记录覆盖 source_event_id 为对应表的 id。示例：'2599'。 |
| `aiops.alert` | 告警（告警事件） | `rule_id` | string | 已声明（基础模型） | Alert（夜莺子系统） | event.rule_id 转字符串（缺失回退 ''） | 3 | 近7天样本（按规则映射） 5/5 个实体含此字段 | 夜莺告警规则 ID，示例 '3'。参与 episode 唯一标识拼接（须非空才用 episode key）。 |
| `aiops.alert` | 告警（告警事件） | `severity` | string | 已声明（基础模型） | Alert（夜莺子系统） | str(event.severity)（缺失默认 default_severity='unknown'） | 2 | 近7天样本（按规则映射） 5/5 个实体含此字段 | 原始接口返回数字 2，代码用 str() 转为字符串 '2' 后写入（与模型声明的 string 类型一致）。 |
| `aiops.alert` | 告警（告警事件） | `status` | string | 已声明（基础模型） | Alert（夜莺子系统） | is_recovered ∈ {True,1,'1'} 或 recover_time 非零 → 'recovered'，否则 'active' | active | 近7天样本（按规则映射） 5/5 个实体含此字段 | 实测近 7 天样本同时有 'recovered' 与 'active'。注意：episode 合并不做 OR 合并状态，直接后一条 update 前一条，因此若未恢复记录排在恢复记录之后会显示 active（当前分页顺序影响）。与 CMDB 设备 status 含义不同。 |
| `aiops.alert` | 告警（告警事件） | `trigger_time` | time | 已声明（基础模型） | Alert（夜莺子系统） | int(event.trigger_time or 0)（Unix 秒） | 1798028669（2026-12-23 20:24:29 北京时间）<br>1798020749（2026-12-23 18:12:29 北京时间） | 近7天样本（按规则映射） 5/5 个实体含此字段 | 代码写秒级整数时间戳（模型声明为 time 类型，UModel 按 epoch 秒处理时间字段）。示例见左值。 |
| `aiops.alert` | 告警（告警事件） | `recover_time` | time | 已声明（基础模型） | Alert（夜莺子系统） | int(event.recover_time or 0)（Unix 秒） | 0 | 近7天样本（按规则映射） 5/5 个实体含此字段 | 未恢复的记录 recover_time 为 null/0，代码统一转成整数 0（不是空值），因此该字段覆盖率是 100%，需结合 status 判断含义。示例见左值。 |
| `aiops.alert` | 告警（告警事件） | `tags` | json_object | 已声明（基础模型） | Alert（夜莺子系统） | tags_dict(event.tags_map or event.tags)（兼容字典、'k=v' 字符串列表、空格/逗号分隔字符串） | 共 17 个键的对象，示例键 ['cluster_id', 'cluster_name', 'container', 'endpoint', 'instance']（完整序列化 614 字符）<br>共 17 个键的对象，示例键 ['cluster_id', 'cluster_name', 'container', 'endpoint', 'instance']（完整序列化 614 字符） | 近7天样本（按规则映射） 5/5 个实体含此字段 | 把夜莺各种 tag 格式统一归一成 {字符串键: 字符串值} 字典。实测样本每条 17 个标签键值对。 |
| `aiops.alert` | 告警（告警事件） | `evidence_url` | string | 已声明（基础模型） | Alert（夜莺子系统） | 模板 {url}/alert-cur-events/{id}（active）或 {url}/alert-his-events/{id}（history），Go 可配，Python 写死 | http://n9e.observe.io/alert-his-events/2598<br>http://n9e.observe.io/alert-his-events/2596 | 近7天样本（按规则映射） 5/5 个实体含此字段 | 拼向夜莺前端/接口的告警详情链接。示例为真实夜莺地址拼接 ID 后的结果。 |
| `aiops.alert` | 告警（告警事件） | `correlation_status` | string | 已声明（基础模型） | 程序生成 / 配置 / 合并逻辑 | 命中 tags[service_labels 任一键] 非空 → 'service_label'；否则 'unmatched' | service_label | 近7天样本（按规则映射） 5/5 个实体含此字段 | 实测近 7 天样本命中第 2 顺位标签 service（因为样本 tags 里 service_name 为空、service 有值），所以 correlation_status='service_label'，并建立 alert -[affects]-> service 关系。未匹配到标签则标 unmatched 并记 warning，不乱猜服务。 |
| `aiops.alert` | 告警（告警事件） | `__domain__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | platform.domain | （当前无该类型实测实例） | 合并后: 0 个实例 | 写入每个实体的 domain 标识；与模型 domain 一致，UModel 实体写入必填协议字段（双下划线系统属性）。 |
| `aiops.alert` | 告警（告警事件） | `__entity_type__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | f'{platform.domain}.{实体kind}' | （当前无该类型实测实例） | 合并后: 0 个实例 | 实体类型全名（如 aiops.service），告诉 UModel 这条实体属于哪个 entity_set 模型。 |
| `aiops.alert` | 告警（告警事件） | `__entity_id__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | stable_id(workspace, environment, kind, 逻辑key) | （当前无该类型实测实例） | 合并后: 0 个实例 | UModel 实体唯一主键（32 位小写 hex UUIDv5）。同一逻辑实体跨源算出相同 UUID，实现跨源合并不重复建实体。 |
| `aiops.alert` | 告警（告警事件） | `__category__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'entity' | （当前无该类型实测实例） | 合并后: 0 个实例 | UModel 写入协议字段，区分实体（entity）与关系（entity_link）。 |
| `aiops.alert` | 告警（告警事件） | `__method__` | string | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 固定 'Update' | （当前无该类型实测实例） | 合并后: 0 个实例 | UModel 写入方法协议字段，采用更新/幂等写入语义。 |
| `aiops.alert` | 告警（告警事件） | `__first_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | 首次观测时的 snapshot.observed_at（秒级 epoch）；跨源合并取 min | （当前无该类型实测实例） | 合并后: 0 个实例 | 通过模型 first_observed_time_field 属性引用此字段名（不列在 fields 数组中）；代码写入整数秒级时间戳。 |
| `aiops.alert` | 告警（告警事件） | `__last_observed_time__` | int64（秒级 Unix 时间） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | snapshot.observed_at（秒级 epoch）；跨源合并取 max | （当前无该类型实测实例） | 合并后: 0 个实例 | 通过模型 last_observed_time_field 属性引用此字段名（不列在 fields 数组中）；不受 CMDB 保护限制，其他源刷新会更新时间，用于判断实体新鲜度。 |
| `aiops.alert` | 告警（告警事件） | `__keep_alive_seconds__` | int64（秒） | 未声明（协议系统字段） | 程序生成 / 配置 / 合并逻辑 | sources.<写入源>.keep_alive_seconds | （当前无该类型实测实例） | 合并后: 0 个实例 | 写入 UModel 的保活时长（秒）。关键实测：该字段不在 CMDB 保护列表中，跨源合并会被后写入源的 keep_alive 覆盖（例如合并后 yshop-mall 取 trace 的 90000，而非 log 的 86400）。参考工程不调用过期接口；uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录，只有带时间范围的查询才过滤掉保活已过期的记录。 |

## 4. 行数核对

第 2.1 节的数字与第 3 节的表格行数一致：aiops.application 20 行（其中模型声明 10 个）、aiops.service 26 行（其中模型声明 16 个）、aiops.resource 21 行（其中模型声明 13 个）、aiops.dataset 18 行（其中模型声明 10 个）、aiops.alert 22 行（其中模型声明 14 个），合计 107 行，与 2.1 一致。

## 5. 核实说明

下面两处关于保活和过期的表述，按 uModel v0.6.0 源码核实后做过更正。

| 位置 | 原来的写法 | 现在的写法 | 原因 |
|---|---|---|---|
| 3.1 到 3.5 中各实体 `__keep_alive_seconds__` 行的备注，共 5 处 | 靠 UModel 按它管理过期。 | 参考工程不调用过期接口；uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录，只有带时间范围的查询才过滤掉保活已过期的记录。 | uModel v0.6.0 的过期清理是空实现，保活到期不会删除记录；只有带时间范围的查询才过滤掉保活已过期的记录 |
| 2.2 aiops.resource 行 | 只增/改不删除，消失的设备靠 keep_alive 由 UModel 过期。 | 只增/改不删除，也不调用过期接口；uModel v0.6.0 的过期清理是空实现，消失的设备不会被删除，只有带时间范围的查询才过滤掉保活已过期的记录。 | 同上 |

参考工程的同步也只做新增和更新：写入方法固定是 Update，不调用 uModel 的过期接口。

## 6. 本表没有覆盖的内容

- 实体之间的关系（relation）。本表覆盖 5 类实体（entity_set）上的字段（含模型声明字段、代码可写的扩展属性、UModel 协议双下划线字段）。实体之间的关系（relation，如 contains / runs_on / calls / depends_on / has_dataset / affects 及其 `__src_entity_id__`、call_count 等属性）属于另一类写入对象，未混入本表。 关系的定义见 [UModel 模型设计](umodel-model.md) 第 3 节。
- Kubernetes。当前不接入。

