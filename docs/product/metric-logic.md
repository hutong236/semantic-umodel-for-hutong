# 指标子系统（VictoriaMetrics）业务处理逻辑

> 前文的参考工程与线上样本保留原始口径。末节方案按[V1 决策表](product-decisions.md)执行。固定快照和补充夹具的期望值见[验收场景](acceptance-scenarios.md)。

> 以下实测与 Python 文件行号保留作历史对照。V1 使用 Go 实现，采集协议可对照 `semantic-umodel-main/go/internal/adapters/metric.go`，正式转换与合成遵循[模型适配](model-adaptation.md)和[同步引擎](sync-engine.md)。具体参数见[工程化设计](metric-engineering.md)。

本文整理指标子系统的业务处理逻辑： VictoriaMetrics 里读什么数据、这些数据有哪些字段、字段怎么对应到 UModel 模型、动态生成的模型元素怎么处理、数据怎么写入 uModel。模型定义见 [UModel 模型设计](umodel-model.md)，全部字段的取值路径见 [子系统字段表](subsystem-fields.md)。

**依据**　正文对每项内容注明来源：

| 来源 | 说明 |
|---|---|
| 代码 | 参考工程当前的处理逻辑，文件在 `ymall_aiops/` 下，以 `adapters/metric.py` 为主 |
| 实测 12-23 | 参考工程对 observe.io 做的一次只读同步快照，保存在 `data/doctor/metric.json`，观测时间 2026-12-23 15:44:19 |
| 实测 12-25 | 《子系统字段表》记录的 observe.io 实测值 |
| 实测 12-28 | 2026-12-28 23:03 对 observe.io 的 VictoriaMetrics 做的只读采集：series 63 行、11052 字节、7 个指标名、6 个标签、9 个服务；`/api/v1/metadata` 与 `/api/v1/status/buildinfo` 返回 HTTP 400；另用查询接口读取了线上 `ymall` 工作空间的 30 个模型元素 |

observe.io 上的指标入口是 vmauth 鉴权网关，参考工程以 Basic 认证访问它（`config.toml:93-96`）。VictoriaMetrics 提供 Prometheus 兼容的查询接口，参考工程只用 `/api/v1/series` 和可选的 `/api/v1/metadata` 两个接口，其余接口没有使用。这个部署的 vmauth 账号（tenant-b）只开放了部分路由：`/api/v1/metadata` 和 `/api/v1/status/buildinfo` 都返回 400，响应是 `user tenant-b missing route for ...`（实测 12-28）。VictoriaMetrics 的软件版本没有查到，账号开放的路由清单也没有清点。uModel 侧对应的存储元素 kind 是 `victoriametrics`，`family` 为 `label-timeseries`（`model.py:67`，线上模型实测 12-28）。

**与新产品的关系**　第 2 到 9 节描述参考工程现在的做法，每项注明来源。新产品的处理流程和变量见 [指标工程化](metric-engineering.md)。2026-12-28 起同步的整体结构改为“各子系统把原始数据存入本地库，全部按实体合成后一次写入”，见 [同步引擎](sync-engine.md)。受影响的是本文 4.2 的公共字段取值、7.1 的第 4 和 5 步（本地缓存合并、按子系统各自写入）和 7.3，这些做法不再采用；字段、归属和关系的对应关系不变。指标子系统还有一处特殊：它每轮重新生成并提交模型元素 `aiops.metric.service`，这是“模型只读”的唯一例外，见 5.6 和 [同步引擎](sync-engine.md) 第 5 节。 2026-12-31 起产品是模型驱动的：这里的对应关系配置在默认映射里（[模型适配](model-adaptation.md) 第 3、5 节），换一套模型时按新模型重新配，机制见该文。

## 1. 结论

指标同步做三件事：按选择器读取一个时间窗口内的标签组合（series 行），把行里 `service_name` 标签的值归一成服务实体并连到数据集实体，然后按发现的指标名重新生成 `metric_set` 模型元素。它不读指标样本值，只读“有哪些指标、哪些标签、哪些服务”这层元数据。

当前在 observe.io 上的实际结果（实测 12-28）：窗口 1 小时内命中 63 行、7 个指标名、6 个标签、9 个服务，产生 11 个实体（服务 9、数据集 1、应用候选 1）、18 条关系（contains 9、has_dataset 9）、1 个模型元素（7 条指标，全部 gauge）、1 条提示（类型元数据关闭）。与 12-23 快照的计数完全相同，指标名和服务清单也相同。指标子系统不提供应用的字段，应用候选只带 ID；指标类型当前全部按 gauge 处理，因为该部署的 vmauth 没有开放 `/api/v1/metadata` 路由。

