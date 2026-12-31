# UModel 模型设计

> 开发与联调请先读[V1 决策表](product-decisions.md)。字段缺失、来源优先级和端点去重见[映射规则](mapping-rule-spec.md)，验收数据见[场景表](acceptance-scenarios.md)。

> 本文中的 Python 表达式与历史测试向量定义跨语言兼容行为。生产实现使用 Go，必须逐字节复现第 7 节序列化规则，包括空格与非 ASCII 字符。平台自己的接口另见[API 设计](../development/03-api.md)。

本文记录 aiops 模型（ymall 工作空间当前在线上跑的这一套）的配置，以及向这个模型写入数据必须遵守的规则。产品的定位是模型驱动：模型以线上工作空间为准，本文是它的“默认模型”——aiops 默认映射按它预填（[模型适配](model-adaptation.md) 第 5 节），换一套模型时产品改用新模型，本文的元素清单只是默认值。

**配置来源**　2026-12-28 从 `http://umodel.observe.io` 的 `ymall` 工作空间读取，查询语句是 `.umodel | sort name | limit 2000`，返回 30 个模型元素。页面 `http://umodel.observe.io/workspaces/ymall/umodel` 展示的就是这份数据。同日按决定 E2 给 `aiops.application` 加了 `app_code` 字段，加完后重新读取复核。

**与本地文件的关系**　参考工程的 `models/aiops.json` 也是 30 个元素，身份（domain、kind、name）和版本与线上全部一致，内容有两处不同：`aiops.metric.service`，见第 6 节；`aiops.application`，线上多了 `app_code` 字段，本地文件没有。两者不一致时以线上为准。

要注意的是，参考工程的 `init --apply` 命令会用本地模型重新注册全部元素，内容与 `models/aiops.json` 相同，而重新提交同名的元素是原地替换（2026-12-28 在测试工作空间实测）。这会把线上的 `app_code` 去掉。`sync --apply` 不重新注册整个模型，只在指标同步时提交 `aiops.metric.service`。Go 版命令行的 `init` 行为相同。这两个模型文件需要同步加上 `app_code`，或者不再对 `ymall` 运行 `init`。

## 环境保护

Q15 采用线上包含 `app_code` 的结构。禁止旧初始化文件覆盖。写入前校验实际引用及端点。非空动态指标清单按配置元素名更新，纯列表变化单列。写入中断按[异常核查](sync-exception-handling.md)执行。

## 1. 基本信息

| 项 | 值 | 说明 |
|---|---|---|
| 服务地址 | `http://umodel.observe.io` | 匿名访问，图存储 provider 为 `file.memory`，只支持 `mode=plan` |
| 工作空间 | `ymall` | 名称 `ymall AIOPS`，状态 `active`。测试用的 `ymall-test` 见第 10 节 |
| domain | `aiops` | 所有模型元素和实体记录都在这个 domain 下 |
| environment | `prod` | 不是模型元素，是实体属性。参考工程从 `platform.environment` 写入，它参与实体 ID 计算 |
| 模型元素 | 30 个 | 版本均为 `v1.0.0` |

30 个元素按类型分布：entity_set 5、entity_set_link 9、log_set 1、metric_set 1、trace_set 1、event_set 1、external_storage 3、victoriametrics 1、storage_link 4、data_link 4。

## 2. 实体集（entity_set，5 个）

五个实体集的公共约定：

- 主键字段是 `id`，`id_generator` 为 `id`，表示实体 ID 等于字段 `id` 的值。ID 由写入方算好传入，uModel 不生成。
- `name_fields` 是 `display_name`。
- `first_observed_time_field` 是 `__first_observed_time__`，`last_observed_time_field` 是 `__last_observed_time__`。这两个字段被实体集引用，不列在 `fields` 里。

### 2.1 公共字段

五个实体集都有下面 5 个字段。

| 字段 | 类型 |
|---|---|
| `id` | string |
| `display_name` | string |
| `environment` | string |
| `source` | string |
| `observed_sources` | json_array |

