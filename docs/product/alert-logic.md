# 告警子系统（夜莺）业务处理逻辑

> 前文的参考工程与线上样本保留原始口径。末节方案按[V1 决策表](product-decisions.md)执行。固定快照和补充夹具的期望值见[验收场景](acceptance-scenarios.md)。

> 以下实测与 Python 文件行号保留作历史对照。V1 使用 Go 实现，采集协议可对照 `semantic-umodel-main/go/internal/adapters/alert.go`，正式转换与合成遵循[模型适配](model-adaptation.md)和[同步引擎](sync-engine.md)。具体参数见[工程化设计](alert-engineering.md)。

本文整理告警子系统的业务处理逻辑：夜莺有哪些告警数据、参考工程怎么读取和转换、字段怎么对应到 UModel 模型、数据怎么写入 uModel。模型定义见 [UModel 模型设计](umodel-model.md)，全部字段的取值路径见 [子系统字段表](subsystem-fields.md)。

**依据**　正文对每项内容注明来源：

| 来源 | 说明 |
|---|---|
| 代码 | 参考工程当前的处理逻辑，以 `adapters/alert.py` 为主，共 36 行 |
| 实测 12-23 | 参考工程对 observe.io 做的一次只读同步快照，保存在 `data/doctor/alert.json` |
| 实测 12-25 | 《UModel实体字段来源与实测值.xlsx》的实测记录，见 [子系统字段表](subsystem-fields.md) 第 1 节 |
| 实测 12-28 | 2026-12-28 对 observe.io 的夜莺做的只读采集：登录、当前表和历史表的列表请求、分页行为、hash 稳定性、uModel 线上查询 |

夜莺在 observe.io 上是一套带 Prometheus 告警规则的部署：事件记录带 `prom_ql`、`prom_eval_interval`、`prom_for_duration` 字段（实测 12-28，30 天窗口 1058 条记录全部有这 39 个键）。软件版本号没有查到；登录接口的响应结构（`dat.access_token`）和事件接口路径（`/api/n9e/alert-cur-events`、`/api/n9e/alert-his-events`）与夜莺 v6 及以后的接口形态一致，属推测，没有从服务端核实。

**与新产品的关系**　第 2 到 9 节描述参考工程现在的做法，每项注明来源。新产品的处理流程和变量见 [告警工程化](alert-engineering.md)。2026-12-28 起同步的整体结构改为“各子系统把原始数据存入本地库，全部按实体合成后一次写入”，见 [同步引擎](sync-engine.md)。受影响的是 7.1 里的本地缓存合并，这部分描述的合并方式不再采用；窗口计算、告警标识、字段和关系的对应关系不变。夜莺原始数据在原始层怎么存，由本文第 10 节 A1 定。 2026-12-31 起产品是模型驱动的：这里的对应关系配置在默认映射里（[模型适配](model-adaptation.md) 第 3、5 节），换一套模型时按新模型重新配，机制见该文。

## 1. 结论

告警同步做三件事：按游标增量读取当前表和历史表，把每条事件转成一个告警实体，事件标签里有服务名时再建一个服务实体和一条 affects 关系。

告警标识是 `episode:<rule_id>:<hash>:<trigger_time>`（`alert.py:23`）。同一规则反复触发是不同的告警：线上 ymall 工作空间的 53 个告警实体来自 3 条 rule_id，其中 46 条同名 `HostCPUHighIowait`（实测 12-28 查询 uModel）。规则不能当作告警的唯一标识。

当前在 observe.io 上的实际数据（实测 12-28）：当前表 total=0（12-25 也是 0）；历史表近 24 小时 12 条、近 7 天 100 条、近 30 天 1058 条，30 天共 534 个告警 episode。每条事件的恢复/未恢复状态有一条已知缺陷：同一 episode 在历史表里有恢复和未恢复两条记录，参考工程按响应顺序后写覆盖，恢复状态被未恢复记录覆盖成 active（见 4.4 第 1 点）。

## 2. 连接方式与当前用到的配置

### 2.1 连接方式

| 项 | 值 | 依据 |
|---|---|---|
| 地址 | `http://n9e.observe.io` | `config.toml:128` |
| 认证 | 登录换 token。`POST /api/n9e/auth/login`，请求体是用户名和密码，从响应的 `dat.access_token` 取 token，之后的请求在 `Authorization` 头里带 `Bearer <token>` | `config.toml:129-133`、`http.py:38-48`、`http.py:71-74` |
| 凭据来源 | 环境变量 `OBSERVE_USERNAME`、`OBSERVE_PASSWORD`，参考工程从项目根目录的 `.env` 加载 | `config.toml:130-131`、`config.py:49-50` |
| token 失效 | 收到 401 时重新登录一次，再失败就报错 | `http.py:95-99` |
| 超时与重试 | 超时 20 秒；连接错误或 429、5xx 最多重试 3 次 | `http.py:32-33`、`http.py:100-109` |
| 响应大小上限 | 单次响应超过 32 MB 报错 | `http.py:78-80` |