## 2. 连接方式与当前用到的配置

### 2.1 连接方式

| 项 | 值 | 依据 |
|---|---|---|
| 地址 | `http://vmauth.observe.io` | `config.toml:93` |
| 认证 | Basic。每个请求在 `Authorization` 头里带 `Basic base64(用户名:密码)` | `config.toml:94`、`http.py:66-70` |
| 凭据来源 | 环境变量 `METRIC_USERNAME`、`METRIC_PASSWORD`，参考工程从项目根目录的 `.env` 加载 | `config.toml:95-96`、`config.py:49-50` |
| 超时与重试 | 超时 20 秒；网络错误或 429、5xx 最多重试 3 次，指数退避 | `http.py:32-33`、`http.py:100-109` |
| 响应大小上限 | 32000000 字节（约 32 MB），超过报错 | `http.py:78-80` |
| 分页 | 无。`/api/v1/series` 一次请求返回全部行 | `metric.py:18` |
| 响应校验 | 必须是 JSON；`err`、`status=error`、`success=false`、`code` 不为 0 或 200 都视为应用错误 | `http.py:82-91` |
| 重定向 | 禁止跨源重定向 | `http.py:21-25` |

### 2.2 当前配置项

| 配置项 | 当前值 | 作用 | 依据 |
|---|---|---|---|
| `api_prefix` | `/api/v1` | 接口路径前缀 | `config.toml:100`、`metric.py:15` |
| `selectors` | `{__name__=~"app:.*",app_id="mall",env="prod",namespace="shopping"}` | 作为 `match[]` 参数传给 `/series`，决定哪些标签组合进入结果 | `config.toml:101`、`metric.py:17` |
| `lookback_seconds` | `3600` | 回看窗口。`start = end - 3600`，`end` 是本次同步时间 | `config.toml:103`、`metric.py:16-17` |
| `service_label` | `service_name` | 哪个标签的值当作服务名 | `config.toml:102`、`metric.py:35` |
| `max_series` | `20000` | 行数上限。达到即报错终止 | `config.toml:104`、`metric.py:22-23` |
| `max_metrics` | `2000` | 指标名个数上限。超过即报错终止 | `config.toml:105`、`metric.py:53-54` |
| `read_metadata` | `false` | 采集时是否调用 `/api/v1/metadata` 取指标类型。该部署对它返回 400，而代码只容忍 404 和 405（`metric.py:31-34`），开着会让整轮同步失败，所以配置里关了 | `config.toml:106-108` |
| `query_labels` | `app_id=mall`、`env=prod`、`namespace=shopping` | 生成模型元素时写进每条指标 `generator` 的固定标签条件 | `config.toml:110-113`、`metric.py:59-62` |
| `enabled` | `true` | 是否启用指标采集 | `config.toml:97` |
| `interval_seconds` | `300` | 同步间隔 | `config.toml:98` |
| `keep_alive_seconds` | `86400` | 该源写入记录的保活时间 | `config.toml:99` |

### 2.3 这些配置对应的数据

选择器命中的是**标签组合**：每一行是一组标签键值对加指标名 `__name__`，不含时间点和样本值。当前一行有 7 个键（实测 12-28）：

```
__name__     app:pod_status:ready       （指标名，正则校验后进入指标名集合）
app_id       mall
container    <容器名>
env          prod
namespace    shopping
pod          <Pod 名>
service_name yshop-mall                 （service_label 指定的服务名标签）
```

这份数据的规模（实测 12-28）：63 行、原始响应 11052 字节、平均每行 175.4 字节；63 行全部带 `service_name`，去重后 9 个服务；63 行全部带 `app_id`、`env`、`namespace`，与选择器的固定条件一致。窗口是 `end - 3600` 到 `end`。

## 3. 这个子系统有哪些数据和字段

### 3.1 读取数据的接口

| 接口 | 用途 | 参数 | 参考工程是否使用 |
|---|---|---|---|
| `GET <api_prefix>/series` | 返回匹配选择器的标签组合，窗口内每个标签组合一行 | `match[]`（选择器）、`start`、`end`，秒级时间戳 | 使用，唯一的必需接口 |
| `GET <api_prefix>/metadata` | 每个指标名的类型元数据（counter、gauge 等） | 无 | 配置开着才使用；该部署返回 400，已关闭 |
| `GET /api/v1/status/buildinfo` | VictoriaMetrics 版本信息 | 无 | 未使用；该部署也返回 400（实测 12-28） |