### 2.2 aiops.application（应用，特有 6 个字段）

| 字段 | 类型 |
|---|---|
| `cmdb_id` | string |
| `owner` | string |
| `status` | string |
| `department` | string |
| `version` | string |
| `app_code` | string |

`app_code` 是 2026-12-28 按决定 E2 加的，线上已生效。它取 CMDB 应用系统设备的 `app_code` 字段，当前只有 54 号设备有值，是 mall。新产品创建应用实体时这个字段必填，校验由产品自己做，见 [CMDB 工程化](cmdb-engineering.md) 第 4 节。

### 2.3 aiops.service（服务，特有 11 个字段）

| 字段 | 类型 |
|---|---|
| `service_key` | string |
| `cmdb_id` | string |
| `owner` | string |
| `status` | string |
| `department` | string |
| `version` | string |
| `identity_status` | string |
| `service_name_log` | string |
| `service_name_metric` | string |
| `service_name_trace` | string |
| `service_name_alert` | string |

### 2.4 aiops.resource（资源，特有 8 个字段）

| 字段 | 类型 |
|---|---|
| `cmdb_id` | string |
| `resource_type` | string |
| `owner` | string |
| `status` | string |
| `ip_address` | string |
| `hostname` | string |
| `department` | string |
| `version` | string |

### 2.5 aiops.dataset（数据集，特有 5 个字段）

| 字段 | 类型 |
|---|---|
| `dataset_kind` | string |
| `model_name` | string |
| `endpoint` | string |
| `fields` | json_object |
| `metric_names` | json_array |

### 2.6 aiops.alert（告警，特有 9 个字段）

| 字段 | 类型 |
|---|---|
| `source_event_id` | string |
| `rule_id` | string |
| `severity` | string |
| `status` | string |
| `trigger_time` | time |
| `recover_time` | time |
| `tags` | json_object |
| `evidence_url` | string |
| `correlation_status` | string |

字段合计：application 11 个、service 16 个、resource 13 个、dataset 10 个、alert 14 个。每个字段由哪个子系统写入、取值路径是什么，见 [子系统字段表](subsystem-fields.md)。

## 3. 关系（entity_set_link，9 个）

| 元素名 | 起点 | 终点 | 关系类型 |
|---|---|---|---|
| `aiops.application_contains_service` | aiops.application | aiops.service | contains |
| `aiops.application_runs_on_resource` | aiops.application | aiops.resource | runs_on |
| `aiops.service_runs_on_resource` | aiops.service | aiops.resource | runs_on |
| `aiops.service_calls_service` | aiops.service | aiops.service | calls |
| `aiops.service_depends_on_service` | aiops.service | aiops.service | depends_on |
| `aiops.service_has_dataset_dataset` | aiops.service | aiops.dataset | has_dataset |
| `aiops.alert_affects_service` | aiops.alert | aiops.service | affects |
| `aiops.resource_runs_on_resource` | aiops.resource | aiops.resource | runs_on |
| `aiops.resource_belongs_to_application` | aiops.resource | aiops.application | belongs_to |

关系类型共 7 种：contains、runs_on、calls、depends_on、has_dataset、affects、belongs_to。

uModel 的关系定义只有起点、终点和关系类型三项，不声明基数，也没有关系属性的 schema。关系记录上附带的属性（如 `evidence_url`、`call_count`）由写入方自行携带，不在模型里声明。

## 4. 观测数据集（4 个）

| 元素名 | kind | 字段 | 其他配置 |
|---|---|---|---|
| `aiops.log.service` | log_set | `timestamp`(time)、`service_name`、`environment`、`level`、`message`、`trace_id` | `time_field` 为 `timestamp`；`tag_fields` 为 `service_name`、`environment`、`level`；`name_fields` 为 `message` |
| `aiops.metric.service` | metric_set | 标签 `service_name`（`dynamic: true`） | `query_type` 为 `prom`；`metrics` 7 条，见第 6 节 |
| `aiops.trace.service` | trace_set | `trace_id`、`span_id`、`parent_span_id`、`service_name`、`timestamp`(time) | `protocol` 为 `jaeger`；`trace_id_field`、`span_id_field`、`parent_span_id_field` 取同名字段；`time_field` 为 `timestamp` |
| `aiops.alert.service` | event_set | `timestamp`(time)、`service_name`、`severity`(integer)、`message` | `time_field` 为 `timestamp` |

