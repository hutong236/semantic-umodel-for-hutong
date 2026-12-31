# Trace 子系统（Jaeger）业务处理逻辑

> 前文的参考工程与线上样本保留原始口径。末节方案按[V1 决策表](product-decisions.md)执行。固定快照和补充夹具的期望值见[验收场景](acceptance-scenarios.md)。

> 以下实测与 Python 文件行号保留作历史对照。V1 使用 Go 实现，采集协议可对照 `semantic-umodel-main/go/internal/adapters/trace.go`，正式转换与合成遵循[模型适配](model-adaptation.md)和[同步引擎](sync-engine.md)。具体参数见[工程化设计](trace-engineering.md)。

本文整理 Trace 子系统的业务处理逻辑：Jaeger 上有哪些数据和字段、参考工程读取哪些接口、服务的身份怎么定、`calls` 关系怎么推导、数据怎么写入 uModel。模型定义见 [UModel 模型设计](umodel-model.md)，全部字段的取值路径见 [子系统字段表](subsystem-fields.md)。

**依据**　正文对每项内容注明来源：

| 来源 | 说明 |
|---|---|
| 代码 | 参考工程当前的处理逻辑，文件在 `ymall_aiops/` 下，以 `adapters/trace.py` 为主 |
| 实测 12-23 | 参考工程对 observe.io 的 Jaeger 做的一次只读同步快照，保存在 `data/doctor/trace.json`，采集时刻是 2026-12-23 15:44:20（北京时间，时间戳 1798011860） |
| 实测 12-25 | 《UModel实体字段来源与实测值.xlsx》记录的 observe.io 实测值，见 [子系统字段表](subsystem-fields.md) |
| 实测 12-28 | 2026-12-28 对 observe.io 的 Jaeger 做的只读采集（服务清单、依赖聚合、9 次采样共 876 条 trace），并用参考工程 Pipeline 做了一次 dry-run 试算（11 个实体、24 条关系、10 条提示） |

observe.io 上的 Trace 源是一个 Jaeger 查询服务，带 Web UI：访问根路径返回 HTML 页面（实测 12-28）。`/api/version` 和 `/api/health` 返回 404，软件版本号没有查到。它的依赖聚合数据在 24 小时、7 天、30 天三个回看窗口里都是空的，说明这个部署的依赖聚合没有产出。Jaeger 的依赖聚合通常由独立的 Spark 作业离线计算，推测该作业没有运行；这是推测，没有验证。

**与新产品的关系**　第 2 到 9 节描述参考工程现在的做法，每项注明来源。新产品的处理流程和变量见 [Trace 工程化](trace-engineering.md)。2026-12-28 起同步的整体结构改为"各子系统把原始数据存入本地库，全部按实体合成后一次写入"，见 [同步引擎](sync-engine.md)。受影响的是：7.1 的合并与写入步骤（改为存原始层后统一合成）、第 6 节的保护规则（不再需要）、排除清单在采集时生效的做法（改为转换时生效，见第 10 节 T2）、`trace.py:91` 改写关系最近观测时间的做法（与新产品规则不一致，见 4.4 第 2 点和第 10 节 T5）。服务身份、字段来源和关系推导规则本身不变。 2026-12-31 起产品是模型驱动的：这里的对应关系配置在默认映射里（[模型适配](model-adaptation.md) 第 3、5 节），换一套模型时按新模型重新配，机制见该文。

## 1. 结论

Trace 同步做四件事：读服务名清单，读依赖聚合，依赖为空时回退采样 trace 推导调用关系，把服务、数据集和调用关系写入 uModel。

当前在 observe.io 上的实际结果（实测 12-23、12-28）：`/api/services` 返回 10 个服务名，排除 `jaeger` 后 9 个；`/api/dependencies` 在三个回看窗口里都是 0 条，每次都走回退路径；按每个服务 100 条采样，8 个服务的采样达到上限；2622 个 span 里 server 和 consumer 类有 684 个，从它们推导出 7 条 `calls` 关系，起点全部是 `yshop-monitor`，全部命中健康检查路由。一次采集产生 11 个实体（服务 9、应用 1、数据集 1）、24 条关系（contains 8、has_dataset 9、calls 7）、10 条提示。

## 2. 连接方式与当前用到的配置

### 2.1 连接方式

| 项 | 值 | 依据 |
|---|---|---|
| 地址 | `http://jaeger.observe.io` | `config.toml:116` |
| 认证 | `none`，请求不带认证信息 | `config.toml:117`、`http.py:66-74` |
| 凭据 | 不需要。HTTPClient 仍会按 `*_env` 读环境变量，trace 段没有配置，读到空值 | `http.py:34`、`config.py:49-50` |
| 超时与重试 | 超时 20 秒；连接错误或 429、5xx 最多重试 3 次 | `http.py:32-33`、`http.py:100-109` |
| 响应大小上限 | 32 MB，超过报错 | `http.py:78-80` |