`/series` 的响应是 `{"status": "success", "data": [行, ...]}`（实测 12-28）。`data` 不是列表时报错（`metric.py:19-21`）。VictoriaMetrics 兼容 Prometheus 的其他查询接口（如 `/api/v1/query`），参考工程没有使用，该部署 vmauth 实际开放的路由清单也没有清点。

### 3.2 响应记录的字段

每行是 `__name__` 加一组标签。当前窗口里出现的 6 个标签（实测 12-28）：

| 标签 | 含义 | 63 行中的出现情况 | 参考工程怎么用 |
|---|---|---|---|
| `app_id` | 应用标识，值 mall | 都有 | 不直接取用；经 `query_labels` 写进模型元素的 generator |
| `env` | 环境，值 prod | 都有 | 同上 |
| `namespace` | 命名空间，值 shopping | 都有 | 同上 |
| `pod` | Pod 名 | 都有 | 不使用 |
| `container` | 容器名 | 都有 | 不使用 |
| `service_name` | 服务名 | 都有 | `service_label` 指定的服务名标签，服务的业务键 |

`__name__` 必须匹配 `[a-zA-Z_:][a-zA-Z0-9_:]*`，不匹配的行直接跳过，不记提示（`metric.py:41-42`）。全部标签名进数据集实体的 `fields`，每个标签声明为 `{"type": "string"}`（`metric.py:44`、`metric.py:49`）。

### 3.3 /api/v1/metadata 不可用的后果

`read_metadata` 为 false 时，采集开始就记一条提示：“Metric type metadata is disabled; discovered series use raw gauge rendering without SLO/rate inference”（`metric.py:25-26`），之后所有指标的类型固定按 `gauge` 生成（`metric.py:66-68`）：`/metadata` 返回的类型是 counter 才写 counter，其余一律 gauge。提示在快照里按条数去重后保留 1 条（`base.py:23`）。类型影响消费方是否做 rate 和 SLO 推断，这个事实要在文档和界面上如实呈现，见第 10 节 M3。

## 4. 字段对应关系：指标到 UModel

### 4.1 记录字段到实体字段

来源：`metric.py:35-49` 的取值代码和 `semantics.py:89-105` 的服务构造。“字段来自哪里”一列是实测 12-28 的结果。

| UModel 字段 | 写入哪些实体 | 含义 | 指标子系统取值路径 | 字段来自哪里 | 转换与缺省规则 |
|---|---|---|---|---|---|
| `service_key` | 服务 | 服务名 | 行的 `service_name` 标签值（`service_label` 配置的标签） | series 行标签 | 去首尾空格；空值行不产生服务（`metric.py:45`）；经 `identity.aliases` 归一（`semantics.py:93`） |
| `display_name` | 服务 | 服务名 | 同 `service_key` | 程序生成 | 非 CMDB 源固定写归一后的服务名（`semantics.py:97`） |
| `service_name_metric` | 服务 | 指标子系统观测到的服务名 | 同 `service_key` | 程序生成 | 固定写本源观测值（`semantics.py:96`） |
| `identity_status` | 服务 | 身份状态 | 程序生成 | | 在 `service_keys` 名单里是 `mapped`，否则 `discovered`（`semantics.py:98`） |
| `display_name` | 数据集 | 数据集名称 | 程序固定 `service-metrics` | 程序 | 不随数据变化（`metric.py:36`） |
| `dataset_kind` | 数据集 | 数据集种类 | 固定 `metric` | 程序 | `semantics.py:124-126` |
| `model_name` | 数据集 | 对应的模型元素名 | 固定 `aiops.metric.service` | 程序 | `semantics.py:126` |
| `endpoint` | 数据集 | 采集地址 | `sources.metric.url` | 配置 | `metric.py:36` |
| `fields` | 数据集 | 标签类型表 | 全部发现的标签名（不含 `__name__`） | series 行标签 | 每个标签写 `{"type": "string"}`（`metric.py:44`、`metric.py:49`） |
| `metric_names` | 数据集 | 指标名清单 | 全部合规的 `__name__` | series 行 | 排序去重（`metric.py:43`、`metric.py:48`） |
| `cmdb_id`、`display_name` | 应用（候选） | 应用 id 与名称 | `identity.application_cmdb_id`、`identity.application_name` | 全局配置 | 只在发现名单内服务时生成候选（`semantics.py:100-104`、`config.toml:18-19`） |

