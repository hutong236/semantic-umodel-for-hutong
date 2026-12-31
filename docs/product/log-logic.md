# 日志子系统（OpenSearch）业务处理逻辑

> 前文的参考工程与线上样本保留原始口径。末节方案按[V1 决策表](product-decisions.md)执行。固定快照和补充夹具的期望值见[验收场景](acceptance-scenarios.md)。

> 以下实测与 Python 文件行号保留作历史对照。V1 使用 Go 实现，采集协议可对照 `semantic-umodel-main/go/internal/adapters/log.go`，正式转换与合成遵循[模型适配](model-adaptation.md)和[同步引擎](sync-engine.md)。具体参数见[工程化设计](log-engineering.md)。

本文整理日志子系统的业务处理逻辑：参考工程怎么连接 OpenSearch Dashboards、读了哪些数据、服务清单怎么从聚合里得到、字段怎么对应到 UModel 模型、数据怎么写入 uModel。模型定义见 [UModel 模型设计](umodel-model.md)，全部字段的取值路径见 [子系统字段表](subsystem-fields.md)。

**依据**　正文对每项内容注明来源：

| 来源 | 说明 |
|---|---|
| 代码 | 参考工程当前的处理逻辑，文件在 `ymall_aiops/` 下，以 `adapters/log.py` 为主 |
| 实测 12-23 | 参考工程对 observe.io 做的一次只读同步快照，保存在 `data/doctor/log.json` |
| 实测 12-25 | 《UModel实体字段来源与实测值.xlsx》记录的 observe.io 实测值，见 [子系统字段表](subsystem-fields.md) |
| 实测 12-28 | 2026-12-28 23:03 对 observe.io 的日志做的只读采集：字段能力 32 项、24 小时窗口聚合出 8 个服务、翻页行为验证、参考工程流水线 dry-run。采集脚本在 `/tmp/log-probe/` |

observe.io 上的这个服务是 OpenSearch Dashboards，参考工程经它安装的 console 代理（`/api/console/proxy`）访问，软件版本号没有查到。索引模式是 `app-log-*`，字段里有 `_data_stream_timestamp`、`_doc_count` 这类 data stream 元字段和 `kubernetes.*` 前缀的容器字段（实测 12-28），形态是容器日志采集写入的 data stream。

**与新产品的关系**　第 2 到 9 节描述参考工程现在的做法，每项注明来源。新产品的处理流程和变量见 [日志工程化](log-engineering.md)。2026-12-28 起同步的整体结构改为"各子系统把原始数据存入本地库，全部按实体合成后一次写入"，见 [同步引擎](sync-engine.md)。受影响的是本文第 6 节的保护规则和 7.1 的第 8 到 10 步，这两部分描述的合并与写入方式不再采用；字段、归属和关系的对应关系不变。 2026-12-31 起产品是模型驱动的：这里的对应关系配置在默认映射里（[模型适配](model-adaptation.md) 第 3、5 节），换一套模型时按新模型重新配，机制见该文。

## 1. 结论

日志同步做三件事：读取索引的字段能力表（不读日志正文），按服务字段做 composite 聚合得到最近一段时间内写过日志的服务清单，每个服务产生一个服务实体并与日志数据集建立 has_dataset 关系。

当前在 observe.io 上的实际结果（实测 12-28）：索引有 32 个字段、17 个可聚合；最近 24 小时窗口内 8 个服务写过日志，文档数合计 123754 条；参考工程流水线 dry-run 产生 10 个实体（应用 1、服务 8、数据集 1）和 15 条关系（contains 7、has_dataset 8），提示 0 条。8 个服务里 7 个在服务名单里，`xxl-job-admin` 不在名单里（名单里记录的名字是 `yshop-xxljob`），见第 10 节 L6。

已知缺陷 F-02：聚合响应里的 `terminated_early` 被当成致命错误（`log.py:48-49`）。observe.io 上两个时间窗口都没有出现这个标志，24 小时采集正常（实测 12-28）；已知 kiri 集群上回看 24 小时必失败、1 小时正常。新产品的处理建议见第 10 节 L1。

## 2. 连接方式与当前用到的配置

### 2.1 连接方式