未标注类型的字段都是 string。

## 5. 存储与关联

### 5.1 存储（4 个）

| 元素名 | kind | 配置 |
|---|---|---|
| `aiops.storage.log` | external_storage（type `opensearch_dashboard_proxy`，name `log`） | endpoint `http://log.observe.io`；index `app-log-*`；console_proxy `/api/console/proxy`；filters `{"app_id": "mall", "env.keyword": "prod"}`；query_dialect `opensearch_dsl`；credential_ref `secret://ymall/log-readonly` |
| `aiops.storage.metric` | victoriametrics | endpoint `http://vmauth.observe.io`；api_prefix `/api/v1`；family `label-timeseries`；credential_ref `secret://ymall/metric-readonly` |
| `aiops.storage.trace` | external_storage（type `jaeger`，name `trace`） | endpoint `http://jaeger.observe.io`；credential_ref `secret://ymall/trace-readonly` |
| `aiops.storage.alert` | external_storage（type `nightingale`，name `alert`） | endpoint `http://n9e.observe.io`；credential_ref `secret://ymall/alert-readonly` |

三个 type 值 `opensearch_dashboard_proxy`、`jaeger`、`nightingale` 不在 uModel 0.6.0 的 schema 定义里，但校验接受。`credential_ref` 只是一个字符串，uModel 不解析它，也不能用它保存凭据。

### 5.2 数据集到存储的关联（storage_link，4 个）

| 元素名 | 数据集 | 存储 | fields_mapping |
|---|---|---|---|
| `aiops.log_stored_in` | aiops.log.service | aiops.storage.log | `timestamp→timestamp`、`service_name→service_name`、`environment→env`、`level→severity`、`message→message`、`trace_id→trace_id` |
| `aiops.metric_stored_in` | aiops.metric.service | aiops.storage.metric | `service_name→service_name` |
| `aiops.trace_stored_in` | aiops.trace.service | aiops.storage.trace | `service_name→serviceName` |
| `aiops.alert_stored_in` | aiops.alert.service | aiops.storage.alert | `service_name→tags.service_name` |

### 5.3 实体到数据集的关联（data_link，4 个）

四个元素的 `data_link_type` 都是 `related_to`，起点都是 aiops.service。

| 元素名 | 数据集 | fields_mapping |
|---|---|---|
| `aiops.service_related_to_log` | aiops.log.service | `service_name_log→service_name` |
| `aiops.service_related_to_metric` | aiops.metric.service | `service_name_metric→service_name` |
| `aiops.service_related_to_trace` | aiops.trace.service | `service_name_trace→service_name` |
| `aiops.service_related_to_alert` | aiops.alert.service | `service_name_alert→service_name` |

## 6. 动态生成的元素：aiops.metric.service

线上这个元素有 7 条 metrics，本地 `aiops.json` 只有 1 条。原因是参考工程的指标适配器在每次同步时，按 VictoriaMetrics `/api/v1/series` 在回看窗口内发现的指标名重新生成这个元素并注册（`adapters/metric.py:57-75`）。所以它的 `metrics` 随 VictoriaMetrics 的指标变化，不是静态定义。

| 指标名 | 类型 |
|---|---|
| `app:container_cpu_limit:cores` | gauge |
| `app:container_cpu_usage:cores` | gauge |
| `app:container_memory_limit:bytes` | gauge |
| `app:container_memory_working_set:bytes` | gauge |
| `app:container_network_transmit:rate_bytes` | gauge |
| `app:container_restarts:total` | gauge |
| `app:pod_status:ready` | gauge |