### 2.2 当前配置项

来源 `config.toml:127-143` 的 `[sources.alert]`。

| 配置项 | 当前值 | 作用 | 依据 |
|---|---|---|---|
| `enabled` | `true` | 是否启用告警采集 | `config.toml:134` |
| `interval_seconds` | `60` | 采集间隔，五个子系统里唯一小于 300 秒的 | `config.toml:135` |
| `keep_alive_seconds` | `604800` | 写入告警实体和 affects 关系的保活时间（7 天） | `config.toml:136`、`semantics.py:78` |
| `lookback_seconds` | `86400` | 回看窗口。没有游标时取最近 24 小时 | `config.toml:137`、`alert.py:12` |
| `overlap_seconds` | `300` | 游标重叠。窗口起点向前多取 5 分钟，覆盖边界遗漏 | `config.toml:138`、`alert.py:12` |
| `page_size` | `100` | 每页条数 | `config.toml:139`、`base.py:31` |
| `max_pages` | `100` | 最多读取的页数，超过报错 | `config.toml:140`、`base.py:34`、`base.py:51` |
| `active_path` | `/api/n9e/alert-cur-events/list` | 当前表（活跃告警）列表接口 | `config.toml:141`、`alert.py:13` |
| `history_path` | `/api/n9e/alert-his-events/list` | 历史表列表接口 | `config.toml:142`、`alert.py:13` |
| `service_labels` | `service_name`、`service`、`application` | 服务标签的候选键，按顺序取第一个非空的 | `config.toml:143`、`alert.py:30` |

### 2.3 这些配置对应的采集窗口

窗口计算在 `alert.py:12`：`start = max(end - lookback_seconds, last_success_at - overlap_seconds)`，`end` 是本次采集时间。两个含义：

- 首次同步或干跑（没有游标）时，窗口是最近 24 小时。
- 正常运行时，参考工程每 60 秒采一次（`config.toml:135`），窗口约是 `[上次成功时间 - 300 秒, 当前时间]`，即最近 6 分钟左右。同步中断后恢复时，窗口从上次成功点接续，不会漏。

窗口只传给历史表。当前表接口不带时间参数（`alert.py:14`），每次都返回全部活跃告警。游标在采集成功后记为本次时间（`base.py:24`），写入本地状态库（`state.py:88`）；干跑不写状态库，游标只出现在结果里。

## 3. 夜莺有哪些数据和字段

### 3.1 读取数据的接口

参考工程只读两个列表接口（`alert.py:13-15`）：

| 接口 | 内容 | 时间参数 | 分页参数 | 参考工程的使用 |
|---|---|---|---|---|
| `GET /api/n9e/alert-cur-events/list` | 当前表，活跃告警 | 不传 | `limit`、`offset`（被这套部署忽略，见 3.4） | 每轮必读 |
| `GET /api/n9e/alert-his-events/list` | 历史表，触发过的告警 | `stime`、`etime`（秒级时间戳） | 同上 | 每轮必读，窗口如 2.3 |

两个接口的响应都是 `dat.list`（记录数组）和 `dat.total`（总数），`alert.py:15` 按这两个路径取。实测当前表 total=0，历史表窗口内按 `stime`/`etime` 过滤，过滤字段是 `trigger_time`（实测 12-28：接口按 7 天窗口返回 100 条，本地按 `trigger_time >= stime` 过滤同为 100 条）。

历史表在不同窗口下的总数（实测 12-28，`stime=now-N天`、`limit=100`）：近 2 天 63、近 3 天 82、近 5 天 82、近 6 天 86、近 7 天 100、近 8 天 110、近 10 天 208、近 14 天 238、近 30 天 1058。当前表近两天都是 0 条（实测 12-25、12-28）。

分页有两个保护（`base.py:42-44`、`base.py:51`）：某一页的内容与之前某一页完全相同，说明接口没有翻页，报错终止；读取的页数超过 `max_pages` 报错终止。已知缺陷 F-01：这套部署忽略 `offset` 参数，见 3.4。

### 3.2 事件记录的字段

历史表事件记录共 39 个键，1058 条记录全部齐全（实测 12-28）。与转换有关和有代表性的字段如下；其余是通知渠道、规则配置等转换不用的字段。