| 项 | 值 | 依据 |
|---|---|---|
| 地址 | `http://log.observe.io` | `config.toml:69` |
| 访问方式 | 经 Dashboards 的 console 代理：`POST /api/console/proxy?path=<上游路径>&method=<方法>`，请求头带 `osd-xsrf: true`。上游路径形如 `app-log-*/_field_caps` | `config.toml:71`、`http.py:115-121` |
| 认证 | basic。每个请求在 `Authorization` 头里带 `Basic <base64(用户名:密码)>` | `config.toml:72`、`http.py:67-70` |
| 凭据来源 | 环境变量 `LOG_USERNAME`、`LOG_PASSWORD`，参考工程从项目根目录的 `.env` 加载 | `config.toml:73-74`、`config.py:50` |
| 超时与重试 | 超时 20 秒；429、5xx 和网络错误最多重试 3 次 | `http.py:32-33`、`http.py:100-109` |
| 响应上限 | 单个响应超过 32 MB 报错 | `http.py:78-80` |
| 部分数据 | 响应带 `isPartial: true` 时报错，不采用 | `http.py:88-89` |

### 2.2 当前配置项

来源：`config.toml:68-90`。

| 配置项 | 当前值 | 作用 | 依据 |
|---|---|---|---|
| `index_pattern` | `app-log-*` | 请求的索引模式，也是数据集实体的名称 | `config.toml:78`、`log.py:18` |
| `service_field` | `service_name` | composite 聚合按这个字段分桶，即服务名取自哪个日志字段 | `config.toml:79`、`log.py:38` |
| `time_field` | `timestamp` | 时间窗过滤用哪个时间字段 | `config.toml:80`、`log.py:41` |
| `filters` | `app_id = "mall"`、`"env.keyword" = "prod"` | 聚合查询附加的 term 过滤，每项一个等值条件 | `config.toml:88-90`、`log.py:42` |
| `lookback_seconds` | `86400` | 时间窗长度。窗口是 `[采集时刻-86400, 采集时刻]`，不是上一个整点起 | `config.toml:83`、`log.py:41` |
| `max_fields` | `2000` | 字段能力表的字段数上限，超过报错 | `config.toml:86`、`log.py:24-25` |
| `page_size` | `100` | composite 聚合每页取多少个桶 | `config.toml:84`、`log.py:38` |
| `max_pages` | `100` | 最多翻多少页，超过报错 | `config.toml:85`、`log.py:37` |
| `environment_field` | `env` | 参考工程生成 storage_link 映射时用，适配器采集不用 | `config.toml:81`、`model.py:64-65` |
| `level_field` | `severity` | 同上 | `config.toml:82`、`model.py:64-65` |
| `url` | `http://log.observe.io` | Dashboards 根地址，也是数据集实体的 `endpoint` | `config.toml:69`、`log.py:32` |
| `transport` | `dashboards` | 经 console 代理访问；不是这个值时用普通 HTTP 客户端直连 | `config.toml:71`、`log.py:13-14` |
| `auth` | `basic` | 见 2.1 | `config.toml:72` |
| `enabled`、`interval_seconds`、`keep_alive_seconds` | `true`、`300`、`86400` | 启用开关、同步间隔、保活时间 | `config.toml:75-77` |

### 2.3 这些配置对应的数据

**索引与字段**。`index_pattern` 是 `app-log-*`，字段能力表返回 32 个字段（实测 12-28）。`service_field`（service_name，keyword）、`time_field`（timestamp，date）和 `filters` 用到的 `app_id`、`env.keyword` 都在其中且可聚合（实测 12-28），这四个字段是聚合查询能执行的前提，适配器对 `service_field` 有专门校验（`log.py:28-31`）。

**聚合桶**。`service_field` 决定桶的划分：每个桶是一个服务名和它在窗口内的文档数。桶的结构由代码固定：`key.service` 是服务名，`doc_count` 是文档数（`log.py:38`、`log.py:56`）。

**查询条件**。`filters` 的两项变成聚合查询里的 term 条件：`app_id = mall` 和 `env.keyword = prod`（`log.py:42`）。`env` 是 text 字段，过滤用的是它的 keyword 子字段 `env.keyword`；`app_id` 本身是 keyword。这两个条件把范围限定在 mall 应用的生产日志。

## 3. 这个子系统有哪些数据和字段

### 3.1 读取数据的接口

参考工程只发两类请求，都是经 console 代理的聚合和元数据查询，不读日志正文：

| 接口 | 方法 | 用途 | 参考工程怎么用 |
|---|---|---|---|
| `GET /<index_pattern>/_field_caps?fields=*&ignore_unavailable=true` | GET，经代理 | 字段能力表：索引里有哪些字段、各自的类型、可搜索、可聚合 | 每轮 1 次（`log.py:20`）。结果存进数据集实体的 `fields` |
| `POST /<index_pattern>/_search` | POST，经代理 | composite terms 聚合，`size: 0`，按 `service_field` 分桶 | 每轮至少 2 次：翻页直到响应里没有 `after_key`（`log.py:37-61`）。实测一页装下全部桶时也返回 `after_key`，第二页 0 桶后停止（实测 12-28） |