### 4.2 程序生成的字段

| 字段 | 取值 | 规则 |
|---|---|---|
| `id`、`__entity_id__` | 32 位小写十六进制 | UUIDv5，见 5.2 |
| `environment` | `prod` | `platform.environment`（`config.toml:4`） |
| `source` | `metric` | 写入方的源名称 |
| `observed_sources` | `["metric"]` | 单源时只有本源；合成时取并集 |
| `__domain__`、`__entity_type__`、`__category__`、`__method__` | 见模型设计文档 8.2 | uModel 的协议字段 |
| `__first_observed_time__`、`__last_observed_time__` | 本次同步时间 | 合并时分别取最早和最晚 |
| `__keep_alive_seconds__` | `86400` | `sources.metric.keep_alive_seconds`（`config.toml:99`） |

上表的 `source`、`observed_sources` 和两个观测时间、保活时间，在参考工程里会被合并步骤改写，见第 6 节。新产品里它们的取值规则见 [同步引擎](sync-engine.md) 4.4。

### 4.3 关系

来源：`metric.py:45-47`、`semantics.py:100-104`、`semantics.py:107-122`。

| UModel 关系 | 起点 → 终点 | 怎么产生 | 依据 |
|---|---|---|---|
| `has_dataset` | 服务 → 数据集 | 每发现一个带 `service_name` 的行，就把这个服务连到 `metric:service-metrics` 数据集；同一对端点去重后一条。当前 9 条 | `metric.py:45-47` |
| `contains` | 应用 → 服务 | 服务名在 `identity.service_keys` 里且配置了 `application_cmdb_id` 时自动建立，`evidence_kind` 为 `configured_application_membership`。当前 9 条 | `semantics.py:100-104` |

关系记录上的公共字段：`source` 为 `metric`，`environment` 为 `prod`，`__category__` 为 `entity_link`，观测时间和保活时间同实体（`semantics.py:109-116`）。has_dataset 关系上没有别的业务属性。

### 4.4 当前对应关系里要知道的六点

1. **指标类型全部按 gauge。** 该部署的 vmauth 没有开放 `/api/v1/metadata`，`read_metadata` 关闭后类型固定为 gauge，见 3.3。生成的模型元素里 7 条指标的 `type` 都是 `gauge`（实测 12-28）。
2. **没有 `service_name` 的行被静默跳过。** `metric.py:45` 只取有值的行，不记提示。新产品把这种情况定为字段取值警告，见 [指标工程化](metric-engineering.md) 第 9 节 M-E6。当前 63 行全部有值，没有触发。另有一个极端情况：标签值只有空格时会进入 `graph.service()` 并因服务名为空报错，整轮同步失败（`semantics.py:90-92`）。
3. **选择器和 `query_labels` 的环境条件写进了模型的 generator。** 每条指标的 generator 是 `<指标名>{service_name="$service_name",app_id="mall",env="prod",namespace="shopping"}`（`metric.py:69`），`app_id`、`env`、`namespace` 来自 `config.toml:110-113`。这些环境信息随模型元素提交到 uModel，见第 10 节 M2。
4. **元素的标签声明写死为 `service_name`。** 元素 `labels.keys` 固定写 `{"name": "service_name"}`（`metric.py:73`），而 generator 用的是 `service_label` 配置的标签名（`metric.py:69`）。当前两者恰好都是 `service_name`，一致；如果 `service_label` 改成别的标签，两者会不一致。见 [指标工程化](metric-engineering.md) 第 9 节 M-E2。
5. **`init` 命令会用本地模型覆盖线上元素。** `models/aiops.json` 里的 `aiops.metric.service` 只有 1 条指标 `app:pod_status:ready`，也没有适配器生成的 `query_mode`、`display_name`、`needs_processing`。参考工程的 `init --apply` 会用本地模型重新注册全部元素，线上这个元素暂时变成 1 条；随后同一轮指标同步成功时，适配器按发现结果再提交一次，恢复为 7 条。只有 `init` 之后指标同步失败时，线上才停留在 1 条。`sync --apply` 不重新注册整个模型，只在指标同步时提交这个元素（`cli.py:158-163`、`umodel.py:41-42`）。Go 版命令行的 `init` 行为相同。见 [UModel 模型设计](umodel-model.md) 第 1、6 节。
6. **应用候选的名称来自全局配置。** `display_name` 取 `identity.application_name`（当前“电子商城”），`cmdb_id` 取 `identity.application_cmdb_id`（54），不是从指标数据里取的（`semantics.py:102-103`、`config.toml:18-19`）。新结构下应用候选只带 ID，字段全部取 CMDB，见 [同步引擎](sync-engine.md) 4.1。