### 2.2 当前配置项

`config.toml` 的 `[sources.trace]` 共 10 项（`config.toml:115-125`）：

| 配置项 | 当前值 | 作用 | 依据 |
|---|---|---|---|
| `url` | `http://jaeger.observe.io` | 采集地址，也写进数据集实体的 `endpoint` | `config.toml:116`、`trace.py:23` |
| `auth` | `none` | 不认证 | `config.toml:117` |
| `enabled` | `true` | 启用开关 | `config.toml:118` |
| `interval_seconds` | `300` | 守护进程的采集间隔 | `config.toml:119` |
| `keep_alive_seconds` | `90000` | 写入记录的保活时间，五个源里只有 Trace 是 90000，其余是 86400 | `config.toml:120`、`semantics.py:78` |
| `lookback_seconds` | `86400` | 观测窗口。代码默认 3600，配置扩到 24 小时；换算成毫秒传给依赖接口，换算成微秒传给 trace 接口 | `config.toml:121`、`trace.py:14` |
| `max_services` | `200` | 服务数上限，超过报错终止 | `config.toml:122`、`trace.py:19-20` |
| `exclude_services` | `["jaeger"]` | 排除的服务名，不建实体也不参与关系 | `config.toml:123`、`trace.py:21-22` |
| `fallback_to_spans` | `true` | 依赖聚合为空时是否回退采样 trace | `config.toml:124`、`trace.py:39` |
| `trace_limit_per_service` | `100` | 回退时每个服务采样的 trace 条数 | `config.toml:125`、`trace.py:45` |

### 2.3 这些配置对应的数据

- `lookback_seconds` 是接口查询参数：依赖接口的 `lookback`（毫秒）和 trace 接口的 `start`（微秒）。窗口是"采集时刻往前 24 小时"，12-23 快照的窗口是 12-22 15:44:20 到 12-23 15:44:20。
- `trace_limit_per_service` 是 trace 接口的 `limit` 参数。
- `max_services` 和 `exclude_services` 作用于服务清单的结果：前者是数量保护，后者是内容过滤。
- `keep_alive_seconds` 写进本次产生的全部实体和关系的 `__keep_alive_seconds__`，12-23 快照里 11 个实体、24 条关系都是 90000。

## 3. Jaeger 有哪些数据和字段

### 3.1 读取数据的接口

三个读接口，响应都是同一个信封：顶层键 `data`、`errors`、`limit`、`offset`、`total`（实测 12-28）。

| 接口 | 参考工程传的参数 | `data` 的内容 | 依据 |
|---|---|---|---|
| `GET /api/services` | 无 | 字符串数组，每项一个服务名 | `trace.py:15` |
| `GET /api/dependencies` | `endTs`（毫秒，采集时刻）、`lookback`（毫秒，窗口） | 对象数组，每条一条依赖边 | `trace.py:26` |
| `GET /api/traces` | `service`、`start`（微秒）、`end`（微秒）、`limit` | 数组，每项一条 trace | `trace.py:47` |

四点说明：

- 响应校验：服务清单的 `data` 不是数组时报错（`trace.py:17-18`）；依赖和 trace 的 `data` 不是数组、或 `errors` 非空时报错（`trace.py:27-29`、`trace.py:49-50`）。
- 依赖接口在当前部署没有数据：24 小时、7 天、30 天窗口都是 0 条，空响应 65 字节（实测 12-28）。依赖记录的字段无法实测，代码读取的是 `parent`、`child`、`callCount` 三个键（`trace.py:32`、`trace.py:36`）。
- Jaeger 查询 API 还有单条 trace、按标签和操作名过滤等读接口，参考工程没有使用，本文没有逐一查证。
- 三个接口都没有分页。trace 接口用 `limit` 限制条数，超出部分不返回。

### 3.2 响应记录的字段

一条 trace 有 4 个键（实测 12-28）：

| 字段 | 类型 | 内容 | 推导时怎么用 |
|---|---|---|---|
| `traceID` | string | trace 的 id | 跨服务去重（`trace.py:54-57`）、写进证据（`trace.py:84-85`） |
| `spans` | array | span 数组 | 推导调用边 |
| `processes` | object | `processID` 到进程信息的映射，含 `serviceName` 和 `tags` | 服务名归属（`trace.py:59`、`trace.py:61`、`trace.py:66`） |
| `warnings` | array | Jaeger 自己的提示，例如时钟偏移 | 不使用 |