两个保护：翻页游标不前进时报错（`log.py:62-66`）；翻页超过 `max_pages` 报错（`log.py:67`）。

### 3.2 字段能力响应（_field_caps）的字段

响应的顶层键是 `fields` 和 `indices`（实测 12-28）。适配器只使用 `fields`（`log.py:21`）：

| 内容 | 结构 | 说明 |
|---|---|---|
| `fields` | 每项是 字段名 → 类型名 → `{type, searchable, aggregatable, …}` | 一个字段可以有多个类型项，例如 `stream`（text）和它的子字段 `stream.keyword`（keyword）是两个条目（实测 12-23 快照） |
| `indices` | 字段出现在哪些索引 | 适配器不使用 |

字段能力表是数据集实体 `fields` 字段的数据来源，也是新产品里"数据集有哪些字段"这个问题的答案。

### 3.3 聚合响应（_search）的字段

响应的顶层键是 `_shards`、`aggregations`、`hits`、`timed_out`、`took`（实测 12-28）：

| 内容 | 结构 | 适配器怎么用 |
|---|---|---|
| `aggregations.services.buckets` | 每项 `{key: {service: <服务名>}, doc_count: <文档数>}` | 每个桶建一个服务实体（`log.py:54-56`） |
| `aggregations.services.after_key` | 翻页游标，如 `{"service": "yshop-weixin"}` | 有就带着它请求下一页（`log.py:58-62`） |
| `timed_out` | boolean | 为 true 报错（`log.py:46`） |
| `_shards.failed` | integer | 非 0 报错（`log.py:46`）。实测 12-28：total 3、successful 3、skipped 0、failed 0 |
| `terminated_early` | boolean | 为 true 报错（`log.py:48-49`）。这个键只在聚合提前终止时出现，实测两个窗口的响应里都没有它（实测 12-28） |
| `hits.total` | `{value, relation}` | 不使用。实测 12-28 是 `{value: 10000, relation: "gte"}`，即下限口径，命中总数超过 10000 时只显示 10000 |
| `took` | integer | 不使用。实测 12-28 的一次同形查询耗时 19 毫秒 |

### 3.4 索引里的字段

32 个字段分两类（实测 12-28）。业务字段 20 个：

| 字段 | 类型 | 可聚合 |
|---|---|---|
| `@timestamp` | date | 是 |
| `app_id` | keyword | 是 |
| `attributes` | flat_object | 否 |
| `env` | text | 否 |
| `env.keyword` | keyword | 是 |
| `kubernetes` | object | 否 |
| `kubernetes.container_image` | keyword | 是 |
| `kubernetes.container_name` | keyword | 是 |
| `kubernetes.host` | keyword | 是 |
| `kubernetes.namespace_name` | keyword | 是 |
| `kubernetes.pod_name` | keyword | 是 |
| `message` | text | 否 |
| `service_name` | keyword | 是 |
| `severity` | keyword | 是 |
| `span_id` | keyword | 是 |
| `stack_trace` | text | 否 |
| `stream` | text | 否 |
| `stream.keyword` | keyword | 是 |
| `timestamp` | date | 是 |
| `trace_id` | keyword | 是 |

元字段 12 个：`_data_stream_timestamp`、`_doc_count`、`_feature`、`_field_names`、`_id`、`_ignored`、`_index`、`_nested_path`、`_routing`、`_seq_no`、`_source`、`_version`，其中 `_id`、`_index`、`_seq_no` 可聚合。业务字段可聚合的共 14 个，加元字段 3 个，合计 17 个（实测 12-28）。

三点说明：

- 索引里有两个时间字段：`@timestamp` 和 `timestamp`，参考工程配置用的是 `timestamp`（`config.toml:80`）。两个字段都有值，见第 8 节的变更处理。
- `message`、`stack_trace` 是 text 类型，不可聚合。参考工程从不读取它们的值，聚合响应里也不含正文。
- `service_name` 是 keyword，桶里的服务名就是日志文档里 `service_name` 字段的原值，例如 `yshop-mall`。

## 4. 字段对应关系：日志到 UModel

### 4.1 记录字段到实体字段

来源：`log.py:32`（数据集）、`log.py:54-57`（服务）、`semantics.py:89-99`（服务字段）。“字段来自哪里”一列是实测 12-28 的结果。