每条 metric 的 `generator` 都是 `<指标名>{service_name="$service_name",app_id="mall",env="prod",namespace="shopping"}`。其中 `$service_name` 是占位符，uModel 查询时替换成具体服务的值；`app_id`、`env`、`namespace` 三个标签条件来自参考工程 `config.toml` 的 `[sources.metric.query_labels]`，是写死在模型里的环境信息。每条 metric 还带 `golden_metric: false` 和 `query_mode: range`，元素的 spec 多一个 `needs_processing: false`。

## 7. 实体 ID 规则

决定：沿用参考工程的 UUIDv5 算法。

算法（`semantics.py:9-10`）：

```python
uuid.uuid5(uuid.NAMESPACE_URL, json.dumps([workspace, environment, kind, key], ensure_ascii=False)).hex
```

- `workspace`、`environment`：参考工程 `platform` 配置里的工作空间和环境，当前是 `ymall`、`prod`。
- `kind`：实体类型名，默认模型取 application、service、resource、dataset、alert 之一；换模型后是模型里的实体类型短名。
- `key`：业务键。每类实体的业务键规则是映射配置的一部分（[模型适配](model-adaptation.md) 第 3 节），aiops 默认映射的取值见第 5 节和[默认映射的字段来源](subsystem-fields.md)；要点：应用和资源是 `cmdb:<设备 id>` 模板，服务是归一后的服务名，数据集带源名前缀，告警是 episode 三元组模板。
- 输出 32 位小写十六进制，同时写入 `__entity_id__` 和字段 `id`。

同一个业务键无论由哪个子系统写入，算出的 ID 都相同。多个子系统的数据能合并成同一个实体，靠的就是这一点。

测试向量（2026-12-28 复算，与线上记录一致）：

| kind | key | ID |
|---|---|---|
| application | `cmdb:54` | `0f597b3349a35192a0f5439db2fe0558` |
| service | `yshop-mall` | `09b8876149a55f0ab669e7a37c861d48` |
| service | `yshop-gateway` | `0457c7cc2f565f019f52a67618e54bf2` |
| resource | `cmdb:60` | `43a55cb814f851c5b9db8ada20f8d848` |
| resource | `cmdb:59` | `90a90748c048567ea4bea7ac38f4c949` |
| dataset | `metric:service-metrics` | `90d9640ed4615dd58cfb06f9a6bd789a` |
| dataset | `log:app-log-*` | `d1e6294d6c9e5b5a9c59787316ae0503` |

## 8. 写入协议

### 8.1 接口

| 用途 | 接口 |
|---|---|
| 列出工作空间 | `GET /api/v1/workspaces` |
| 读取工作空间 | `GET /api/v1/workspaces/{ws}` |
| 创建工作空间 | `POST /api/v1/workspaces` |
| 写入前校验模型 | `POST /api/v1/umodel/{ws}/validate` |
| 注册模型元素 | `POST /api/v1/umodel/{ws}/elements` |
| 写入实体 | `POST /api/v1/entitystore/{ws}/entities:write` |
| 写入关系 | `POST /api/v1/entitystore/{ws}/relations:write` |
| 查询模型、实体、关系 | `POST /api/v1/query/{ws}/execute` |

写入实体和关系的请求体（参考工程 `umodel.py:48-50`）是 `{"entities": [记录…], "partial_success": false, "idempotency_key": "<摘要>"}`，写关系时把 `entities` 换成 `relations`。参考工程每批 100 条，取自 `platform.batch_size`。

### 8.2 实体记录的协议字段

| 字段 | 取值 | 说明 |
|---|---|---|
| `__domain__` | `aiops` | |
| `__entity_type__` | `aiops.application` 等 | 实体集的全名 |
| `__entity_id__` | 32 位小写十六进制 | 必填。不是 32 位小写十六进制时校验失败 |
| `__category__` | `entity` | |
| `__method__` | Create、Update、Expire、Delete | 参考工程固定用 Update |
| `__first_observed_time__` | 秒级时间戳 | |
| `__last_observed_time__` | 秒级时间戳 | |
| `__keep_alive_seconds__` | 整数，单位秒 | 保活时长 |