一个 span 有 10 个键（实测 12-28）：

| 字段 | 类型 | 内容 | 推导时怎么用 |
|---|---|---|---|
| `spanID` | string | span 的 id | 按引用查父 span（`trace.py:65`） |
| `traceID` | string | 所属 trace | 不使用 |
| `processID` | string | 归属的进程 | 取服务名（`trace.py:61`、`trace.py:66`） |
| `operationName` | string | 操作名 | 健康检查判定的候选文本（`trace.py:77-78`） |
| `startTime` | integer | 开始时间，微秒 | 边的最后交互时间（`trace.py:83`） |
| `duration` | integer | 耗时，微秒 | 不使用 |
| `references` | array | 每项含 `refType`、`spanID`、`traceID` | `CHILD_OF` 引用推导边（`trace.py:62-64`） |
| `tags` | array | 每项含 `key`、`value`、`type` | 取 `span.kind`、`http.route` 等（`trace.py:69-76`） |
| `logs` | array | 事件日志 | 不使用 |
| `warnings` | array | Jaeger 对这个 span 的提示 | 不使用 |

tags 的分布（实测 12-28，2622 个 span）：字节最多的键是 `db.statement`（SQL 文本）、`otel.scope.name`、`thread.name`、`otel.scope.version`、`server.address`、`span.kind`。`span.kind` 的分布：client 1761、server 396、internal 177、consumer 288。396 个 server span 全部带 http 路由类标签（`http.route`、`http.target` 或 `http.url`）。server 和 consumer 类合计 684 个，只有它们参与边的推导。

### 3.3 数据集

Trace 产生一个固定的数据集：`display_name` 是 `service-traces`，`dataset_kind` 是 `trace`，`model_name` 是 `aiops.trace.service`，`endpoint` 是采集地址（`trace.py:23`、`semantics.py:124-126`）。它不写 `fields` 和 `metric_names`，这两个字段只有日志和指标的数据集才写（实测 12-23，[子系统字段表](subsystem-fields.md) 3.4）。

### 3.4 24 小时窗口内的数据量

实测 12-28，窗口同参考工程配置（86400 秒，每服务上限 100 条）：

| 项 | 结果 |
|---|---|
| `/api/services` | 10 个服务名，215 字节 |
| `/api/dependencies` | 0 条，65 字节 |
| `/api/traces` 采样 | 9 次请求，返回 876 条，按 traceID 去重后 799 条，共 2622 个 span |
| trace 全量字节 | 5749845 字节（约 5.6 MB） |
| 只留推导所需字节的投影 | 802549 字节（约 0.76 MB），是全量的 1/7.2 |
| 单服务最大 | `yshop-mall`，100 条 trace、1155 个 span、3728939 字节，占全量的 64% |
| span 平均字节 | 2193 字节 |
| 字节构成 | 按 trace 全量字节算，`tags` 占 43%、`logs` 占 38%，两者合计约 81% |

## 4. 字段对应关系：Jaeger 到 UModel

### 4.1 记录字段到实体字段

Trace 产生的字段不来自用户配置的映射表，全部是程序规则（`trace.py:22`、`semantics.py:89-99`）：

| UModel 字段 | 写入哪些实体 | Jaeger 取值 | 转换与缺省规则 | 依据 |
|---|---|---|---|---|
| `service_key` | 服务 | 服务名（服务清单或 `processes[].serviceName`） | 去首尾空格，经 `identity.aliases` 归一（当前配置为空，归一就是原名） | `semantics.py:90-93` |
| `display_name` | 服务 | 同 `service_key` | 用归一后的名字 | `semantics.py:97` |
| `identity_status` | 服务 | 程序生成 | 业务键在 11 个服务名单里是 `mapped`，否则 `discovered` | `semantics.py:98`、`config.toml:20` |
| `service_name_trace` | 服务 | 原始服务名 | 归一前、去空格后的名字，固定写入 | `semantics.py:96` |
| `display_name` | 数据集 | 固定 `service-traces` | | `trace.py:23`、`semantics.py:125` |
| `dataset_kind` | 数据集 | 固定 `trace` | | `semantics.py:125` |
| `model_name` | 数据集 | 固定 `aiops.trace.service` | | `semantics.py:125` |
| `endpoint` | 数据集 | 采集地址 | `sources.trace.url` | `trace.py:23` |

服务实体的其余字段（`cmdb_id`、`owner`、`status`、`department`、`version`、`service_name_log` 等）Trace 不写，见第 6 节。

### 4.2 程序生成的字段