| UModel 字段 | 写入哪些实体 | 含义 | 日志取值路径 | 字段来自哪里 | 转换与缺省规则 |
|---|---|---|---|---|---|
| `service_key` | 服务 | 服务名，经 `identity.aliases` 归一 | 聚合桶 `key.service`，再查别名表 | 聚合桶 | 桶键来自 keyword 字段，不会为空；为空时报错（`semantics.py:91-92`） |
| `display_name` | 服务 | 与 `service_key` 相同 | 同 `service_key` 的归一结果 | 聚合桶 | 参考工程两者取同一个值（`semantics.py:97`） |
| `service_name_log` | 服务 | 日志观测到的原始服务名，不经别名归一 | 聚合桶 `key.service` | 聚合桶 | 非日志源的服务实体没有这个字段（`semantics.py:96`） |
| `identity_status` | 服务 | 身份状态 | 程序生成 | | 日志产生的服务是 `mapped`（在名单里）或 `discovered`（不在），见 5.3 |
| `display_name` | 数据集 | 索引模式 | `index_pattern` 配置 | 配置 | `app-log-*` |
| `fields` | 数据集 | 索引的字段能力表 | `_field_caps` 响应的 `fields` 对象原样 | 字段能力响应 | 32 项、约 3 KB（实测 12-28）。模型里声明为 json_object |
| `endpoint` | 数据集 | 采集根地址 | `sources.log.url` | 配置 | `http://log.observe.io` |
| `dataset_kind`、`model_name` | 数据集 | 数据集种类、对应的 log_set 元素名 | 程序固定 | | `log`、`aiops.log.service`（`semantics.py:124-126`） |

聚合桶的 `doc_count`（窗口内文档数）参考工程没有写入任何实体字段，只在原始响应里。新产品要不要把它带进候选或报告，见 [日志工程化](log-engineering.md) 第 9 节 L-E4。

### 4.2 程序生成的字段

| 字段 | 取值 | 规则 |
|---|---|---|
| `id`、`__entity_id__` | 32 位小写十六进制 | UUIDv5，见 5.2 |
| `environment` | `prod` | `platform.environment`（`semantics.py:64`、`semantics.py:79`） |
| `source` | `log` | 写入方的源名称 |
| `observed_sources` | `["log"]` | 本次观测到该实体的源 |
| `__domain__`、`__entity_type__`、`__category__`、`__method__` | 见 [UModel 模型设计](umodel-model.md) 8.2 | uModel 的协议字段 |
| `__first_observed_time__`、`__last_observed_time__` | 本次采集时间 | 合并时分别取最早和最晚 |
| `__keep_alive_seconds__` | `86400` | `sources.log.keep_alive_seconds`（`config.toml:77`） |

上表的 `source`、`observed_sources` 和两个观测时间、保活时间，在参考工程里还会被合并步骤改写，见第 6 节。新产品里它们的取值规则见 [同步引擎](sync-engine.md) 4.4。

### 4.3 关系

来源：`log.py:57`（has_dataset）、`semantics.py:100-104`（contains）、`semantics.py:107-122`（关系记录）。

| UModel 关系上的字段 | 取值 | 规则 |
|---|---|---|
| `__relation_type__` | `has_dataset` 或 `contains` | has_dataset 每个服务一条；contains 按服务名单推导，见 5.6 |
| `__src_entity_id__`、`__dest_entity_id__` | 两端实体 ID | has_dataset 是服务 → 数据集；contains 是应用 → 服务 |
| `evidence_kind` | `configured_application_membership` | 只有 contains 有，标明它来自配置推导（`semantics.py:104`） |
| `source`、`environment` | `log`、`prod` | |
| 协议字段 | 同实体 | `__category__` 固定为 `entity_link` |

has_dataset 关系上没有附加业务属性（实测 12-23 快照）。

### 4.4 当前对应关系里要知道的六点

1. **`terminated_early` 被当成致命错误（F-02）。** 聚合提前终止时整次采集报错（`log.py:48-49`）。observe.io 当前没有触发（实测 12-28）；kiri 集群上 24 小时窗口必失败。处理建议见第 10 节 L1。
2. **数据集实体的 `fields` 是整份字段能力表。** 当前 32 项约 3 KB，配置上限是 2000 项（`log.py:24-25`）。它与"只写模型声明的字段"不冲突：`fields` 在 `aiops.dataset` 里声明为 json_object（[UModel 模型设计](umodel-model.md) 2.5），写入的属性名是模型声明的；"值为文本"只适用于声明为 string 的字段。见第 10 节 L4。
3. **索引里有两个时间字段。** `@timestamp` 和 `timestamp` 都是 date（实测 12-28），参考工程用 `timestamp`。换成 `@timestamp` 聚合结果相同这一点没有验证，因为两个窗口内两者的覆盖范围没有分别核对。
4. **服务名与名单有一个对不上。** 名单 11 项里有 `yshop-xxljob`（`config.toml:20`），日志里的服务名是 `xxl-job-admin`（实测 12-28）。它按 `discovered` 处理，没有 contains 关系。见第 10 节 L6。
5. **`environment_field`、`level_field` 适配器不用。** 它们只在参考工程生成 storage_link 的 `fields_mapping` 时使用（`model.py:64-65`）。适配器的查询里没有环境、级别字段。
6. **每轮至少发两次 `_search`。** 实测桶数少于每页上限时响应里也有 `after_key`，第二页 0 桶后停止（实测 12-28）。所以每轮固定是 1 次 `_field_caps` 加至少 2 次 `_search`，全部响应合计不到 4 KB。