## 5. 数据怎么对应到 UModel 模型

### 5.1 产生哪些实体

series 行本身不成为实体。一行贡献三样东西：指标名进 `metric_names`，标签名进 `fields`，`service_name` 值产生或合并进服务实体。一轮同步产生三类实体：

| 实体类型 | 数量（实测 12-28） | 业务键 | 产生条件 |
|---|---|---|---|
| 服务 `aiops.service` | 9 | 归一后的服务名 | 行带 `service_label` 指定的标签且有值 |
| 数据集 `aiops.dataset` | 1 | `metric:service-metrics` | 无条件，采集成功即建（`metric.py:36`） |
| 应用 `aiops.application`（候选） | 1 | `cmdb:54` | 发现名单内服务时（`semantics.py:100-104`） |

一条原始记录只归一类实体：每行只归属数据集和服务两类产物，不产生资源、告警。窗口内没有匹配行时，记一条提示，服务和应用都不产生，数据集实体仍然产生，模型元素不提交（`metric.py:50-52`，数据集在 `metric.py:36` 已建）。

### 5.2 实体 ID

按 [UModel 模型设计](umodel-model.md) 第 7 节的 UUIDv5 规则生成。数据集的业务键是 `metric:service-metrics`，ID 为 `90d9640ed4615dd58cfb06f9a6bd789a`（12-23 快照与 12-25 字段表一致）。服务和应用的业务键见 7 节的测试向量。

### 5.3 服务的身份

服务名取行的 `service_name` 标签值，去首尾空格后经 `identity.aliases` 归一（当前别名为空，`config.toml:22-24`）。当前观测到的 9 个服务全部在 `identity.service_keys` 的 11 个名单里（名单见 [全局设置与配置参数汇总](global-settings.md) 3.4），`identity_status` 为 `mapped`（实测 12-28，12-25 字段表一致）。名单外的服务会是 `discovered`，不产生 contains 关系。新产品的身份状态规则见 [同步引擎](sync-engine.md) 4.3。

### 5.4 关系的映射和合法组合

指标子系统产生模型的 9 种关系里的 2 种：`has_dataset`（服务 → 数据集，模型元素 `aiops.service_has_dataset_dataset`）和 `contains`（应用 → 服务，模型元素 `aiops.application_contains_service`）。合法端点组合从模型推导，见 [CMDB 工程化](cmdb-engineering.md) 第 7 节和 [同步引擎](sync-engine.md) 第 3 节。`calls`、`runs_on`、`depends_on`、`belongs_to`、`affects` 不是指标子系统的产物。

### 5.5 被跳过的情况

| 情况 | 处理 | 是否记提示 | 依据 |
|---|---|---|---|
| 行没有 `service_name` 标签或值为空 | 该行不产生服务实体和两条关系；指标名和标签仍计入数据集 | 否（新产品改为记警告，M-E6） | `metric.py:44-47` |
| `__name__` 不匹配指标名正则 | 该行整体跳过 | 否 | `metric.py:41-42` |
| 行数达到 `max_series`（20000） | 报错终止，本轮失败 | 是，随失败原因 | `metric.py:22-23` |
| 指标名超过 `max_metrics`（2000） | 报错终止，本轮失败 | 是，随失败原因 | `metric.py:53-54` |
| 响应的 `data` 不是列表 | 报错终止，本轮失败 | 是，随失败原因 | `metric.py:19-21` |
| 窗口内没有匹配行 | 提示"No metric series matched configured selectors in the polling window"；不提交模型元素 | 是 | `metric.py:50-52` |
| 标签值只有空格 | 服务名为空，报错终止，本轮失败 | 是，随失败原因 | `semantics.py:90-92`、`metric.py:45` |

### 5.6 动态模型元素 aiops.metric.service

这是指标子系统独有的产物。每轮同步按发现的指标名重新生成这个 `metric_set` 元素并放进快照，写入时排在最前提交（`metric.py:72-75`、`umodel.py:42`）。元素内容：