uModel 的图存储在写入时还会给记录加上 `__deleted__`（值为 false），不需要写入方提供。

### 8.3 关系记录的协议字段

| 字段 | 取值 |
|---|---|
| `__src_domain__`、`__src_entity_type__`、`__src_entity_id__` | 起点实体的 domain、类型、ID |
| `__dest_domain__`、`__dest_entity_type__`、`__dest_entity_id__` | 终点实体的 domain、类型、ID |
| `__relation_type__` | contains、runs_on 等关系类型 |
| `__category__` | `entity_link` |
| `__method__`、`__first_observed_time__`、`__last_observed_time__`、`__keep_alive_seconds__` | 与实体记录相同 |

### 8.4 写入行为

以下行为按 uModel 源码（commit `5cd06e9` 和 v0.6.0 发行包）核对。observe.io 返回的版本号是 `dev`，它与这两个版本是否完全一致没有核对。

- Update：记录不存在则创建，存在则整体替换，只保留原来的 `__first_observed_time__`。所以每次写入都要带上需要保留的全部字段。
- `partial_success=false` 只保证校验阶段整批拒绝。存储阶段不回滚同批已成功的记录，不是事务。
- 幂等键是进程内缓存，uModel 重启后失效。
- 过期清理是空实现，保活到期不会删除记录。只有带时间范围的查询，才会过滤掉保活已过期的记录。

以下三条是 2026-12-28 在测试工作空间 `ymall-test` 上实测的结果，线上服务的行为：

- Update 写入已存在的记录时，保留原来的 `__first_observed_time__`。实体和关系都如此。
- uModel 不按模型校验业务字段和关系。模型里没有的字段会被接受并原样保存；模型里声明的字段缺失也被接受；模型里没有的端点组合的关系也被接受。写入时校验的是 ID 和协议字段。
- 重新提交已注册的同名元素是原地替换，元素数量不变。

## 9. 工作空间当前数据

2026-12-28 实测。

| 实体集 | 数量 |
|---|---|
| aiops.application | 1 |
| aiops.service | 13 |
| aiops.resource | 2 |
| aiops.dataset | 3 |
| aiops.alert | 53 |

13 个服务实体里，9 个带 `service_name_trace`，2 个带 `service_name_alert`（2026-12-28 查询，见 [Trace 业务处理逻辑](trace-logic.md) 和 [告警业务处理逻辑](alert-logic.md) 的实测记录）。

应用“电子商城”（`cmdb:54`，ID `0f597b3349a35192a0f5439db2fe0558`）的一跳关系共 12 条：contains 10 条、runs_on 1 条、belongs_to 1 条。10 条 contains 的 `evidence_kind` 都是 `configured_application_membership`，它们是参考工程按配置（服务名在 `identity.service_keys` 里，且配置了 `application_cmdb_id`）自动建立的，不是来自 CMDB 的关系数据。

应用“电子商城”这条记录目前还没有 `app_code` 的值，要等新产品第一次写入后才有。2026-12-28 给模型加字段之后复核，五个实体集的数量没有变化，仍是 1、13、2、3、53。

## 10. 测试工作空间 ymall-test

2026-12-28 经用户同意创建，用于新产品的写入测试，避免改动 `ymall` 里现有的 72 个实体。

| 项 | 值 |
|---|---|
| 工作空间 | `ymall-test`，状态 `active` |
| 模型 | 从 `ymall` 复制的 30 个元素，其中 `aiops.application` 带 `app_code` |
| 现有数据 | 2026-12-28 实测留下的 2 个测试实体和 1 条测试关系，可以随时覆盖 |

两点说明：

- 实体 ID 的计算包含工作空间名。同一个业务键在 `ymall-test` 里算出的 ID 与在 `ymall` 里不同，测试空间里的数据不能直接搬到 `ymall`。
- `ymall` 加 `app_code` 之前，先在这个空间做了同样的演练：重新提交应用实体集元素，确认是原地替换、元素数量不变，然后才对 `ymall` 执行。