## 5. 数据怎么对应到 UModel 模型

### 5.1 产生哪些实体

| 实体 | 数量 | 来源 | 依据 |
|---|---|---|---|
| 数据集 `aiops.dataset` | 每轮 1 个 | 索引 `app-log-*` 整体是一个数据集 | `log.py:32` |
| 服务 `aiops.service` | 每个桶 1 个 | 聚合桶，即窗口内写过日志的每个服务 | `log.py:54-56` |
| 应用 `aiops.application` | 0 或 1 个 | 按服务名单推导，只带 ID 的候选，见 5.6 | `semantics.py:100-104` |

12-23 快照是 4 个实体：数据集 1、服务 2（yshop-mall、yshop-gateway）、应用 1。12-28 实测是 10 个实体：服务从 2 个变 8 个。服务数随窗口内的活跃服务变化，数据集和应用的数量固定。

日志适配器每轮不产生模型元素：12-23 快照的 `elements` 是空数组。存储元素 `aiops.storage.log`、log_set 元素 `aiops.log.service` 和关联元素在模型里已存在（[UModel 模型设计](umodel-model.md) 第 4、5 节）。

### 5.2 实体 ID

按 [UModel 模型设计](umodel-model.md) 第 7 节的 UUIDv5 规则生成（`semantics.py:9-10`）：

| 实体类型 | 业务键 | 当前值和 ID |
|---|---|---|
| dataset | `log:<index_pattern>`，即 `log:app-log-*` | `d1e6294d6c9e5b5a9c59787316ae0503`（实测 12-23） |
| service | 桶里的服务名，经 `identity.aliases` 归一 | 如 `yshop-mall` → `09b8876149a55f0ab669e7a37c861d48`（实测 12-23） |
| application | `cmdb:<application_cmdb_id>`，即 `cmdb:54` | `0f597b3349a35192a0f5439db2fe0558` |

同一个服务名在日志、指标、Trace、夜莺里算出相同的 ID，这是各子系统的服务能合并成一个实体的机制。别名归一在 ID 计算之前：桶键先查 `identity.aliases`，命中就用归一后的名字做业务键（`semantics.py:92-93`）。

### 5.3 服务的身份

日志产生的服务（`semantics.py:89-99`）：

| 字段 | 取值 |
|---|---|
| `service_key`、`display_name` | 桶键经 `identity.aliases` 归一后的名字 |
| `service_name_log` | 桶键原值，不经归一 |
| `identity_status` | 名单内 `mapped`，名单外 `discovered`。日志永远不会写 `verified`，那只属于 CMDB 的服务设备（`semantics.py:94`） |
| 其余字段 | 不写。`cmdb_id`、`owner`、`status`、`department`、`version` 只由 CMDB 提供 |

12-28 的 8 个服务里 7 个是 `mapped`，`xxl-job-admin` 是 `discovered`（实测 12-28 dry-run）。

### 5.4 关系映射与合法组合

日志产生两种关系，端点组合都在模型的 9 种关系元素里（[UModel 模型设计](umodel-model.md) 第 3 节）：

| 关系 | 起点 → 终点 | 对应的模型元素 | 产生规则 |
|---|---|---|---|
| `has_dataset` | 服务 → 数据集 | `aiops.service_has_dataset_dataset` | 每个桶的服务各连一条到日志数据集（`log.py:57`） |
| `contains` | 应用 → 服务 | `aiops.application_contains_service` | 按服务名单推导，见 5.6 |

### 5.5 报错而不是跳过的两种情况

与 CMDB 不同，日志的转换没有"跳过并记提示"的路径，两类异常直接让整次采集失败：