| 字段 | 取值 | 规则 |
|---|---|---|
| `id`、`__entity_id__` | 32 位小写十六进制 | UUIDv5（工作空间、环境、实体类型、业务键），`semantics.py:72` |
| `environment` | `prod` | `platform.environment`（`config.toml:4`） |
| `source` | `trace` | 写入方的源名称，`semantics.py:79` |
| `observed_sources` | `["trace"]` | 合并时取并集，`semantics.py:80` |
| `__domain__`、`__entity_type__`、`__category__`、`__method__` | 见 [UModel 模型设计](umodel-model.md) 8.2 | uModel 的协议字段 |
| `__first_observed_time__`、`__last_observed_time__` | 采集时刻 | `semantics.py:76-77`；`calls` 关系的最近观测时间有例外，见 4.4 第 2 点 |
| `__keep_alive_seconds__` | `90000` | `config.toml:120`、`semantics.py:78` |

### 4.3 关系

Trace 产生三类关系。`contains` 和 `has_dataset` 与其他源共用规则，`calls` 是 Trace 独有的关系类型。

| 关系 | 起点到终点 | 怎么产生 | 属性 |
|---|---|---|---|
| contains | 应用 → 服务 | 服务归一后在名单里，且配置了 `application_cmdb_id`（`semantics.py:100-104`） | `evidence_kind = configured_application_membership` |
| has_dataset | 服务 → 数据集 | 每个保留的服务一条（`trace.py:24-25`） | 无业务属性 |
| calls | 服务 → 服务 | 依赖聚合或 span 推导，见下 | 见下表 |

`calls` 关系的属性（`trace.py:36-37` 是依赖路径，`trace.py:87-90` 是 span 推导路径）：

| 属性 | 依赖聚合时 | span 推导时 | 依据 |
|---|---|---|---|
| `call_count` | Jaeger 的 `callCount`，缺失按 0 | 命中的 `CHILD_OF` 引用次数 | `trace.py:36`、`trace.py:74` |
| `evidence_kind` | `jaeger_dependencies` | `span_parent_child` | `trace.py:36`、`trace.py:87` |
| `window_start`、`window_end` | 采集时刻减窗口、采集时刻 | 相同 | `trace.py:36-37`、`trace.py:88` |
| `sampled` | `true` | `true` | `trace.py:37`、`trace.py:88` |
| `interaction_kind` | 固定 `unclassified` | `health_check`、`mixed`、`unclassified` 三档 | `trace.py:37`、`trace.py:89` |
| `health_check_count` | 不写 | 全部健康检查的调用次数 | `trace.py:90` |
| `evidence_trace_ids` | 不写 | 最多 5 个 trace id | `trace.py:84-85`、`trace.py:90` |
| `evidence_routes` | 不写 | 最多 5 个路由，每个截 200 字符 | `trace.py:81-82`、`trace.py:90` |

span 推导的规则（`trace.py:60-85`）：

1. 目的 span 的服务名取它所属进程的 `serviceName`；沿 `CHILD_OF` 引用找同 trace 内的父 span，起点的服务名取父 span 进程的 `serviceName`。
2. 引用的 `traceID` 与当前 trace 不同时不算（跨 trace 的引用不产生边）；`follows_from` 引用不算（`trace.py:62-64`）。
3. 目的 span 的 `span.kind` 只认 `server` 和 `consumer`，没有这个标签时按 `server` 处理（`trace.py:70-72`）。
4. 健康检查判定：路由（`http.route`、`http.target` 或 `http.url` 的路径部分，去掉问号和井号后的内容）为空时用操作名，转小写后包含 `/actuator`、`/health`、`/readyz`、`/livez`、`/metrics` 之一即记一次健康检查（`trace.py:75-80`）。
5. `interaction_kind` 的三档：全部调用都是健康检查是 `health_check`；有一部分是 `mixed`；没有是 `unclassified`（`trace.py:89`）。
6. 关系的 `__last_observed_time__` 被改写为 `min(采集时刻, 这条边最后一个 span 的开始时间)`（`trace.py:83`、`trace.py:91`），见 4.4 第 2 点。

### 4.4 当前对应关系里要知道的五点