| 字段 | 类型（实测） | 含义 | 参考工程怎么用 |
|---|---|---|---|
| `id` | integer | 事件 id，历史表和当前表各有编号 | 没有时整轮报错（`alert.py:16-18`）；转成字符串写入 `source_event_id`，拼进 `evidence_url` |
| `rule_id` | integer | 告警规则 id | 转成字符串写入 `rule_id`；参与 episode 键 |
| `hash` | string | 事件指纹 | 参与 episode 键。实测 1058 条无缺失，稳定性见 3.3 |
| `trigger_time` | integer，秒级时间戳 | 首次触发时间 | 参与 episode 键；写入 `trigger_time`。缺失时按 0 处理 |
| `recover_time` | integer，秒级时间戳 | 恢复时间，未恢复为 0 | 写入 `recover_time`；非零判定为已恢复 |
| `is_recovered` | integer，0 或 1 | 是否已恢复 | 为 1 判定为已恢复（`alert.py:24`） |
| `rule_name` | string | 规则名称 | 写入 `display_name`，缺失时用 `alert-<事件 id>` |
| `severity` | integer，1、2、3 | 级别 | 转成文本写入 `severity`，缺失写 `unknown`（`alert.py:27`） |
| `tags` | 字符串列表，每项 `键=值` | 事件标签 | 解析成对象写入 `tags`（`alert.py:19`、`semantics.py:28-42`）。实测每条 3、17 或 19 个标签 |
| `tags_map` | — | 标签字典形态 | 这套部署没有这个字段（实测 1058 条都没有），`alert.py:19` 先取 `tags_map` 再取 `tags` 的分支只走到了 `tags` |
| `last_eval_time` | integer | 最近一次规则评估时间 | 不使用 |
| `first_trigger_time` | integer | 首次触发时间（另一份） | 不使用 |
| `target_ident` | string | 目标标识 | 不使用 |
| `prom_ql`、`prom_eval_interval`、`prom_for_duration` | string、integer | Prometheus 规则的表达式和评估参数 | 不使用 |
| `rule_config` | object | 规则配置 | 不使用 |
| `annotations` | object | 事件注释 | 不使用 |
| `original_tags` | 字符串列表 | 原始标签 | 不使用 |
| `group_id`、`group_name`、`cluster`、`datasource_id`、`cate` | — | 归属和来源 | 不使用 |
| `rule_note`、`rule_prod`、`rule_algo`、`trigger_value`、`target_note`、`runbook_url`、`notify_*`、`callbacks`、`extra_config` | — | 规则说明和通知配置 | 不使用 |

当前表的记录结构没有实测样本：当前表连续两天 total=0（12-25、12-28），拿不到一条记录。字段以夜莺的接口定义为准，没有验证。

响应大小（实测 12-28）：`limit=100` 的历史表第一页 224,276 字节，平均每条约 2,243 字节；`limit=2000` 取 30 天全部 1058 条，响应 2,365,165 字节，平均每条约 2,236 字节。当前表空响应 44 字节。

### 3.3 hash 的稳定性

hash 是 episode 键的一部分，它的稳定性决定了同一条告警在两次采集、当前表和历史表之间是否算同一条。2026-12-28 用 30 天窗口的 1058 条历史记录核对（此前没有核对过）：

| 核对项 | 结果 |
|---|---|
| hash 缺失 | 0 条。1058 条全部有 hash |
| 同一次触发内，hash 是否一致 | 一致。同一 (rule_id, trigger_time) 出现多个 hash 的有 41 组、75 对，每一对的标签都不同——它们是同一时间触发的不同告警（不同的标签集），不是 hash 不稳定。同标签不同 hash 的对数为 0 |
| 同一 hash 对应几组标签 | 恰好一组。0 个反例 |
| 不同 hash 数 / 不同标签组数 | 15 个 hash、14 组标签。多出的 1 个来自规则 4：同一组标签在相隔约 17 天的两次触发里得到了不同的 hash |
| 同一 (rule_id, hash) 有几个 trigger_time | 最多 9 个。同一指纹反复触发，每次是不同的 episode。规则 3 的 7 个 hash 覆盖了 521 个 episode，说明 hash 跨触发通常复用 |
| 同一 episode 是否有多条记录 | 524 个 episode 各有 2 条记录，见 3.4 |

结论：同一次触发的所有记录 hash 一致，hash 大多数情况下跨触发复用；但规则 4 的 1 例说明 hash 不保证由规则和标签唯一决定，推测与标签的拼接顺序等采集时的因素有关，没有从夜莺源码核实。对 episode 键的影响有限：同一次触发的记录归并靠 hash 是可靠的，跨触发的区分本来就由 trigger_time 承担，不依赖 hash 跨触发相等。跨表合并（当前表与历史表的同一条告警）没有验证：当前表连续两天是 0 条，拿不到同一告警在两表中的样本；同表内双记录的合并路径已被真实数据覆盖（见 4.4 第 1 点）。