| 情况 | 行为 | 依据 |
|---|---|---|
| 桶键为空字符串 | 报错 `Service name is empty`，整次采集失败 | `semantics.py:91-92`。桶键来自 keyword 聚合，正常不会为空，这是防御性校验 |
| 关系的端点不在本轮实体里 | 报错 `Dangling relation endpoint` | `semantics.py:128-132`。has_dataset 的数据集和 contains 的应用都在本轮生成，正常不会发生 |

没有桶之外的跳过情况：一个桶就是一个服务，不存在归属歧义。窗口内 0 个桶不是错误，见第 10 节 L5。

### 5.6 按服务名单推导的关系

桶键归一后在 `identity.service_keys` 里、并且配置了 `application_cmdb_id` 时，程序建立"应用 → 服务"的 contains 关系，并给出一个应用候选（`semantics.py:100-104`）。关系带 `evidence_kind: configured_application_membership`。应用候选的字段是 `cmdb_id` 和 `display_name`（`semantics.py:102-103`），这是参考工程的做法；新产品里应用候选只带 ID，字段全部取 CMDB，见 [同步引擎](sync-engine.md) 4.1。

12-28 的 7 条 contains 都来自这条规则（实测 12-28 dry-run）。

## 6. 与 CMDB 共享实体时的字段归属

本节描述参考工程的做法。新产品不再有合并这一步，也没有保护字段：每个字段由哪个子系统提供，在合成时直接规定，见 [同步引擎](sync-engine.md) 4.1、4.2。CMDB 侧的细节见 [CMDB 业务处理逻辑](cmdb-logic.md) 第 6 节。

参考工程里，日志转换后与本地缓存合并：已有记录的 `source` 是 cmdb 时，8 个保护字段保持 CMDB 值（`state.py:69-71`）；服务的 `__last_observed_time__` 取最晚、`observed_sources` 取并集（`state.py:73-76`）。日志先于指标、Trace 写入，所以参考工程里服务和数据集的 `source` 多数后来被覆盖成了别的源（12-25 实测，`yshop-mall` 的 `source` 是 `trace`）。

新结构下的归属：

| 字段 | 归属 |
|---|---|
| `service_key`、`display_name` | 归一后的服务名，各提供方一致 |
| `cmdb_id`、`owner`、`status`、`department`、`version` | 只取 CMDB，没有就写空字符串 |
| `service_name_log` | 只取日志。日志没观测到的服务写空字符串 |
| `identity_status` | 按顺序：CMDB 有服务设备 `verified`；名单内 `mapped`；否则 `discovered` |
| 数据集 `log:app-log-*` 的全部字段 | 只取日志 |
| `source` | 服务被多源观测时 CMDB 优先，否则按固定顺序取第一个；数据集固定是 `log` |
| `observed_sources`、`__last_observed_time__` | 全部提供方；观测时间取最大值 |

## 7. 数据怎么更新到 UModel

本节描述参考工程的做法：每个子系统各跑一轮，转换后与本地缓存合并，再写入 uModel。新产品改为原始数据入库、全部按实体合成后一次写入，见 [同步引擎](sync-engine.md)；日志自己的流程见 [日志工程化](log-engineering.md) 第 4 节。7.2 的接口和写入方式不变，见 [CMDB 业务处理逻辑](cmdb-logic.md) 7.2。

### 7.1 一次同步的步骤

来源：`log.py:17-67`、`base.py:18-25`、`pipeline.py:15-35`。

| 步骤 | 做什么 | 失败时 |
|---|---|---|
| 1 | 获取本地状态库的文件锁 | 另一个进程持有锁，报错退出 |
| 2 | 重放上次的待写数据 | 写入失败则报错，数据保留 |
| 3 | `_field_caps` 取字段能力表 | 报错，本轮不产生任何写入 |
| 4 | 校验：字段数不超 `max_fields`；`service_field` 在字段表里且可聚合 | 报错，同上 |
| 5 | `_search` composite 聚合并翻页，校验 `timed_out`、失败分片、`terminated_early`、游标前进、页数上限 | 任一命中报错，同上 |
| 6 | 每个桶建服务实体和 has_dataset 关系；名单内的服务另建 contains 关系和应用候选 | 桶键为空报错 |
| 7 | 校验快照：每条关系的端点都在本轮实体里，整份可序列化 | 报错 |
| 8 | 与本地缓存合并，应用保护规则 | |
| 9 | 写入 uModel：先模型元素（日志为空批），再实体，再关系 | 失败则数据留在待写队列 |
| 10 | 全部成功后更新本地缓存和游标 `last_success_at` | |

窗口内没有桶时，步骤 6 产生 0 个服务和 0 条 has_dataset，仍记一条提示 `No log service labels matched the configured time window and filters; mappings were collected but recent log freshness is unverified`，采集算成功（`log.py:58-61`）。12-23 和 12-28 的实测都没有出现这条提示。