- `labels`：`keys` 为 `service_name`（string），`dynamic: true`（`metric.py:73`）。
- `metrics`：每个指标名一条，按名称排序，含 `name`、`display_name`（中英文都是指标名）、`type`（当前全 gauge）、`query_mode: range`、`golden_metric: false`，generator 见 4.4 第 3 点（`metric.py:63-71`）。
- `query_type: prom`、`needs_processing: false`（`metric.py:74`）。

**线上 7 条指标与 12-23 快照 elements 的对应**　快照 `data/doctor/metric.json` 里 `elements[0]` 就是这个元素，`spec.metrics` 按名称排序共 7 条，与线上 `ymall` 工作空间当前元素的 7 条逐一相同（实测 12-23、12-28）：

| 指标名 | 类型 | query_mode | golden_metric | generator（`$service_name` 为占位符） |
|---|---|---|---|---|
| `app:container_cpu_limit:cores` | gauge | range | false | `app:container_cpu_limit:cores{service_name="$service_name",app_id="mall",env="prod",namespace="shopping"}` |
| `app:container_cpu_usage:cores` | gauge | range | false | 同构，指标名替换 |
| `app:container_memory_limit:bytes` | gauge | range | false | 同构 |
| `app:container_memory_working_set:bytes` | gauge | range | false | 同构 |
| `app:container_network_transmit:rate_bytes` | gauge | range | false | 同构 |
| `app:container_restarts:total` | gauge | range | false | 同构 |
| `app:pod_status:ready` | gauge | range | false | 同构 |

这 7 个名字与当前窗口发现的 7 个指标名完全一致，说明线上元素是最近一次成功同步按当时的发现结果写的。uModel 对重新提交的同名元素做原地替换（[UModel 模型设计](umodel-model.md) 8.4），所以指标增减会直接反映到线上模型。

**与“模型只读”的关系**　[全局设置与配置参数汇总](global-settings.md) 3.8 规定模型以线上工作空间为准，产品读模型、跟着模型走，不擅自改模型；这个元素是唯一的例外：它由指标子系统每轮产出并提交，内容随 VictoriaMetrics 的指标变化。已定的处理见 [同步引擎](sync-engine.md) 第 5 节（“指标子系统产出的模型元素排在最前”）和 [UModel 模型设计](umodel-model.md) 第 6 节。由此带来两点要确认的处理：写入前核对模型对它单独核对（M1），generator 里的环境信息要用户确认（M2）。实现见 [指标工程化](metric-engineering.md) 第 9 节 M-E1、M-E2。

## 6. 与 CMDB 共享实体时的字段归属

本节描述参考工程的做法。新产品不再有合并这一步，也没有保护字段：每个字段由哪个子系统提供，在合成时直接规定，见 [同步引擎](sync-engine.md) 4.1、4.2。

### 6.1 指标写入的字段

指标子系统是 `service_name_metric` 的唯一来源，同时提供数据集实体 `metric:service-metrics` 的全部字段。它还写服务的公共字段（`service_key`、`display_name`、`identity_status`）和应用候选的两个字段，但这些字段以 CMDB 或合成为准：

- 服务被多个子系统观测到时，`service_key`、`display_name` 用归一后的服务名，各方一致；`cmdb_id`、`owner`、`status`、`department`、`version` 只取 CMDB（[同步引擎](sync-engine.md) 4.2）。
- 应用的字段全部取 CMDB，指标只把应用计入 `observed_sources`（[同步引擎](sync-engine.md) 4.1）。

### 6.2 参考工程的保护规则

参考工程在本地缓存合并时，若上一次写入来自 CMDB，8 个字段不被后续源覆盖（`state.py:69-71`）。当前 9 个服务都不是 CMDB 设备，保护规则不生效；合并后服务的 `source` 是最后写入的源（12-25 字段表实测 yshop-mall 为 `trace`）。新结构下 `source` 按固定顺序取第一个提供方，服务被 CMDB 观测到之前是日志、指标、Trace、夜莺中最靠前的那个；指标的 9 个服务里，yshop-mall 和 yshop-gateway 同时被日志观测，按固定顺序 `source` 取 log；其余 7 个取 metric。这 7 个里 yshop-h5、yshop-upms 只被指标观测，另外 5 个同时被 Trace 观测（实测 12-23，固定顺序见 [同步引擎](sync-engine.md) 4.4）。数据集实体带源名前缀，互不合并，`source` 固定为 `metric`。