### 3.4 历史表里同一 episode 的两条记录

524 个已恢复的 episode 在历史表里各有一条未恢复记录和一条恢复记录，两条除 `id`、`is_recovered`、`recover_time`、`last_eval_time` 外字段完全相同（实测 12-28，524 对全部如此）：

| 项 | 未恢复记录 | 恢复记录 |
|---|---|---|
| `is_recovered` | 0 | 1 |
| `recover_time` | 0 | 有值。触发到恢复的间隔 60 到 3,180 秒，中位 240 秒 |
| `id` | 较小，先写入 | 较大，后写入（524 对全部如此） |
| 响应中的位置 | 在后 | 在前。接口按 `trigger_time` 降序返回，同 trigger_time 时恢复记录排在前面 |

这意味着：一轮同步里同一 episode 会被处理两次，后处理的未恢复记录把先处理的恢复记录覆盖掉。参考工程的状态因此出错，见 4.4 第 1 点。

### 3.5 规则和标签的分布

实测 12-28，30 天窗口 1058 条记录、534 个 episode：

| 规则 | rule_id | 级别 | 记录数 | episode 数 | 标签个数 |
|---|---|---|---|---|---|
| HostCPUHighIowait | 3 | 2 | 1032 | 521 | 17 |
| 容器cpu使用率告警 | 4 | 3 | 20 | 10 | 3 |
| Kubernetes Node not ready | 1 | 1 | 6 | 3 | 19 |

服务标签命中率：按记录算 1038/1058（98.1%），按 episode 算 524/534。命中的键全部是第二优先级的 `service`，`service_name` 和 `application` 标签在这套数据里不存在。没有服务标签的 10 个 episode 全部是规则 4。触发时间跨度：30 天池里最早的一条在 719.9 小时前（约 30 天前），最新的一条在 7.9 小时前。

## 4. 字段对应关系：夜莺到 UModel

### 4.1 事件字段到实体字段

来源：`alert.py:19-36` 的处理代码。“字段来自哪里”一列是实测 12-28 的结果。

| UModel 字段 | 写入哪些实体 | 含义 | 夜莺取值路径 | 字段来自哪里 | 转换与缺省规则 |
|---|---|---|---|---|---|
| `display_name` | 告警 | 规则名称 | `rule_name` | 根字段 | 缺失时用 `alert-<事件 id>` |
| `source_event_id` | 告警 | 事件 id | `id` | 根字段 | 转成字符串 |
| `rule_id` | 告警 | 规则 id | `rule_id` | 根字段 | 转成字符串；缺失写空字符串 |
| `severity` | 告警 | 级别 | `severity` | 根字段，数字 1、2、3 | 转成文本；缺失写 `unknown` |
| `status` | 告警 | 状态 | `is_recovered`、`recover_time` | 根字段，派生 | `is_recovered` 为 1 或 `recover_time` 非零是 `recovered`，否则 `active` |
| `trigger_time` | 告警 | 触发时间 | `trigger_time` | 根字段 | 整数秒；缺失写 0 |
| `recover_time` | 告警 | 恢复时间 | `recover_time` | 根字段 | 整数秒；缺失写 0 |
| `tags` | 告警 | 事件标签 | `tags_map` 或 `tags` | 根字段 | 归一成对象；实测走 `tags` 列表解析 |
| `evidence_url` | 告警 | 事件在夜莺的地址 | 地址加 `/alert-cur-events/<id>` 或 `/alert-his-events/<id>` | 程序拼接 | 当前表和历史表指向不同的页面 |
| `correlation_status` | 告警 | 服务关联方式 | 按 `service_labels` 顺序查 `tags` | 程序派生 | 命中是 `service_label`，没命中是 `unmatched` |
| `service_key` | 服务 | 服务名 | `tags` 里 `service_labels` 第一个非空值 | 事件标签 | 经 `identity.aliases` 归一；没有服务标签就不产生服务实体 |
| `service_name_alert` | 服务 | 告警侧服务名 | 同上 | 事件标签 | 写入服务的观测字段（`semantics.py:96`） |
| `identity_status` | 服务 | 身份状态 | 程序生成 | | 告警产生的服务按名单判定：在 `service_keys` 里是 `mapped`，否则 `discovered` |

告警实体不写 `cmdb_id`、`owner`、`department`、`version` 这些 CMDB 字段；服务实体上它们也由夜莺留空。

### 4.2 程序生成的字段