### 7.2 写入 uModel

与 CMDB 相同：实体写入 `POST /api/v1/entitystore/<ws>/entities:write`，关系写入 `relations:write`，每批 100 条，全部接受才算成功，失败留在待写队列下次先重放（`umodel.py:41-53`）。每条记录的写入方式都是 Update，uModel 里没有就创建，有就整体替换，只保留首次观测时间。

日志与 CMDB 的差别只有一点：日志每轮的模型元素批次是空的（12-23 快照 `elements: []`），参考工程写入器对空批直接跳过（`umodel.py:34-35`）。

### 7.3 同步方式和频率

| 项 | 值 | 说明 |
|---|---|---|
| 同步方式 | 窗口式全量 | 每次取最近 `lookback_seconds` 的服务清单，不是按游标增量。游标只记录上次成功时间（`base.py:24`） |
| 回看窗口 | 86400 秒 | `config.toml:83`。代码默认 3600（`log.py:41`），配置覆盖为 24 小时 |
| 间隔 | 300 秒 | `sources.log.interval_seconds`，守护进程模式下生效 |
| 保活时间 | 86400 秒 | `config.toml:77` |
| 执行顺序 | 排第二 | 五个子系统按 cmdb、log、metric、trace、alert 的顺序同步（`adapters/__init__.py:7`） |

窗口是滚动的：24 小时窗口加 300 秒间隔，一个服务停止写日志后，最多再被观测到约一天。

## 8. 源端的变更怎么处理

| OpenSearch 里的变更 | 当前行为 | uModel 里的结果 |
|---|---|---|
| 窗口内出现新的服务名 | 下次同步产生新桶和新服务实体 | 新建，`identity_status` 按名单判定 |
| 服务停止写日志（桶消失） | 本轮不再由日志产生该服务候选 | 服务实体保留（指标、Trace 仍可能提供它）；日志的 `observed_sources` 贡献在合成时按当轮计算 |
| 服务改名（桶键变化） | 旧名消失、新名出现，按两个服务处理 | 新建新实体，旧实体和它的关系保留 |
| 索引新增字段（字段能力表多一项） | 数据集实体的 `fields` 更新 | 更新 |
| 索引里两个时间字段的取值不同步 | 不处理，窗口按配置的 `time_field` 过滤 | 窗口内服务的判定跟着 `time_field` 走 |
| 索引被删或模式匹配不到索引 | `_field_caps` 返回空 `fields`，`service_field` 校验失败 | 采集报错，本轮不写入（S2），uModel 保留上一轮数据 |
| 字段数超过 `max_fields`（2000） | 报错 `Log field cap exceeded` | 同上 |
| 聚合超时或有失败分片 | 报错（`log.py:46-47`） | 同上 |
| 聚合提前终止 `terminated_early` | 报错（`log.py:48-49`，F-02）。kiri 集群 24 小时窗口必失败 | 同上。新产品见第 10 节 L1 |
| 过滤条件对应的值变化（如应用标识不再是 mall） | 桶数变化，服务清单跟着变 | 相应的实体在后续轮次不再出现，只报告不删除 |

当前没有任何显式的过期或删除操作。新产品增加两条：消失的服务在同步结果里报告为"消失的记录"；桶键为空不再中断整轮，记一条提示并跳过该桶，见 [日志工程化](log-engineering.md) 第 9 节 L-E6。

## 9. 实测记录

2026-12-28 23:03 对 observe.io 的日志做了只读采集，经参考工程的 `DashboardsProxyClient`，只发了 `_field_caps` 和 `size: 0` 的聚合，没有读取日志正文，没有向 uModel 写入数据。

| 项 | 结果 |
|---|---|
| 服务形态 | OpenSearch Dashboards 的 console 代理。软件版本号没有查到 |
| 分片 | total 3、successful 3、skipped 0、failed 0 |
| 字段能力 | 32 个字段（业务 20、元字段 12），可聚合 17 个，响应 3025 字节 |
| 24 小时聚合 | 8 个服务，桶文档数合计 123754，响应 723 字节 |
| 1 小时聚合 | 2 个服务（yshop-gateway 706、yshop-mall 4571），命中 5277，响应 383 字节 |
| `terminated_early` | 两个窗口的响应里都没有这个键 |
| `hits.total` 口径 | `{value: 10000, relation: "gte"}`，是下限，总数超过 10000 只显示 10000 |
| 翻页 | 第一页 8 桶、`after_key` 为 `{"service": "yshop-weixin"}`；第二页 0 桶、无 `after_key`，响应 235 字节 |
| dry-run（参考工程流水线，apply=False） | 实体 10（应用 1、服务 8、数据集 1），关系 15（contains 7、has_dataset 8），提示 0，数据集 `fields` 32 项 |
| 名单比对 | 8 个服务里 7 个在 `service_keys` 里；`xxl-job-admin` 不在（名单里是 `yshop-xxljob`） |
| 24 小时窗口的服务和文档数 | yshop-mall 105853、yshop-gateway 16200、yshop-upms 440、yshop-monitor 307、yshop-weixin 355、xxl-job-admin 258、yshop-auth 187、yshop-gen 154 |