## 7. 数据怎么更新到 UModel

本节描述参考工程的做法：每个子系统各跑一轮，转换后与本地缓存合并，再写入 uModel。新产品改为原始数据入库、全部按实体合成后一次写入，见 [同步引擎](sync-engine.md)；指标自己的流程见 [指标工程化](metric-engineering.md) 第 4 节。7.2 的接口、请求格式和 Update 写入方式不变。

### 7.1 一次同步的步骤

来源：`pipeline.py:15-35`、`base.py:18-25`、`state.py`。

| 步骤 | 做什么 | 失败时 |
|---|---|---|
| 1 | 获取本地状态库的文件锁 | 另一个进程持有锁，报错退出 |
| 2 | 重放上次没写完的数据（outbox） | 写入失败则报错，数据保留到下次 |
| 3 | 组装参数并发 `GET /series`；`read_metadata` 为 true 时再发 `/metadata` | 报错，本次不产生任何写入 |
| 4 | 聚合指标名、标签、服务名，组装实体、关系和模型元素，校验关系端点 | 行数或指标数超上限报错 |
| 5 | 与本地缓存合并（保护规则、时间、来源） | |
| 6 | 写入 uModel：先模型元素，再实体，再关系 | 见 7.2 |
| 7 | 全部成功后更新本地缓存和游标（`last_success_at`） | |

`apply=False` 时只有第 3、4 步，不碰状态库和 uModel（`pipeline.py:16-17`）。步骤 3 是单次请求，没有分页。

### 7.2 写入 uModel

- 模型元素最先提交：`write()` 先调 `put_elements()`，先 `POST /api/v1/umodel/{ws}/validate` 校验，再 `POST /api/v1/umodel/{ws}/elements` 注册（`umodel.py:41-42`、`umodel.py:33-39`）。重新提交同名元素是原地替换。
- 实体写 `POST /api/v1/entitystore/ymall/entities:write`，关系写 `relations:write`，每批 100 条（`platform.batch_size`，`config.toml:7`、`umodel.py:43-52`）。
- 每批的幂等键由工作空间、源名称、同步时间、记录类型、批次序号和内容算出（`umodel.py:48-50`）。
- 每条记录的写入方式都是 Update：整体替换，uModel 只保留首次观测时间。所以每次写入都带全字段。

### 7.3 同步方式和频率

| 项 | 值 | 说明 |
|---|---|---|
| 同步方式 | 全量窗口 | 每次读最近 `lookback_seconds`（3600 秒）内的标签组合，不按游标增量；游标只记录上次成功时间 |
| 间隔 | 300 秒 | `sources.metric.interval_seconds`，守护进程模式下生效 |
| 保活时间 | 86400 秒 | `sources.metric.keep_alive_seconds`；新结构下按实体类型统一为 86400 |
| 执行顺序 | 指标排第三 | 五个子系统按 cmdb、log、metric、trace、alert 的顺序（`adapters/__init__.py:7`、[CMDB 业务处理逻辑](cmdb-logic.md) 7.3） |

## 8. VictoriaMetrics 里的变更怎么处理

| 源端的变更 | 当前行为 | uModel 里的结果 |
|---|---|---|
| 出现新指标名 | 下次同步的元素 metrics 加一条 | 元素原地替换，多一条指标 |
| 指标名在窗口内不再出现 | 元素减一条；数据集 `metric_names` 减少 | 元素原地替换，少一条指标。本地模型种子的指标不会因此保留 |
| 出现新服务（新的 `service_name` 值） | 新服务实体 + has_dataset 关系；在名单里再加 contains 和应用候选 | 新建实体和关系 |
| 服务在窗口内不再出现 | 不再产生它的候选，不做任何处理 | 实体和关系保留，最近观测时间不再刷新；新产品报告为消失的记录 |
| 某行的 `service_name` 没有值 | 静默跳过该行 | 无变化；新产品记一条字段取值警告 |
| 出现新标签 | 数据集 `fields` 加一个键 | 数据集实体更新 |
| vmauth 开放了 `/metadata` 且 `read_metadata` 打开 | 类型按真实值，counter 不再写 gauge | 元素里类型更新 |
| 修改选择器或 `query_labels` | 下次采集和生成的 generator 跟着变 | 元素原地替换；发现的范围变化 |
| 窗口内没有匹配行 | 提示，不提交元素 | 数据集实体仍更新；服务和关系无变化 |