| 字段 | 取值 | 规则 |
|---|---|---|
| `id`、`__entity_id__` | 32 位小写十六进制 | UUIDv5，见 5.2 |
| `environment` | `prod` | `platform.environment` |
| `source` | `alert` | 写入方的源名称 |
| `observed_sources` | `["alert"]` | 告警只由夜莺提供 |
| `__domain__`、`__entity_type__`、`__category__`、`__method__` | 见模型设计文档 8.2 | uModel 的协议字段 |
| `__first_observed_time__`、`__last_observed_time__` | 本次同步时间 | 合并时分别取最早和最晚 |
| `__keep_alive_seconds__` | `604800` | `sources.alert.keep_alive_seconds` |

### 4.3 关系

来源：`alert.py:31-33`、`semantics.py:107-122`。

| UModel 关系上的字段 | 取值 | 规则 |
|---|---|---|
| `__src_entity_id__` | 告警实体 ID | 本事件按 5.2 算出 |
| `__dest_entity_id__` | 服务实体 ID | 按服务名即时创建或复用本轮的服务实体 |
| `__relation_type__` | `affects` | 告警影响服务 |
| `source`、`environment` | `alert`、`prod` | |
| 协议字段 | 同实体 | `__category__` 固定为 `entity_link` |

affects 关系上没有附加属性，不携带 `evidence_url`。每个命中服务标签的告警 episode 产生一条 affects；同一告警对同一服务只产生一条（`semantics.py:117-120` 按起点、类型、终点去重）。

### 4.4 当前对应关系里要知道的几点

1. **恢复状态会被覆盖，参考工程有一个实测缺陷。** 历史表里同一 episode 有恢复和未恢复两条记录（3.4），接口把恢复记录排在前面、未恢复记录排在后面，程序后处理的记录覆盖先处理的（`semantics.py:82-84` 按实体 ID 合并，后写覆盖）。结果是一条已恢复的告警写进 uModel 时状态是 active。2026-12-28 干跑验证：7 天窗口 52 个告警实体全部显示 active，而其中 48 个实际已恢复。线上 ymall 的 53 个告警实体是 47 个 recovered、6 个 active，恢复状态是正确的，说明状态覆盖不是夜莺数据形态的必然结果，而是 Python 版处理顺序引入的（写入那批数据的适配器版本没有核实）。新产品的归并规则按 A3 处理：已恢复记录优先。
2. **`severity` 在模型里是 string，原始值是数字 1、2、3。** 代码用 `str()` 转换（`alert.py:27`）。实测线上 53 条告警实体的 `severity` 都是文本（`"2"`、`"3"`、`"1"`）。三个规则的级别分别是 2、3、1，没有统一的含义映射，参考工程不转换级别语义。
3. **`recover_time` 未恢复时写 0，不是空值。** 实测 30 天窗口 534 个 episode 里 10 个未恢复，`recover_time` 全部是整数 0。模型里类型是 time，0 表示还没有恢复，要结合 `status` 判断。见第 10 节 A4。
4. **`trigger_time`、`recover_time` 写的是秒级整数，模型声明是 time。** 原始响应里就是整数（实测 1058 条全部是 int），写入不转换；线上 53 条告警实体的这两个字段读回也全部是整数秒。uModel 按 epoch 秒处理 time 字段，已由线上数据验证。
5. **`tags_map` 的分支没有被这套数据触发。** 这套部署的历史事件只有 `tags` 列表（`键=值` 字符串），没有 `tags_map` 字典。解析函数兼容字典、字符串、`键=值` 列表三种形态（`semantics.py:28-42`）。当前表记录是否带 `tags_map` 没有验证（当前表没有数据）。
6. **同一个规则的告警显示名相同。** `display_name` 取 `rule_name`，线上 53 个告警实体只有 3 个显示名，其中 46 条都是 `HostCPUHighIowait`。区分它们要靠触发时间和 `source_event_id`，见 [告警界面](alert-ui.md) 第 9 节 A-U1。
7. **episode 键的回退路径没有被真实数据触发。** `rule_id`、`hash`、`trigger_time` 有缺失时回退成 `active:<id>` 或 `history:<id>`（`alert.py:23`），实测 1058 条记录三项全部齐全。回退路径的后果是当前表和历史表各建一个实体，只读数据验证不了。
8. **模型里与告警有关的四个元素只是声明，参考工程没有写它们对应的数据。** `aiops.alert.service`（event_set）、`aiops.storage.alert`、`aiops.alert_stored_in`、`aiops.service_related_to_alert` 由模型文件生成（`model.py:47`、`model.py:70-76`），适配器不产生数据集实体。其中 `aiops.alert_stored_in` 的字段映射写的是 `service_name→tags.service_name`，与实际命中的标签名 `service` 不一致，只是模型关联元数据，不影响实体写入。