1. **依赖聚合在当前部署不可用，`calls` 全部来自 span 推导。** 三个回看窗口都是 0 条（实测 12-28）。两条路径的 `call_count` 含义不同：依赖路径是 Jaeger 聚合的调用次数，span 路径是采样命中的引用次数，受采样上限约束，不是全量计数。当前数据里只有后者。
2. **`calls` 关系的 `__last_observed_time__` 被改写为最后一个 span 的时间，与新产品规则不一致。** 其余实体和关系都写采集时刻。实测 12-23：7 条 `calls` 的最近观测时间是 15:44:04，其余记录是 15:44:20，差 16 秒；如果调用早已停止，这个值会早到接近整个窗口。新产品已定"最近观测时间取各提供方观测时间的最大值"，观测时间是采集成功时间，见 [同步引擎](sync-engine.md) 4.4。见第 10 节 T5。
3. **`span.kind` 缺省按 `server` 处理。** 没有这个标签的 span 参与推导（`trace.py:70`）。实测 2622 个 span 都带这个标签，缺省分支没有被真实数据走过。
4. **服务清单在两次采集之间会变。** 12-23 的清单里有 `shop-h5`，12-28 里它消失，出现了 `spring-petclinic`（实测 12-23、12-28）。线上 uModel 里两个名字都还在：`shop-h5` 带 `service_name_trace`，`yshop-h5` 是日志或指标源的记录（实测 12-28 查询）。参考工程对消失的服务不做处理。
5. **`yshop-h5` 和 `shop-h5` 是两个实体。** 服务名不做模糊匹配，只经 `aliases` 归一（当前为空），名字差一个前缀就算两个服务、两个实体 ID。线上 13 个服务里两个同时存在（实测 12-28 查询）。

## 5. Jaeger 数据怎么对应到 UModel 模型

### 5.1 产生哪些实体

| 实体 | 一轮的数量（12-28 dry-run） | 业务键 | 依据 |
|---|---|---|---|
| 服务 `aiops.service` | 9 | 归一后的服务名 | `trace.py:22`、`semantics.py:93`、[UModel 模型设计](umodel-model.md) 第 7 节 |
| 数据集 `aiops.dataset` | 1 | `trace:service-traces` | `trace.py:23`、`semantics.py:125` |
| 应用 `aiops.application` | 1 | `cmdb:54` | `semantics.py:100-104`、`config.toml:18` |

应用候选是服务名单推导的副产品，只带 `cmdb_id` 和 `display_name`（取 `identity.application_name`，当前值"电子商城"，`config.toml:19`、`semantics.py:102-103`）。

### 5.2 服务的身份

服务名去空格后经 `aliases` 归一，归一后的名字决定实体 ID。身份状态三档里 Trace 只会产生 `mapped` 和 `discovered`：12-28 的 9 个服务里 8 个 `yshop-*` 在名单里是 `mapped`，`spring-petclinic` 不在是 `discovered`（实测 12-28 dry-run）；12-23 快照里 `discovered` 的是 `shop-h5`。`verified` 只有 CMDB 能给，见 [同步引擎](sync-engine.md) 4.3。

### 5.3 关系的映射和合法组合

Trace 产生的三种关系，端点组合都在模型声明里（[UModel 模型设计](umodel-model.md) 第 3 节）：

| 关系类型 | 起点 → 终点 | 模型元素 |
|---|---|---|
| contains | 应用 → 服务 | `aiops.application_contains_service` |
| calls | 服务 → 服务 | `aiops.service_calls_service` |
| has_dataset | 服务 → 数据集 | `aiops.service_has_dataset_dataset` |

关系端点必须都在本轮实体候选里，校验在 `semantics.py:128-133`。Trace 的关系端点都来自服务清单和推导出的服务名，端点悬空只可能是程序缺陷，当前数据没有出现过。

### 5.4 被跳过的情况

| 情况 | 处理 | 是否记提示 | 依据 |
|---|---|---|---|
| 服务名在 `exclude_services` 里 | 不建实体，不参与任何边 | 否 | `trace.py:22`、`trace.py:33`、`trace.py:67` |
| 自调用（父子是同一个服务） | 跳过这条边 | 否 | `trace.py:33`、`trace.py:67` |
| `CHILD_OF` 引用的父 span 不在本 trace 内，或引用类型不是 `CHILD_OF` | 跳过这条引用 | 否 | `trace.py:62-65` |
| 目的 span 的 `span.kind` 不是 `server` 或 `consumer` | 跳过这个 span | 否 | `trace.py:71-72` |
| 起点或终点服务名为空 | 跳过这条边 | 否 | `trace.py:67`；服务名空字符串在建实体时报错，`semantics.py:91-92` |
| trace 没有 `traceID` 或已被其他服务的查询返回过 | 跳过整条 trace | 否 | `trace.py:54-57` |
| 服务数超过 `max_services` | 整次采集报错 | 是（错误，本轮不写入） | `trace.py:19-20` |
| 某服务采样条数达到 `trace_limit_per_service` | 继续处理已采到的 trace | 是，每个到上限的服务一条 | `trace.py:51-52` |