历史实测对照：

| 来源 | 结果 |
|---|---|
| 实测 12-23（`data/doctor/log.json`） | 实体 4（数据集 1、服务 2、应用 1），关系 4（contains 2、has_dataset 2），提示 0，数据集 `fields` 32 项，观测时间 1798011857 |
| 实测 12-25（[子系统字段表](subsystem-fields.md) 3.4） | 服务 2 个（yshop-mall、yshop-gateway），数据集 `fields` 记录 31 项 |
| 实测 12-28 | 服务 8 个，数据集 `fields` 32 项 |

`fields` 的项数 12-25 记录 31、12-23 和 12-28 都是 32。差在哪一项没有核对，12-25 的原始响应没有保存，以两次实测的 32 项为准。

采集脚本在 `/tmp/log-probe/`，是 `probe.py`、`probe2.py`、`probe3.py` 和自检脚本 `check.py`。结果在 `/tmp/log-probe/result.json`，不含凭据和 IP 值。这个目录会被系统清理，需要长期保留时应放进项目。

## 10. 本版默认决定

| 编号 | 事项 | 建议 | 依据 |
|---|---|---|---|
| L1 | `terminated_early` 怎么处理（F-02） | 出现就把窗口缩到 3600 秒重试一次；重试成功就采用小窗数据并记一条提示"服务清单基于最近 1 小时"；仍失败才判采集失败，本轮不写入 | kiri 上 24 小时必失败、1 小时正常；observe.io 上 24 小时正常（实测 12-28）。缩窗后的结果对小窗是完整的，好过带着不完整的服务清单继续（服务清单是身份对齐和 contains 关系的依据，缺了没有规律） |
| L2 | 原始层存什么 | 存三份：字段能力表原样（`fields` 对象）、每页聚合响应原样（桶、`after_key`、标志位）、本次查询的条件和时间窗 | 原始层存接口返回的结果不做映射（[同步引擎](sync-engine.md) 2.1）；服务清单只对当时的窗口和过滤条件成立，条件必须随结果一起保存 |
| L3 | 哪些服务进入转换 | 默认全部桶进入转换；采集配置里可以配排除清单（按服务名匹配），例如排除 `xxl-job-admin` 这类平台组件 | 参考工程全部进入（`log.py:54-57`）。逐个勾选在服务多时维护成本高，排除是少数情况 |
| L4 | 数据集的 `fields` 写多少 | 整份字段能力表写入模型声明的 json_object 字段，保留 `max_fields` 上限保护 | `fields` 在 `aiops.dataset` 里声明为 json_object（[UModel 模型设计](umodel-model.md) 2.5），属性名是模型声明的，符合"只写模型声明的字段"；"值为文本"只对 string 字段生效。当前 32 项约 3 KB，量不大 |
| L5 | 窗口内 0 个服务算不算采集成功 | 算成功：字段能力表照常入库，记一条提示 | 参考工程同样处理（`log.py:58-61`）。字段能力表仍然有效，服务为空可能是窗口内确实没有匹配的日志 |
| L6 | `xxl-job-admin` 与名单里 `yshop-xxljob` 的关系 | 确认是同一服务后在全局 `aliases` 里加映射（`xxl-job-admin → yshop-xxljob`），或把 `xxl-job-admin` 直接加进名单；确认前保持 `discovered` | 名单 11 项里是 `yshop-xxljob`（`config.toml:20`），12-28 日志里的服务名是 `xxl-job-admin`。指标和 Trace 里这个名字都是 `yshop-xxljob`，是名单内服务（实测 12-28，见 [指标业务处理逻辑](metric-logic.md)、[Trace 业务处理逻辑](trace-logic.md) 第 9 节）。Trace 里还有一条旁证：`yshop-monitor` 调用 `yshop-xxljob` 的路由是 `/xxl-job-admin/actuator/health`，与日志里的服务名对得上。这些只是旁证，是不是同一服务要你确认。它现在没有 contains 关系、`identity_status` 是 `discovered` |