## 5. 事件怎么对应到 UModel 模型

### 5.1 产生哪些实体

每条事件产生一个告警实体；事件标签里有服务名时再产生一个服务实体；服务名在名单里时再产生一个应用候选（5.5）。一条原始记录只归一类实体。2026-12-28 用 30 天窗口干跑：1058 条事件产生 536 个实体，其中告警 534 个、服务 2 个（分别来自规则 3 和规则 1 的服务标签，两个名字都不在 `service_keys` 名单里，`identity_status` 是 `discovered`）。

### 5.2 实体 ID

按 [UModel 模型设计](umodel-model.md) 第 7 节的 UUIDv5 规则生成：`UUIDv5(工作空间, 环境, alert, 业务键)`。告警的业务键是 `episode:<rule_id>:<hash>:<trigger_time>`（`alert.py:23`）；三项有缺失时回退 `active:<id>` 或 `history:<id>`。当前表和历史表的事件 id 不同（代码注释 `alert.py:21-22`），靠 episode 键把它们归并成同一条告警。这个归并路径没有被真实数据验证：当前表连续两天没有数据；同表内双记录（3.4）走的是同一段合并代码（`semantics.py:82-84`）。

### 5.3 服务的身份和 affects 关系

告警事件的服务名取 `service_labels`（`service_name`、`service`、`application`）里第一个非空的标签（`alert.py:30`）。取到后调用 `graph.service`（`alert.py:32`）：服务实体按归一后的名字建，`display_name` 也是这个名字，写入 `service_name_alert` 观测字段（`semantics.py:96`），`identity_status` 按名单判定。同时建立告警到服务的 affects 关系。取不到服务名时不猜：实体标 `correlation_status = unmatched`，记一条提示（`alert.py:34-36`）。

### 5.4 合法的端点组合

告警能产生的关系只有 affects，合法组合是告警 → 服务（`umodel-model.md` 第 3 节的 `aiops.alert_affects_service`）。服务的实体是即时创建的，关系的两个端点必然都在本轮候选里，所以告警没有“关系端点不在范围内”的跳过路径，也没有关系被跳过的提示。整轮失败的情形有四种：事件没有 id（`alert.py:16-18`）、分页不前进（`base.py:43-44`）、页数超过上限（`base.py:51`）、HTTP 请求失败（`http.py:93-109`）。

### 5.5 按服务名单推导的关系

告警发现的服务名如果在 `identity.service_keys` 里，并且配置了 `application_cmdb_id`，程序会自动建立“应用包含服务”的 contains 关系，并给出只带 ID 的应用候选（`semantics.py:100-104`）。当前 11 个名单服务都是 `yshop-*`，告警里出现的服务名是 `rancher-monitoring-prometheus-node-exporter` 一类，不在名单里，所以告警目前没有产生过 contains 关系（实测 12-28 干跑：关系只有 affects 一种）。

## 6. 与 CMDB 共享实体时的字段归属

本节描述参考工程的做法。新产品不再有合并这一步：每个字段由哪个子系统提供，在合成时直接规定，见 [同步引擎](sync-engine.md) 4.1、4.2。

告警实体只有夜莺写，不与 CMDB 共享。服务实体是多源共享的：夜莺只写 `service_key`、`display_name`（归一名）、`identity_status`（mapped 或 discovered）、`service_name_alert` 和观测时间；`cmdb_id`、`owner`、`status`、`department`、`version` 只取 CMDB。参考工程靠 8 个保护字段避免后续源覆盖 CMDB 的值（`state.py:69-71`，见 [CMDB 业务处理逻辑](cmdb-logic.md) 第 6 节）；对告警产生的服务实体，CMDB 当前没有服务设备，保护规则没有被触发过。新结构下告警对服务实体的贡献就是 `service_name_alert` 一项，见 [同步引擎](sync-engine.md) 4.2。

## 7. 数据怎么更新到 UModel

本节描述参考工程的做法：采集后与本地缓存合并，写入 uModel。新产品改为原始数据入库、全部按实体合成后一次写入，见 [同步引擎](sync-engine.md)；告警自己的流程见 [告警工程化](alert-engineering.md) 第 4 节。7.2 里的接口、请求格式和 Update 的写入方式不变。

### 7.1 一次同步的步骤

来源：`pipeline.py:15-35`、`alert.py:10-36`、`base.py:18-25`。