### 5.5 按服务名单推导的关系

8 个 `mapped` 服务产生 8 条 contains 关系（12-28 dry-run），`evidence_kind` 是 `configured_application_membership`。这条规则在 [CMDB 业务处理逻辑](cmdb-logic.md) 5.6 有完整描述，Trace 是触发它的四个子系统之一。参考工程还把应用的 `cmdb_id` 和名称写进应用候选（`semantics.py:102-103`）；新产品里应用实体只带 ID、字段全部取 CMDB，见 [同步引擎](sync-engine.md) 4.1。

## 6. 与 CMDB 共享实体时的字段归属

参考工程的做法简述：Trace 写服务实体的 `service_name_trace`，其余靠本地缓存合并；CMDB 先写入时 8 个保护字段不被后续源覆盖（`state.py:69-71`）；Trace 最后写入时，服务的 `source` 变成 `trace`、保活时间变成 90000（实测 12-25，[子系统字段表](subsystem-fields.md) 3.2）。

新产品的规则见 [同步引擎](sync-engine.md) 4.1、4.2，要点：

- 服务实体 Trace 只提供 `service_name_trace`；`service_key`、`display_name` 用归一后的服务名，各方一致；`cmdb_id`、`owner`、`status`、`department`、`version` 只取 CMDB，没有就写空字符串。
- `identity_status` 按三档顺序定：CMDB 有服务设备是 `verified`，在名单里是 `mapped`，否则 `discovered`。
- `source`：服务被多个子系统观测到时 CMDB 优先，否则按固定顺序取第一个提供方；Trace 单独观测到的服务是 `trace`。数据集各源各建各的，Trace 的数据集是 `trace:service-traces`。
- `__last_observed_time__` 取各提供方观测时间的最大值；Trace 的观测时间是采集成功时间（T5 生效后不再改写 `calls` 的时间）。

## 7. 数据怎么更新到 UModel

本节描述参考工程的做法。新产品改为原始数据入库、全部合成后一次写入，见 [同步引擎](sync-engine.md)；Trace 自己的流程见 [Trace 工程化](trace-engineering.md) 第 4 节。7.2 的接口、请求格式和 Update 写入方式不变。

### 7.1 一次同步的步骤

来源：`pipeline.py:15-35`、`trace.py:12-93`。

| 步骤 | 做什么 | 失败时 |
|---|---|---|
| 1 | （apply 模式）获取状态库文件锁 | 另一个进程持锁，报错退出 |
| 2 | （apply 模式）重放上次没写完的数据 | 写入失败则报错，数据保留 |
| 3 | `GET /api/services`，校验是数组、数量不超上限 | 报错，本轮不产生任何写入 |
| 4 | 排除清单过滤，每个服务建服务实体；建数据集实体；每个服务一条 has_dataset | |
| 5 | `GET /api/dependencies`；有数据时每条边建一条 calls，然后跳过第 6 到 7 步 | `data` 不是数组或带 `errors`，报错 |
| 6 | 依赖为空且 `fallback_to_spans` 打开：逐服务 `GET /api/traces` | 响应无效报错；到上限记提示 |
| 7 | 从 `CHILD_OF` 引用推导 calls 边，组装关系 | |
| 8 | 校验快照：关系端点都在实体里，payload 可序列化 | 端点悬空报错（`semantics.py:128-133`） |
| 9 | （apply 模式）与本地缓存合并、写入 uModel、更新缓存与游标 | 见 7.2 |

dry-run 模式只执行第 3 到 8 步并返回结果，不写状态库、不写 uModel（`pipeline.py:16-17`）。依赖为空且回退关闭时，第 6 到 7 步不执行，记一条提示后结束（`trace.py:39-41`）。

### 7.2 写入 uModel

与 CMDB 相同：先实体后关系，每批 100 条，Update 全量替换，幂等键按批计算，详见 [CMDB 业务处理逻辑](cmdb-logic.md) 7.2 和 [UModel 模型设计](umodel-model.md) 第 8 节。要点有两处与 Trace 相关：

- Trace 的快照不含模型元素（实测 12-23，`data/doctor/trace.json` 的 `elements` 是空数组），同步时不注册模型元素。`aiops.trace.service`、`aiops.storage.trace`、`aiops.trace_stored_in`、`aiops.service_related_to_trace` 四个元素由 `init` 命令统一注册（`cli.py:158-163`、`model.py:45-46`、`model.py:70-71`、`model.py:74`、`model.py:75-76`）。
- 写入的实体和关系带 `__keep_alive_seconds__` 90000（`config.toml:120`），这是"被 Trace 最后写入的记录保活时间是 90000"的原因，新产品改为按实体类型的 86400（[同步引擎](sync-engine.md) 9 S4）。