当前没有任何显式的过期或删除操作。新产品对这些行为的增补：消失的服务和数据集关系在同步结果里报告为消失的记录（只报告，不做过期）；`service_name` 缺失改为记警告；其余行为相同。

## 9. 实测记录

2026-12-28 23:03 对 observe.io 的 VictoriaMetrics 做了只读采集，全部是 GET 请求，用的是参考工程 `.env` 里配置的账号；另用 uModel 的查询接口读取了线上模型元素。采集脚本放在 `/tmp/metric-probe/`（`probe.py` 到 `probe4.py`），输出经过聚合，不含凭据和标签的敏感值。这个目录会被系统清理，需要长期保留时应放进项目。

| 项 | 结果 |
|---|---|
| VictoriaMetrics 版本 | 没有查到。`/api/v1/status/buildinfo` 返回 400（vmauth 账号 tenant-b 无此路由） |
| `/api/v1/series` | HTTP 200，窗口 1 小时（1798466589 到 1798470189） |
| series 行数 | 63 行，全部带 `service_name`，全部带 `app_id`、`env`、`namespace` |
| 响应大小 | 11052 字节，平均每行 175.4 字节 |
| 指标名 | 7 个：`app:container_cpu_limit:cores`、`app:container_cpu_usage:cores`、`app:container_memory_limit:bytes`、`app:container_memory_working_set:bytes`、`app:container_network_transmit:rate_bytes`、`app:container_restarts:total`、`app:pod_status:ready` |
| 标签 | 6 个：`app_id`、`container`、`env`、`namespace`、`pod`、`service_name` |
| 服务 | 9 个：yshop-auth、yshop-gateway、yshop-gen、yshop-h5、yshop-mall、yshop-monitor、yshop-upms、yshop-weixin、yshop-xxljob |
| `/api/v1/metadata` | HTTP 400，`user tenant-b missing route for "/api/v1/metadata"` |
| dry-run 转换结果 | 实体 11 个（服务 9、数据集 1、应用 1）、关系 18 条（contains 9、has_dataset 9）、模型元素 1 个（7 条指标，全部 gauge）、提示 1 条；快照 JSON 18474 字节 |
| 线上 ymall 工作空间 | 30 个模型元素；`aiops.metric.service` 有 7 条指标，全部 gauge，generator 与快照一致 |
| 12-23 快照对照 | 实体 11、关系 18、元素 1（7 条指标）、提示 1，与 12-28 的计数和内容一致 |

## 10. 本版默认决定

| 编号 | 事项 | 建议 | 依据 |
|---|---|---|---|
| M1 | 动态模型元素与“写入前核对模型”的关系 | 确认 `aiops.metric.service` 是唯一由同步产出的模型元素；写入前核对对它单独处理：只核对其引用的实体集、存储元素和 link 元素仍在线上模型，不核对 metrics 内容 | [同步引擎](sync-engine.md) 第 5 节已写明例外；metrics 是本子系统自己的产出，每轮以新为准，见 5.6 |
| M2 | generator 里写死的 `app_id`、`env`、`namespace` | 保留：uModel 查询数据集时需要这些条件过滤；来源改为采集参数，并新增一致性校验：generator 的标签条件必须与选择器一致，不一致报错 | 环境信息写进模型是既有事实（4.4 第 3 点）；校验防止模型查询范围与采集范围不一致 |
| M3 | `read_metadata` 关闭时类型全按 gauge | 保留现状：提示沿用参考工程文案，文档和界面注明“类型未验证，按 gauge”；vmauth 开放 `/metadata` 后可打开开关 | 该部署实测 400（3.3）；类型影响 rate/SLO 推断 |
| M4 | 没有 `service_name` 的行 | 记一条字段取值警告（按行聚合计数），该行仍计入数据集的指标名和标签，只是不产生服务实体 | 参考工程静默跳过（4.4 第 2 点）；新产品的警告判定需要覆盖它。当前 63 行全部有值，未触发 |
| M5 | 数据集名称 `service-metrics` | 从写死改为映射配置的默认值，允许改名；写入过数据之后改名会产生一个新的数据集实体，界面上要提示这一点 | 参考工程写死（`metric.py:36`）；日志源的数据集名取自可配的 `index_pattern`，指标源对齐后口径一致。数据集的业务键是 `metric:<名称>`，改名等于换一个实体 |