| 步骤 | 做什么 | 失败时 |
|---|---|---|
| 1 | 获取本地状态库的文件锁 | 另一个进程持有锁，报错退出 |
| 2 | 重放上次没写完的数据 | 写入失败则报错，数据保留到下次 |
| 3 | 登录夜莺 | 报错，本次不产生任何写入 |
| 4 | 按游标算窗口（2.3） | |
| 5 | 读当前表全部分页 | 分页不前进或页数超限时报错 |
| 6 | 读历史表窗口内全部分页 | 同上 |
| 7 | 逐条组告警实体、服务实体、affects 关系；没有服务标签的记提示 | 事件没有 id 时报错 |
| 8 | 校验快照：关系的两端都在本轮实体里，全部可序列化 | 校验失败则报错 |
| 9 | 与本地缓存合并，写入 uModel：先实体后关系 | 写入失败数据保留，下次先重放 |
| 10 | 全部成功后更新本地缓存和游标 | |

### 7.2 写入 uModel

与 CMDB 相同：实体写 `POST /api/v1/entitystore/ymall/entities:write`，关系写 `relations:write`，每批 100 条，幂等键由工作空间、源名称、同步时间、记录类型、批次序号和内容算出，整批接受才算成功（`umodel.py:41-52`）。每条记录都是 Update：不存在则创建，存在则整体替换，uModel 只保留首次观测时间。告警的快照不含模型元素（12-23 快照的 `elements` 是空数组），写入器对空批直接跳过（`umodel.py:34-35`）。`aiops.alert`、`aiops.alert_affects_service`、`aiops.alert.service` 和存储关联这些元素由 `init` 命令统一注册，同步时不重新注册。

### 7.3 同步方式和频率

| 项 | 值 | 说明 |
|---|---|---|
| 同步方式 | 增量 | 五个子系统里唯一按游标增量采集的（`alert.py:12`），窗口见 2.3 |
| 间隔 | 60 秒 | `sources.alert.interval_seconds`（`config.toml:135`） |
| 保活时间 | 604800 秒 | 告警实体和 affects 关系都是 7 天 |
| 执行顺序 | 最后 | 五个子系统按 cmdb、log、metric、trace、alert 的顺序同步 |
| 干跑 | 不落游标 | `apply=False` 时游标只在结果里（`base.py:24`），不写状态库 |

## 8. 夜莺里的变更怎么处理

| 夜莺里的变更 | 当前行为 | uModel 里的结果 |
|---|---|---|
| 新触发一条告警 | 窗口内读到，产生实体 | 新建 |
| 同一指纹再次触发（新的 `trigger_time`） | 是新的 episode，产生新实体 | 新建。旧实体保留。同一 (rule_id, hash) 反复触发实测最多 9 个 episode |
| 告警恢复 | 历史表写入恢复记录；与未恢复记录同轮读到时，状态被未恢复记录覆盖 | 状态错误地保持 active（4.4 第 1 点） |
| 事件从当前表消失、进入历史表 | 当前表记录和历史表记录靠 episode 键归并成同一实体 | 同一实体被历史表的字段覆盖 |
| 修改规则名称 | 窗口内事件的 `rule_name` 变化 | 已有实体的 `display_name` 更新；窗口外的实体不更新 |
| 删除规则 | 历史事件仍在窗口内可读 | 实体保留 |
| 事件滑出窗口 | 不再读到。参考工程没有原始层，本地缓存里的旧记录不再重写 | 实体和关系保留，最近观测时间不再刷新 |
| 事件缺少 `rule_id`、`hash` 或 `trigger_time` | 回退 `active:<id>` 或 `history:<id>` | 当前表和历史表各建一个实体。没有被真实数据触发 |

当前没有任何显式的过期或删除操作。保活到期的记录不会被 uModel 自动清理，只有带时间范围的查询才会把它们过滤掉，见模型设计文档 8.4。新产品在三处不同：恢复记录与未恢复记录的归并按 A3 修复；原始层保留窗口外的事件并每轮重新转换，滑出窗口不再意味着停止刷新；同步结果里报告消失的记录。其余行为相同。

## 9. 实测记录

2026-12-28 对 observe.io 的夜莺做了只读采集。登录用参考工程 `.env` 里配置的账号，全部是列表读请求；另对 uModel 的 `ymall` 工作空间做了只读查询。采集脚本放在 `/tmp/alert-probe/`，输出经过聚合，不含 token、密码、IP 值和标签值。