### 7.3 同步方式和频率

| 项 | 值 | 说明 |
|---|---|---|
| 同步方式 | 全量窗口 | 每次取最近 24 小时的依赖或采样 trace，不按游标增量；游标只记录上次成功时间（`trace.py:13-14`、`base.py:24`） |
| 间隔 | 300 秒 | `config.toml:119`，守护进程模式生效；命令行 `sync` 是单次执行 |
| 保活时间 | 90000 秒 | `config.toml:120` |
| 执行顺序 | 排第四 | 五个子系统按 cmdb、log、metric、trace、alert 的顺序（`adapters/__init__.py:7`） |

## 8. Jaeger 里的变更怎么处理

| Jaeger 里的变更 | 当前行为 | uModel 里的结果 |
|---|---|---|
| 新服务开始上报 trace | 下次同步进服务清单，建实体 | 新建；身份按名单是 `mapped` 或 `discovered` |
| 服务不再上报 | 不再读到，不处理 | 实体和它的关系保留，最近观测时间不再刷新。`shop-h5` 消失后线上仍有该实体（实测 12-28 查询） |
| 服务改名 | 新旧名字算两个实体 | 旧实体保留，新建一个 |
| 配置 `aliases` 把新名字归一到已有服务 | 归一后同一个业务键 | 合并进已有实体 |
| 依赖聚合开始有数据 | 不再采样，`calls` 换成依赖路径 | `calls` 的属性换成 `jaeger_dependencies` 形态，`call_count` 变成聚合次数 |
| 两个服务之间出现新调用 | span 推导产生新边 | 新建 calls 关系 |
| 调用停止出现 | 推导不出这条边 | calls 关系保留 |
| 采样上限内采不到某个服务的大流量 trace | 上限约束拓扑 | 拓扑可能不完整，记提示 |
| Jaeger 升级导致响应结构变化 | 严格校验：`data` 不是数组或 `errors` 非空就报错 | 采集失败，本轮不合成、不写入 |

当前没有任何显式的过期或删除操作。Jaeger 不提供变更历史接口，上面的变更只能靠每轮采集对比发现。

新产品有三处不同：消失的服务和关系在同步结果里报告为消失的记录，不做过期；目的 span 的服务名缺失从静默跳过改为记提示（第 10 节 T6 的配套）；其余行为相同。

## 9. 实测记录

2026-12-28 对 observe.io 的 Jaeger 做了只读采集（只发 GET），另用参考工程 Pipeline 做了一次 dry-run，不写状态库、不写 uModel。

| 项 | 结果 |
|---|---|
| Jaeger 版本 | 没有查到。根路径返回 HTML（UI 存在），`/api/version`、`/api/health` 是 404 |
| `/api/services` | 10 个服务名，215 字节；排除 `jaeger` 后 9 个 |
| 服务清单与 12-23 的差别 | `shop-h5` 消失，出现 `spring-petclinic` |
| `/api/dependencies` | 24 小时、7 天、30 天窗口都是 0 条，空响应 65 字节 |
| `/api/traces` 采样 | 9 次请求返回 876 条，去重后 799 条，2622 个 span |
| 采样字节 | 全量 5749845 字节；只留推导所需字段 802549 字节，7.2 倍 |
| 单服务最大 | `yshop-mall`，100 条 3728939 字节（1155 个 span） |
| `span.kind` 分布 | client 1761、server 396、internal 177、consumer 288 |
| 推导的边 | 7 条，起点全部是 `yshop-monitor`，全部命中健康检查路由；路由出现次数：`/actuator/health` 322、`/actuator/info` 53、`/xxl-job-admin/actuator/health` 17、`/xxl-job-admin/actuator/info` 2 |
| dry-run 结果 | 11 个实体（服务 9、应用 1、数据集 1）、24 条关系（contains 8、has_dataset 9、calls 7）、10 条提示，用时 27 秒 |
| 服务身份 | `mapped` 8、`discovered` 1（`spring-petclinic`） |
| 12-23 快照 | 11 个实体、24 条关系、10 条提示，结构与 12-28 相同 |
| uModel 线上（ymall 工作空间） | 13 个服务，其中 9 个带 `service_name_trace`；数据集 3 个，含 `trace:service-traces`（ID `f5363cda845a5006bba61afeac88dc77`） |