| 项 | 结果 |
|---|---|
| 登录 | 成功，token 取自 `dat.access_token` |
| 当前表 | total=0（12-25 也是 0），空响应 44 字节 |
| 历史表近 24 小时 | 12 条 |
| 历史表近 7 天 | 100 条，第一页 224,276 字节 |
| 历史表近 30 天 | 1,058 条，`limit=2000` 一页取完，2,365,165 字节，每条约 2.2 KB |
| 事件记录键集合 | 39 个键，1,058 条全部齐全 |
| 分页缺陷 F-01 | 复现：近 8 天窗口 110 条，`offset=100` 的第 2 页与第 1 页完全相同（100 个 id 全部重叠），参考工程报 `API pagination did not advance`，整轮失败 |
| 页码参数 | 可用：`p=2` 返回 10 条不重叠的新记录，`p=1..3` 取完全部 110 条 |
| `page_size=2000` 规避 | 有效：7 天窗口干跑 1.97 秒成功；30 天窗口干跑产生 534 个告警实体、524 条 affects |
| hash 稳定性 | 1,058 条无缺失；同一 hash 只对应一组标签；同一指纹最多 9 次触发 |
| 双记录 | 524 个 episode 各有恢复和未恢复两条记录，恢复记录后写入、先返回 |
| 恢复时长 | 60 到 3,180 秒，中位 240 秒 |
| 规则分布 | 按 episode：规则 3 有 521 个、规则 4 有 10 个、规则 1 有 3 个 |
| 服务标签命中 | 按记录 1,038/1,058（98.1%），命中的全是第二优先级的 `service` |
| 默认配置干跑 | 24 小时窗口：6 个告警实体、1 个服务实体、5 条 affects、提示 1 条（按记录计 2 条） |
| 12-23 快照 | 实体 2 个（告警 1、服务 1）、关系 1 条、提示 0 条 |
| uModel 线上 | 告警实体 53 个：规则 3 有 46 个、规则 4 有 6 个、规则 1 有 1 个；47 个 recovered、6 个 active；`trigger_time`、`recover_time` 全部是整数秒；`source_event_id` 53 个互不相同；保活 604800 |

## 10. 本版默认决定

下面六项是整理告警子系统时的决定，建议按表执行。A1 的原始层存法已按建议写进 [同步引擎](sync-engine.md) 2.2。

| 编号 | 事项 | 建议 | 依据 |
|---|---|---|---|
| A1 | 夜莺的原始层怎么存（增量存法） | 按事件 id 逐条保存接口返回的记录，附首次见到和最近一次见到的时间；转换范围是原始层里的全部事件，不是只有窗口内的。原始层按全局保留天数清理，被清理的才进入“消失的记录”报告 | 事件 id 稳定且全局唯一（实测 30 天无重复 id）；只转换窗口内的事件会让窗口外告警变成“消失”，与不做过期的决定冲突；30 天 1,058 条、约 2.3 MB，全量重转的量可以接受 |
| A2 | 分页怎么改 | 把 `base.py:36` 的 offset 分页改成对夜莺传页码参数 `limit` 加 `p`；重复页保护、页数上限、按 total 停止的三个保护保留。`page_size` 调大作为短期兜底 | 实测 `offset=100` 与第 1 页完全相同，`p=2` 正确翻页；改一处参数拼装，其余逻辑不动 |
| A3 | 同一 episode 多条记录怎么归并 | 归并规则固定为“已恢复优先”：任一记录已恢复，实体就是 recovered，`recover_time` 取恢复记录的值，`source_event_id` 和 `evidence_url` 取与最终状态对应的记录；没有恢复记录时取最新一条 | 实测 524 对双记录，恢复记录先返回、被后返回的未恢复记录覆盖，7 天干跑 52 条全部错标 active；线上已有的 53 条数据恢复状态正确（47 个 recovered），Python 版当前行为会破坏它 |
| A4 | `recover_time` 未恢复时写 0 还是空字符串 | 保持写 0。`status` 是 active 时 0 表示还没有恢复，语义明确；通用规则“取不到值写空字符串”对 time 字段改写为“写 0” | 实测未恢复记录的 `recover_time` 都是 0；空字符串在 time 字段上的行为没有验证 |
| A5 | 当前表还要不要采 | 保留当前表采集。虽然连续两天 total=0，但它是活跃告警的权威来源，一旦有数据，episode 归并（A3）需要两表的记录 | 两表靠 episode 键归并是代码的既定设计（`alert.py:21-23`）；当前表结构没有实测样本，保留采集才能验证 |
| A6 | “变化的记录”怎么算 | 与上一轮比较时，只看业务字段和状态，忽略只有观测时间变化的记录。否则原始层里每条告警每轮都被重写，变化报告全是噪声 | 每条候选按规则带本次采集时间（[同步引擎](sync-engine.md) 第 3 节），全量重转会让全部告警每轮都“变化”；线上 53 条告警按 30 天窗口全量干跑 1.97 秒内完成，重写本身没有性能问题 |