`calls` 关系的 call_count（12-28 23:04 的 dry-run）：`yshop-monitor` 到 auth 64、gateway 21、gen 64、mall 18、umps 64、weixin 64、xxljob 11；`interaction_kind` 全部是 `health_check`。逐边的数值每次采集都会变（健康检查按固定频率发生，窗口滚动），11 分钟后的另一次推导是 mall 20、umps 63、weixin 63、xxljob 12，auth、gateway、gen 不变（实测 12-28，`/tmp/trace-probe/edges-result.json`）。

12-23 快照的 10 条提示及含义：

| 提示 | 含义 | 依据 |
|---|---|---|
| `Jaeger dependencies empty; topology inferred from sampled CHILD_OF span references` | 依赖聚合为空，回退到 span 推导 | `trace.py:42` |
| `Trace sample limit reached for <服务名>; topology can be incomplete`（8 条，服务是 8 个 yshop 服务） | 该服务采样达到 100 条上限，拓扑可能不完整 | `trace.py:51-52` |
| `All sampled call edges are health checks; business dependencies remain unverified` | 推导出的全部边都是健康检查，业务依赖没有被验证 | `trace.py:92-93` |

12-28 的 dry-run 提示与此完全相同（到上限的 8 个服务一致，`spring-petclinic` 76 条未到上限）。另有一种提示只在关闭回退时出现：`Jaeger dependency aggregation is empty; span fallback disabled`（`trace.py:40`），12-23 和 12-28 都没有出现过。

采集脚本放在 `/tmp/trace-probe/`（`probe.py` 是 dry-run，`probe2.py`、`probe3.py` 是原始接口采集），输出经过聚合，不含凭据和 IP。这个目录会被系统清理，需要长期保留时应放进项目。

## 10. 本版默认决定

| 编号 | 事项 | 建议 | 依据 |
|---|---|---|---|
| T1 | 原始层存完整 trace 还是只存推导所需字段 | 服务清单和依赖聚合存完整响应；采样 trace 存投影：`traceID`、span 的 `spanID`/`processID`/`references`/`startTime`/`operationName`、tags 里 `span.kind`/`http.route`/`http.target`/`http.url` 四个键、`processes[].serviceName`。全量 5.6 MB 与投影 0.76 MB 差 7.2 倍，`tags` 与 `logs` 占全量约 81% 且含 SQL 文本等环境数据；推导只用投影里的字段；需要完整数据时重新采集只要 9 个请求、27 秒 | 实测 12-28 |
| T2 | `exclude_services` 在新产品里的位置 | 归采集配置：界面上从服务清单勾选排除项，转换时生效；采集仍读全部服务名 | 它决定哪些服务进入转换，与"采集配置只选对象"一致（[同步引擎](sync-engine.md) 第 3 节）；参考工程在采集时过滤（`trace.py:21-22`） |
| T3 | `calls` 关系的属性哪些可配 | `call_count`、`evidence_kind`、`window_start`/`window_end`、`sampled`、证据上限都是固定规则；健康检查的标记清单（当前写死 5 个）提取为映射配置里的一项，默认 `/actuator`、`/health`、`/readyz`、`/livez`、`/metrics` | 换技术栈后 `/actuator` 不适用，标记属于用户环境的语义（`trace.py:79`） |
| T4 | 依赖为空时回退采样是否保留 | 保留，仍是采集阶段的决策：先读依赖聚合，为空且开关打开才采样 trace。本部署依赖聚合三个窗口都是空，回退是唯一产生 `calls` 的路径 | 实测 12-28、`trace.py:39-42` |
| T5 | `calls` 关系的最近观测时间被改写 | 新产品取消 `trace.py:91` 的改写，观测时间统一用采集成功时间；最后一个 span 的时间改记为关系上的普通属性（例如 `last_interaction_time`），不占用协议字段 | [同步引擎](sync-engine.md) 4.4 已定观测时间取各提供方采集时间的最大值，两条规则并存会冲突；实测 12-23 两条时间差 16 秒 |
| T6 | 字段取值警告在 Trace 里对应什么判定 | 映射配置声明的取值路径在本条记录的结构里不存在时警告（例如 Jaeger 升级后 `serviceName` 键没有了）；路径存在但值为空不算警告，该 span 跳过并记提示 | 对应 [CMDB 界面](cmdb-ui.md) 9 U7 的判定思路：结构级缺失是映射与源不匹配，值缺失只是数据没填 |
| T7 | 每服务采样上限与拓扑完整性 | 上限保留为采集参数，默认 100；试算和采集记录里明示哪些服务到了上限、拓扑可能不完整 | 12-23 和 12-28 都是 8/9 个服务到上限（`trace.py:51-52`）；调大上限会增加完整度也增加字节，`yshop-mall` 100 条已 3.7 MB |
