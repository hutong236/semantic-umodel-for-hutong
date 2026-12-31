# CMDB 业务处理逻辑

> 前文的参考工程与线上样本保留原始口径。末节方案按[V1 决策表](product-decisions.md)执行。固定快照和补充夹具的期望值见[验收场景](acceptance-scenarios.md)。

> 以下实测与 Python 文件行号保留作历史对照。V1 使用 Go 实现，采集协议可对照 `semantic-umodel-main/go/internal/adapters/cmdb.go`，正式转换与合成遵循[模型适配](model-adaptation.md)和[同步引擎](sync-engine.md)。具体参数见[工程化设计](cmdb-engineering.md)。

本文整理 CMDB 子系统的业务处理逻辑：确认哪些 CMDB 对象在同步范围内、CMDB 有哪些数据和字段、字段怎么对应到 UModel 模型、数据怎么写入 uModel。模型定义见 [UModel 模型设计](umodel-model.md)，全部字段的取值路径见 [子系统字段表](subsystem-fields.md)。

**依据**　正文对每项内容注明来源：

| 来源 | 说明 |
|---|---|
| 代码 | 参考工程当前的处理逻辑，文件在 `ymall_aiops/` 下，以 `adapters/cmdb.py` 为主 |
| 实测 12-23 | 参考工程对 observe.io 的 CMDB 做的一次只读同步快照，保存在 `data/doctor/cmdb.json` |
| 实测 12-25 | 《UModel实体字段来源与实测值.xlsx》记录的 observe.io 实测值 |
| 实测 12-28 | 2026-12-28 对 observe.io 的 CMDB 做的只读采集：62 个设备模型、59 台设备、112 条关系、12 种关系类型、2 个通用字段 |
| 接口清单 | observe.io 上 CMDB 的接口清单，共 250 个接口，2026-12-28 读取；并与 kiri 集群里 CMDB v2.6.2 的 349 个接口对比 |

observe.io 的 CMDB 是早于 v2.6.2 的版本：它的 250 个接口全部包含在 v2.6.2 的 349 个接口里，没有业务视图、设备模型的拓扑角色、设备的部门归属这些后来加的功能。具体的软件版本号没有查到，接口清单里标的版本是 API 版本 1.0。

**与新产品的关系**　第 2 到 9 节描述参考工程现在的做法，每项注明来源。新产品的处理流程和变量见 [CMDB 工程化](cmdb-engineering.md)。2026-12-28 起同步的整体结构改为“各子系统把原始数据存入本地库，全部按实体合成后一次写入”，见 [同步引擎](sync-engine.md)。受影响的是本文第 6 节的保护规则和 7.1 的第 7 到 9 步，这两部分描述的合并与写入方式不再采用；字段、归属和关系的对应关系不变。 2026-12-31 起产品是模型驱动的：这里的对应关系配置在默认映射里（[模型适配](model-adaptation.md) 第 3、5 节），换一套模型时按新模型重新配，机制见该文。

## 1. 结论

CMDB 同步做三件事：读取设备和设备关系，把设备归为应用、服务、资源三类实体，把设备关系映射成 UModel 关系，然后写入 uModel。

当前在 observe.io 上的实际结果（实测 12-23、12-28）：同步范围是 3 台设备，应用 1 台、资源 2 台，产生 3 个实体、3 条关系。涉及这 3 台设备的关系共 8 条，另外 5 条被跳过，原因都是关系的另一端设备不在同步范围内。CMDB 里没有服务类设备，所以服务实体目前全部由其他四个子系统产生。

## 2. 连接方式与当前用到的 id

### 2.1 连接方式

| 项 | 值 | 依据 |
|---|---|---|
| 地址 | `http://cmdb.observe.io` | `config.toml:27` |
| 认证 | 登录换 token。`POST /api/v1/auth/login`，请求体是用户名和密码，从响应的 `data.token` 取 token，之后的请求在 `Authorization` 头里带 `Bearer <token>` | `config.toml:28-32`、`http.py:38-48`、`http.py:71-74` |
| 凭据来源 | 环境变量 `CMDB_USERNAME`、`CMDB_PASSWORD`，参考工程从项目根目录的 `.env` 加载 | `config.toml:29-30`、`config.py:10-17` |
| token 失效 | 收到 401 时重新登录一次，再失败就报错 | `http.py:93-99` |
| 超时与重试 | 超时 20 秒；连接错误或 429、5xx 最多重试 3 次 | `http.py:32-33`、`http.py:100-109` |

### 2.2 当前配置的 id

| 配置项 | 当前值 | 作用 | 依据 |
|---|---|---|---|
| `project_id` | `1` | 读取设备和关系时作为查询参数传入 | `config.toml:36`、`cmdb.py:12` |
| `include_device_ids` | `54`、`59`、`60` | 同步范围。不在这个清单里的设备直接跳过 | `config.toml:42`、`cmdb.py:19-20` |
| `application_model_ids` | `22` | 设备的模型 id 等于 22 时识别为应用 | `config.toml:43`、`cmdb.py:30` |
| `service_model_ids` | 空 | 没有配置按模型识别的服务 | `config.toml:44` |
| `service_type_values` | `service`、`microservice`、`服务` | 设备的类别是这三个值之一时识别为服务 | `config.toml:45`、`cmdb.py:26` |
| `service_key_field` | `field_values.service_name` | 服务设备的业务键取哪个字段 | `config.toml:46` |
| `identity.application_cmdb_id` | `54` | 其他子系统发现已知服务时，自动把这些服务挂到这个应用下 | `config.toml:18`、`semantics.py:100-104` |

`project_id` 实测不起过滤作用（实测 12-28）：CMDB 里只有一个“默认项目”，id 是 1，说明是“系统默认项目，用于存放未分配项目的资源”；设备和关系接口的参数清单里没有 `project_id`；带它和不带它读到的设备都是 59 台，关系都是 112 条。已决定删除这个参数，见第 10 节 D4。

### 2.3 这些 id 对应的设备

| 设备 id | 名称 | 模型 | 类别 | 归为哪类实体 | 识别依据 |
|---|---|---|---|---|---|
| 54 | 电子商城 | 22 应用系统 | marketing_system | 应用 | 模型 id 在 `application_model_ids` 里。它的类别不是 application，是靠模型 id 命中的 |
| 59 | jm-poc | 19 K8s 集群 | k8s | 资源 | 既不是服务也不是应用，归为资源，`resource_type` 取类别 `k8s` |
| 60 | 电子商城数据库01 | 5 数据库服务器 | database | 资源 | 同上，`resource_type` 取类别 `database` |

来源：实测 12-28。另有两点：

- 模型 22“应用系统”下共有 6 台设备。54 号之外还有 5 台演示应用，它们不在 `include_device_ids` 里，没有同步。
- 全库 59 台设备里，没有一台的类别或模型命中服务条件，所以 CMDB 当前不产生服务实体。
- `include_device_ids` 已决定扩大为 54、59、60 加上 55 到 58，见第 10 节 D1。本文其余各节仍按参考工程现在的 3 台描述。

## 3. CMDB 有哪些数据和字段

### 3.1 读取数据的接口

observe.io 上 CMDB 共 250 个接口。与同步有关的读取接口如下（接口清单）：

| 接口 | 用途 | 分页和过滤参数 | 参考工程是否使用 |
|---|---|---|---|
| `GET /api/v1/devices` | 设备列表 | `page`、`size`，默认每页 20；可按类别、标签、关键词过滤 | 使用。每页 100 条，最多 100 页 |
| `GET /api/v1/device-relations` | 设备关系列表 | `page`、`size`，默认每页 20；可按源设备、目标设备、关系类型、状态过滤 | 使用。每页 100 条 |
| `GET /api/v1/device-models` | 设备模型列表，含每个模型的字段定义 | 实测传 `all=true` 返回全量 | 未使用 |
| `GET /api/v1/common-fields` | 通用字段清单，对所有设备模型生效 | 无 | 未使用 |
| `GET /api/v1/common-fields/merged?model_id=` | 某个模型合并后的字段定义，即通用字段加模型自己的字段 | 无 | 未使用 |
| `GET /api/v1/relation-types` | 关系类型清单 | 不传 `page` 时返回全量 | 未使用 |
| `GET /api/v1/model-categories/tree` | 模型分类树 | 无 | 未使用 |
| `GET /api/v1/projects/all` | 项目清单 | `page`、`page_size` | 未使用 |
| `GET /api/v1/topology/global`、`/api/v1/topology` | 全局拓扑；以某台设备为根的拓扑 | 前者 `limit` 默认 500；后者 `root_id` 必填，`depth` 最大 5 | 未使用 |
| `GET /api/v1/devices/{id}/relations`、`upstream`、`downstream` | 单台设备的全部关系、上游依赖、下游影响 | `depth`、`relation_types` | 未使用 |
| `GET /api/v1/field-history`、`/api/v1/devices/{id}/field-history` | 字段值的变更历史 | `page`、`size`；可按设备、字段名、操作、来源、时间过滤 | 未使用 |

两点说明：

- `/api/v1/device-models` 的列表和详情两个接口在 observe.io 的接口清单里没有登记，但实测可以调用。
- v2.6.2 有而 observe.io 没有的相关接口是 `/api/v1/business-view/*`，即业务、应用、资产三层视图。

参考工程读取设备时，从响应的 `data.list`、`data.items`、`data.devices`、`data` 这几个路径里找列表，从 `data.total`、`pagination.total`、`total` 里找总数；读取关系时多一个 `data.relations` 路径（代码，`base.py:30`、`cmdb.py:37-38`）。实测设备列表的返回里，`data` 下是 `devices`、`total`、`page`、`size`；关系列表的返回里，`data` 下是 `relations`、`total`、`page`、`size`。

分页有两个保护（`base.py:42-51`）：某一页的内容与之前某一页完全相同，说明接口没有翻页，报错终止；读取的页数超过 100，同样报错终止。

### 3.2 设备记录的字段

设备记录由三部分组成：根字段、自定义字段的值 `field_values`、标签 `tags`。

根字段（接口清单，实测 12-28 核对）：

| 字段 | 类型 | 含义 | 59 台设备中的出现情况 | 参考工程怎么用 |
|---|---|---|---|---|
| `id` | integer | 设备的数字 id | 都有 | 判断设备是否在同步范围内；转成字符串写入实体的 `cmdb_id` |
| `cmdb_id` | string | CMDB 的业务编号，如 `CMDB-CI-0000000054` | 都有 | 不使用，见 4.4 第 1 点 |
| `name` | string | 设备名称 | 都有 | 写入实体的 `display_name` |
| `model_id`、`model_name` | integer、string | 所属设备模型的 id 和名称 | 都有 | `model_id` 用来判断设备是应用还是服务；`model_name` 不使用 |
| `model_category` | string | 设备类别，如 database、k8s | 都有 | 用来判断设备是服务还是应用；资源实体写入 `resource_type` |
| `status` | string | 设备状态。实测 59 台全部是 `online` | 都有 | 写入实体的 `status`，缺失时写 `unknown` |
| `field_values` | object | 自定义字段的值 | 都有 | 按 4.1 的映射取值 |
| `tags`、`primary_tag` | 数组 | 标签列表和主标签 | `tags` 57 台有值，`primary_tag` 18 台有值 | 不使用 |
| `field_authority` | object | 每个字段是人工维护还是 Agent 采集 | 实测 59 台都没有这个字段 | 不使用 |
| `created_at`、`updated_at` | string | 创建时间和更新时间 | 都有 | 不使用 |
| `can_edit`、`can_delete` | boolean | 当前用户对这台设备的行内权限 | 都有 | 不使用 |

### 3.3 每台设备有哪些字段

一台设备的可用字段由两部分组成：2 个通用字段，加上它所属设备模型的字段。

通用字段对所有设备模型生效，只有下面两个（实测 12-28）：

| 字段 | 显示名称 | 类型 |
|---|---|---|
| `department` | 部门 | select，选项来自部门选项表 |
| `owner` | 负责人 | text |

CMDB 共有 62 个设备模型。每个模型用自己的 `fields` 定义一组字段。字段定义包含：字段名 `name`、显示名称 `label`、类型 `type`（text、number、date、select、textarea 等）、是否必填 `required`、是否唯一 `unique`、维护方式 `authority`（manual 人工维护、auto Agent 采集）、默认值、分组、校验规则等。

与电子商城相关的 5 个模型（实测 12-28）：

| 模型 | 名称 | 编码 | 类别 | 模型自己的字段 |
|---|---|---|---|---|
| 22 | 应用系统 | `biz_application` | marketing_system | `app_name`、`app_code`、`app_type`、`business`、`importance`、`develop_team`、`version`、`git_repo`、`start_time` |
| 23 | 业务线 | `marketing_biz` | marketing | `app_code`、`business`、`importance` |
| 19 | K8s 集群 | `k8s_cluster` | k8s | `cluster_name`、`cluster_id`、`k8s_version`、`platform_type`、`api_endpoint`、`region`、`environment`、`node_count`、`pod_count`、`last_seen_at`、`agent_id`、`source_type`、`source_id` |
| 5 | 数据库服务器 | `database_server` | database | `hostname`、`db_type`、`version`、`port`、`charset`、`data_path`、`ip_address`、`environment`、`criticality`、`notes` 等 21 个 |
| 20 | 中间件 | `middleware` | middleware | `service_name`、`middleware_type`、`version`、`port`、`ip_address`、`environment` 等 19 个 |

模型的编码标识了模型的种类，例如应用系统的编码是 `biz_application`。

字段随模型不同，带来两个后果（实测 12-28）：

- **同一个含义的字段，不同模型用了不同的键名。** IP 地址在虚拟机、物理服务器、交换机、数据库服务器、中间件等模型里叫 `ip_address`，有值的共 11 台；在华为云的 6 种模型里叫 `IP`，有值的共 24 台。
- **参考工程映射表里的 8 个字段，不是每个模型都有。** `owner`、`department` 是通用字段，所有模型都有。`version` 在应用系统、数据库服务器、中间件等模型里有，K8s 集群里没有。`hostname`、`ip_address` 只在服务器、数据库服务器、中间件等模型里有，应用系统没有这两个字段。

模型分类树（实测 12-28）有 18 个顶层分类，其中 4 个带子分类，子分类共 5 个。与电子商城相关的层级是：`marketing`（营销业务）下有 `mall`（电子商城）和 `marketing_system`（应用系统）两个子分类。

参考工程没有读取设备模型和通用字段，而是用一张固定的 8 项映射表取值，见 4.1。

### 3.4 设备关系

关系类型共 12 种（实测 12-28）：

| 编码 | 名称 | 是否启用 | CMDB 里的说明 | 112 条关系中的数量 | 参考工程是否映射 |
|---|---|---|---|---|---|
| `contains` | 包含 | 是 | 组成关系，一个设备是另一个设备的组成部分 | 1 | 是 |
| `runs_on` | 运行于 | 是 | 运行依赖，一个设备在另一个设备上运行 | 13 | 是 |
| `connects_to` | 连接 | 是 | 网络连接 | 12 | 否 |
| `depends_on` | 依赖 | 是 | 服务依赖 | 19 | 是 |
| `owns` | 归属 | 否 | 一个设备属于另一个设备或组织 | 0 | 否 |
| `backup_of` | 备份 | 是 | 一个设备是另一个设备的备份 | 2 | 否 |
| `replicated_to` | 复制 | 是 | 数据复制 | 0 | 否 |
| `supports` | 支撑 | 是 | 一个设备为另一个设备提供支撑服务 | 51 | 否 |
| `belongs_to` | 隶属 | 是 | 子资源归属于父资源 | 14 | 是 |
| `calls` | 调用 | 是 | 服务调用服务，应用层拓扑的主关系 | 0 | 否 |
| `mounts` | 挂载 | 是 | 服务器或实例挂载存储资源 | 0 | 否 |
| `uses_fabric` | 使用存储网络 | 是 | 光纤通道关系 | 0 | 否 |

参考工程映射了其中 4 种，另外 8 种没有映射。没有映射的 8 种里，当前有数据的是 `connects_to`、`backup_of`、`supports` 三种，共 65 条，都不涉及电子商城的设备。

关系记录的字段（接口清单，实测 12-28 核对）：

| 字段 | 类型 | 含义 | 112 条关系中的出现情况 | 参考工程怎么用 |
|---|---|---|---|---|
| `id` | integer | 关系的数字 id | 都有 | 不使用 |
| `source_device_id`、`target_device_id` | integer | 起点设备、终点设备 | 都有 | 用来找到两端对应的实体 |
| `source_device`、`target_device` | object | 两端设备的完整记录 | 都有 | 不使用 |
| `relation_type` | string | 关系类型 | 都有 | 经映射表换成 UModel 的关系类型 |
| `status` | string | 关系状态。实测 112 条全部是 `active` | 都有 | 不使用，见第 10 节 D2 |
| `attributes` | object | 关系的附加属性 | 实测 112 条都没有这个字段 | 不使用，见第 10 节 D2 |
| `description`、`created_by`、`cmdb_id`、`created_at`、`updated_at` | — | 关系的说明、创建人、编号、时间 | 都有 | 不使用 |
| `source_access`、`target_access` | — | 两端的访问权限 | 都没有这个字段 | 不使用 |

### 3.5 同步范围内三台设备的字段值

来源：实测 12-28。

| 设备 | 根字段 | `field_values` | 标签 |
|---|---|---|---|
| 54 电子商城 | 数字 id 54；业务编号 `CMDB-CI-0000000054`；模型 22 应用系统；类别 marketing_system；状态 online | `app_name` 电子商城、`app_code` mall、`app_type` web、`business` 营销业务、`importance` a、`develop_team` 空字符串、`version` v1.0 | 业务应用 |
| 59 jm-poc | 59；`CMDB-CI-0000000059`；模型 19 K8s 集群；k8s；online | `cluster_name` jm-poc、`environment` production、`k8s_version` v1.33.6+rke2r1、`node_count` 4、`platform_type` kubernetes | 容器平台 |
| 60 电子商城数据库01 | 60；`CMDB-CI-0000000060`；模型 5 数据库服务器；database；online | `hostname` mall-mysql、`db_type` mysql、`version` 8.0.46、`port` 3306、`charset` utf8mb4、`data_path` /var/lib/mysql、`environment` production、`criticality` a、`owner` 李四、`department` 技术部 | 生产环境、关系型数据库、电商业务 |

三台设备有四点要注意：

- 54 号没有填 `owner`、`department`，这两个通用字段存在但没有值。59 号只有 5 个字段有值。
- 59、60 号自带环境字段，值是 `production`。参考工程写入实体的 `environment` 固定取 `platform.environment`，值是 `prod`。两者不是一套写法。
- 54 号有 `app_code`（mall）和 `business`（营销业务），参考工程没有取用。
- 设备的标签（如“电商业务”“生产环境”）参考工程没有取用。

## 4. 字段对应关系：CMDB 到 UModel

### 4.1 设备字段到实体字段

来源：`config.toml:51-60` 的字段映射和 `cmdb.py:21-33` 的处理代码。“字段来自哪里”一列是实测 12-28 的结果。

| UModel 字段 | 写入哪些实体 | 含义 | CMDB 取值路径 | 字段来自哪里 | 转换与缺省规则 |
|---|---|---|---|---|---|
| `cmdb_id` | 应用、服务、资源 | 设备的数字 id | `id` | 根字段 | 转成字符串 |
| `display_name` | 应用、服务、资源 | 设备名称 | `name` | 根字段 | 缺失时用数字 id |
| `status` | 应用、服务、资源 | 设备状态 | `status` | 根字段，不走映射表 | 转成字符串；缺失时写 `unknown` |
| `owner` | 应用、服务、资源 | 负责人 | `field_values.owner` | 通用字段 | 值为空时不写这个字段 |
| `department` | 应用、服务、资源 | 负责部门 | `field_values.department` | 通用字段 | 值为空时不写这个字段 |
| `version` | 应用、服务、资源 | 版本 | `field_values.version` | 模型字段。应用系统、数据库服务器、中间件等模型有，K8s 集群没有 | 值为空时不写这个字段 |
| `hostname` | 资源。模型只在资源里声明了它 | 主机名 | `field_values.hostname` | 模型字段。服务器、数据库服务器等模型有，应用系统没有 | 值为空时不写这个字段 |
| `ip_address` | 资源。模型只在资源里声明了它 | IP 地址 | `field_values.ip_address` | 模型字段。服务器、数据库服务器、交换机等模型用这个键名，华为云的模型用 `IP` | 值为空时不写这个字段 |
| `resource_type` | 资源 | 设备类别 | `model_category` | 根字段 | 只有归为资源的设备写入 |
| `service_key` | 服务 | 服务名 | `field_values.service_name` | 模型字段。只有中间件模型定义了它 | 缺失时用设备名称，再经 `identity.aliases` 归一 |
| `identity_status` | 服务 | 身份状态 | 程序生成 | | CMDB 产生的服务固定写 `verified` |

设备的模型 id 只用于判断它归属哪类实体，不写入实体。

上表“值为空时不写这个字段”是参考工程现在的规则。已决定改为写入空字符串，并且只写模型为这类实体声明的字段，见第 10 节 D6、D7。

### 4.2 程序生成的字段

| 字段 | 取值 | 规则 |
|---|---|---|
| `id`、`__entity_id__` | 32 位小写十六进制 | UUIDv5，见 5.2 |
| `environment` | `prod` | `platform.environment` |
| `source` | `cmdb` | 写入方的源名称 |
| `observed_sources` | `["cmdb"]` | 本次观测到该实体的源，合并时取并集 |
| `__domain__`、`__entity_type__`、`__category__`、`__method__` | 见模型设计文档 8.2 | uModel 的协议字段 |
| `__first_observed_time__`、`__last_observed_time__` | 本次同步时间 | 合并时分别取最早和最晚 |
| `__keep_alive_seconds__` | `86400` | `sources.cmdb.keep_alive_seconds` |

上表的 `source`、`observed_sources` 和两个观测时间、保活时间，在参考工程里还会被合并步骤改写，见第 6 节。新产品里它们的取值规则见 [同步引擎](sync-engine.md) 4.4。

### 4.3 设备关系到 UModel 关系

来源：`cmdb.py:35-53`、`semantics.py:107-122`。

| UModel 关系上的字段 | 取值 | 规则 |
|---|---|---|
| `__src_entity_id__`、`__dest_entity_id__` | 两端设备的实体 ID | 用关系的 `source_device_id`、`target_device_id` 在本次同步的设备里查找 |
| `__relation_type__` | 映射后的关系类型 | 见 5.4 |
| `evidence_url` | `http://cmdb.observe.io/devices/<起点设备的数字 id>` | 指向 CMDB 前端的设备详情页。2026-12-28 查看 CMDB 前端脚本，确认有 `/devices/:id` 这个路由 |
| `source`、`environment` | `cmdb`、`prod` | |
| 协议字段 | 同实体 | `__category__` 固定为 `entity_link`，另有两端实体的 domain 和类型 |

### 4.4 当前对应关系里要知道的五点

1. **`cmdb_id` 存的是设备的数字 id，不是 CMDB 的业务编号。** CMDB 的设备自带一个业务编号字段 `cmdb_id`，例如 `CMDB-CI-0000000054`。参考工程写入实体时，用数字 id 的字符串覆盖了它（`cmdb.py:25`）。UModel 模型里的 `cmdb_id` 字段因此表示数字 id，后续子系统要用 CMDB 的 id 做关联时，按数字 id 对应。
2. **hostname 和 ip_address 会写进模型没有声明它们的服务实体。** 映射表对所有纳入的设备生效，代码会把映射到的全部字段写进实体。会受影响的是有 `ip_address` 字段、又被识别为服务的设备，例如中间件模型同时定义了 `service_name` 和 `ip_address`。目前没有这样的设备。见第 10 节 D7。
3. **映射表是固定的 8 项，不随设备模型变化。** 后果有两个：键名叫 `IP` 的 24 台设备取不到 IP 地址；应用设备的 `app_code`、`business` 没有取用。见第 10 节 D3、D8。
4. **关系的 `status` 和 `attributes` 没有带入 uModel。** 实测 112 条关系的状态全部是 `active`，都没有 `attributes`。见第 10 节 D2。
5. **设备自带的环境字段没有取用。** 59、60 号设备的 `environment` 是 `production`，实体上的 `environment` 却固定写 `prod`。见第 10 节 D8。

## 5. 设备和关系怎么对应到 UModel 模型

### 5.1 设备归属哪类实体

先做范围过滤：设备的数字 id 不在 `include_device_ids` 里，直接跳过，不产生实体，也不记提示。设备记录没有 id 时，整次同步报错。

然后对每台设备按下面的顺序判断，命中即止（`cmdb.py:26-33`）：

| 顺序 | 条件 | 归为 | 实体的业务键 |
|---|---|---|---|
| 1 | 类别在 `service_type_values` 里，或模型 id 在 `service_model_ids` 里 | 服务 `aiops.service` | `service_key` |
| 2 | 类别在 `application_type_values` 里，或模型 id 在 `application_model_ids` 里 | 应用 `aiops.application` | `cmdb:<设备数字 id>` |
| 3 | 以上都不命中 | 资源 `aiops.resource` | `cmdb:<设备数字 id>` |

`application_type_values` 的默认值只有 `application`，配置文件里没有设置这一项。

### 5.2 实体 ID

按 [UModel 模型设计](umodel-model.md) 第 7 节的 UUIDv5 规则生成。同一个数字 id 的设备，归为应用或资源时业务键都是 `cmdb:<数字 id>`，但实体类型不同，算出的 ID 也不同。

### 5.3 服务设备的身份

CMDB 产生的服务，`service_key` 取 `field_values.service_name` 再经 `identity.aliases` 归一，`identity_status` 写 `verified`。其他子系统观测到的服务，只要业务键相同，算出的实体 ID 就相同，是同一个实体。这是 CMDB 作为主数据把各子系统的服务对齐到一起的方式。新产品的做法是 CMDB 提供的字段直接取 CMDB 的值，见 [同步引擎](sync-engine.md) 4.2；参考工程靠合并时的保护规则，见第 6 节。

当前 observe.io 的 CMDB 里没有服务设备，这条路径没有被真实数据验证过。

### 5.4 关系类型的映射和合法组合

关系类型映射（`config.toml:62-66`）：CMDB 的 `contains`、`runs_on`、`depends_on`、`belongs_to` 四种关系类型，分别映射为 UModel 的同名关系类型。合法的端点组合写死在代码里（`cmdb.py:48-49`）：

| CMDB 关系类型 | UModel 关系类型 | 合法的起点 → 终点 | 对应的模型元素 |
|---|---|---|---|
| contains | contains | 应用 → 服务 | `aiops.application_contains_service` |
| runs_on | runs_on | 应用 → 资源 | `aiops.application_runs_on_resource` |
| runs_on | runs_on | 服务 → 资源 | `aiops.service_runs_on_resource` |
| runs_on | runs_on | 资源 → 资源 | `aiops.resource_runs_on_resource` |
| depends_on | depends_on | 服务 → 服务 | `aiops.service_depends_on_service` |
| belongs_to | belongs_to | 资源 → 应用 | `aiops.resource_belongs_to_application` |

模型的 9 种关系里，CMDB 能产生上面 6 种。另外 3 种不由 CMDB 产生：`calls` 来自 Jaeger，`has_dataset` 来自日志、指标、Trace，`affects` 来自夜莺。CMDB 自己也定义了 `calls` 关系类型，参考工程没有把它映射到 `calls`，当前 CMDB 里也没有这种关系的数据。

### 5.5 关系被跳过的三种情况

| 情况 | 处理 | 是否记提示 |
|---|---|---|
| 关系的两个端点都不在同步范围内 | 跳过 | 否 |
| 只有一端在范围内，或关系类型不在映射表里 | 跳过 | 是，提示为 `CMDB relation skipped: unmapped type or endpoint outside selected project` |
| 两端都在范围内、类型已映射，但端点组合不在 5.4 的表里 | 跳过 | 是，提示为 `CMDB relation skipped: endpoint types do not match domain model` |

实测（12-23、12-28）：涉及 54、59、60 的关系共 8 条，3 条写入，5 条跳过。

| 关系 id | 关系类型 | 起点 → 终点 | 参考工程的处理 |
|---|---|---|---|
| 119 | belongs_to | 60 电子商城数据库01 → 54 电子商城 | 写入：资源 belongs_to 应用 |
| 118 | runs_on | 60 电子商城数据库01 → 59 jm-poc | 写入：资源 runs_on 资源 |
| 115 | runs_on | 54 电子商城 → 59 jm-poc | 写入：应用 runs_on 资源 |
| 117 | belongs_to | 54 电子商城 → 53 后市场 | 跳过：53 不在同步范围内 |
| 113 | runs_on | 59 jm-poc → 58 softc-yk-004 | 跳过：58 不在同步范围内 |
| 112 | runs_on | 59 jm-poc → 57 softc-yk-003 | 跳过：57 不在同步范围内 |
| 111 | runs_on | 59 jm-poc → 56 softc-yk-002 | 跳过：56 不在同步范围内 |
| 110 | runs_on | 59 jm-poc → 55 softc-yk-001 | 跳过：55 不在同步范围内 |

被跳过的 5 条分两类：

- **K8s 集群运行在 4 台虚拟机上。** 55 到 58 号是虚拟机，类别 server，是集群 jm-poc 的 4 个节点。如果把它们加入同步范围，会归为资源，“资源 runs_on 资源”是合法组合。
- **应用归属业务线。** 54 号应用隶属 53 号“后市场”，它是业务线模型。UModel 模型里没有业务线这类实体。

见第 10 节 D1。

### 5.6 不来自 CMDB 关系数据的一类关系

“应用包含服务”的 `contains` 关系在 observe.io 上有 10 条，它们不是从 CMDB 的关系数据产生的。任何子系统发现一个服务名在 `identity.service_keys` 里时，程序会自动建立“应用 → 服务”的 contains 关系，并标上 `evidence_kind: configured_application_membership`（`semantics.py:100-104`）。这是按配置推导的关系，属于服务身份的配置。

CMDB 的关系数据在应用的一跳里只产生了 2 条：runs_on 1 条、belongs_to 1 条（2026-12-28 线上实测，见模型设计文档第 9 节）。

## 6. 字段的归属和覆盖规则

本节描述参考工程的做法。新产品不再有合并这一步，也没有保护字段：每个字段由哪个子系统提供，在合成时直接规定，见 [同步引擎](sync-engine.md) 4.1、4.2。下面 6.3 的三个缺口在新结构里都不存在。

### 6.1 CMDB 写入的字段

CMDB 是应用、服务、资源三类实体属性的主数据来源。它写入的业务字段是：`cmdb_id`、`display_name`、`status`、`owner`、`department`、`version`、`hostname`、`ip_address`。资源实体另有 `resource_type`，服务实体另有 `service_key`、`identity_status`。

资源实体只有 CMDB 写入。应用和服务实体还有其他子系统写入的观测字段：服务的 `service_name_log`、`service_name_metric`、`service_name_trace`、`service_name_alert`。

### 6.2 保护规则

合并同一个实体时（`state.py:59-77`），如果本地缓存里上一次的值来自 CMDB，而本次写入来自其他子系统，下面 8 个字段保持 CMDB 的值不被覆盖（`state.py:69-71`）：`source`、`cmdb_id`、`owner`、`status`、`department`、`version`、`display_name`、`identity_status`。

不受保护、每次都刷新的字段：`__first_observed_time__` 取最早，`__last_observed_time__` 取最晚，`observed_sources` 取并集，`__keep_alive_seconds__` 取最后写入的源的值。

合并只在本地缓存里已有同一个实体时发生，缓存要在一次写入 uModel 成功之后才更新。

### 6.3 规则的三个缺口

1. **保护清单是写死的 8 个字段，没有包含 `resource_type`、`hostname`、`ip_address`。** 这三个字段目前没有被覆盖，是因为其他子系统不写它们，不是因为规则保护了它们。
2. **CMDB 里清空的字段，uModel 里会留着旧值。** 字段值为空时代码不写这个键，合并时旧值就被保留下来。例如把 60 号设备的负责人清空，uModel 里仍然是“李四”。见第 10 节 D6。
3. **保护只对实体生效，对关系不生效。** 关系上的 `source` 会被最后写入的子系统覆盖。线上那 10 条 contains 关系的 `source` 是 `trace`，就是这个原因。

## 7. 数据怎么更新到 UModel

本节描述参考工程的做法：每个子系统各跑一轮，转换后与本地缓存合并，再写入 uModel。新产品改为原始数据入库、全部按实体合成后一次写入，见 [同步引擎](sync-engine.md)；CMDB 自己的流程见 [CMDB 工程化](cmdb-engineering.md) 第 4 节。7.2 里的接口、请求格式和 Update 的写入方式不变；幂等键的组成和写入失败后的处理见同步引擎第 5 节。

### 7.1 一次同步的步骤

来源：`pipeline.py:15-35`、`state.py`、`umodel.py:41-53`。

| 步骤 | 做什么 | 失败时 |
|---|---|---|
| 1 | 获取本地状态库的文件锁，保证同一时间只有一个同步进程 | 另一个进程持有锁，报错退出 |
| 2 | 检查本地有没有上次没写完的数据。有就先重放：写入 uModel，成功后清除 | 写入失败则报错，数据保留到下次 |
| 3 | 登录 CMDB，分页读取全部设备 | 报错，本次不产生任何写入 |
| 4 | 逐台判断范围和归属，组装实体记录 | 设备没有 id 时报错 |
| 5 | 分页读取全部设备关系，映射类型、检查端点，组装关系记录 | 被跳过的关系记入提示，不中断 |
| 6 | 校验快照：每条关系的两个端点都必须在本次的实体里 | 校验失败则报错 |
| 7 | 与本地缓存合并：应用保护规则，合并时间和来源 | |
| 8 | 写入 uModel：先写实体，再写关系 | 见 7.2 |
| 9 | 全部成功后更新本地缓存和游标 | |

步骤 2 重放的正好是本次要同步的源时，不再采集，直接返回重放的结果。

### 7.2 写入 uModel

- 实体写入 `POST /api/v1/entitystore/ymall/entities:write`，关系写入 `POST /api/v1/entitystore/ymall/relations:write`。
- 请求体是 `{"entities" 或 "relations": [记录…], "partial_success": false, "idempotency_key": "<摘要>"}`，每批最多 100 条。
- 每批的幂等键由工作空间、源名称、同步时间、记录类型、批次序号和这批内容算出。
- uModel 返回的失败数不为 0，或接受数不等于这批的条数，或任何一条的结果不是成功，都算这批失败。失败后数据保留，下次先重放。
- 每条记录的写入方式都是 Update：uModel 里没有就创建，有就整体替换，只保留首次观测时间。所以每次写入都带全字段。

### 7.3 同步方式和频率

| 项 | 值 | 说明 |
|---|---|---|
| 同步方式 | 全量 | CMDB 适配器每次读取全部设备，不按游标做增量，游标只记录上次成功时间 |
| 间隔 | 300 秒 | `sources.cmdb.interval_seconds`，守护进程模式下生效；命令行 `sync` 是单次执行 |
| 保活时间 | 86400 秒 | `sources.cmdb.keep_alive_seconds` |
| 执行顺序 | CMDB 排第一 | 五个子系统按 cmdb、log、metric、trace、alert 的顺序同步 |

## 8. CMDB 里的变更怎么处理

| CMDB 里的变更 | 当前行为 | uModel 里的结果 |
|---|---|---|
| 新增一台范围内的设备 | 下次同步产生实体 | 新建 |
| 修改字段值 | 整体替换 | 更新为新值 |
| 修改设备名称 | `display_name` 跟着变 | 更新 |
| 清空某个字段 | 值为空时不写这个键 | 保留旧值 |
| 删除一台设备 | 不再读到它，也不做任何处理 | 实体和它的关系都保留，最近观测时间不再刷新 |
| 删除一条关系 | 同上 | 关系保留 |
| 改了设备的模型，导致归属的实体类型变化 | 按新类型生成新的实体 ID | 新建一个实体，旧实体和它的关系保留 |
| 设备移出 `include_device_ids` | 不再同步 | 同删除设备 |
| 修改关系的 `status` | 不读取这个字段 | 没有变化 |

当前没有任何显式的过期或删除操作。保活到期的记录不会被 uModel 自动清理，只有带时间范围的查询才会把它们过滤掉，见模型设计文档 8.4。

上表是参考工程的行为。新产品有三处不同：清空字段改为写空字符串（D6）；归属的实体类型变化时记一条提示（D5）；删除的设备、删除的关系、移出同步范围的设备，除了在 uModel 里保留，还会在同步结果里报告为消失的记录。其余行为相同。

CMDB 自己提供了字段值的变更历史和关系的 `status`，可以用来发现上面的变更，参考工程没有使用。

## 9. 实测记录

2026-12-28 对 observe.io 的 CMDB 做了只读采集。全部是 GET 请求，用的是参考工程 `.env` 里配置的 CMDB 账号。

| 项 | 结果 |
|---|---|
| CMDB 版本 | 早于 v2.6.2。共 250 个接口，是 v2.6.2 的 349 个接口的子集。软件版本号没有查到 |
| 设备模型 | 62 个，其中有设备的是 22 个 |
| 通用字段 | 2 个：`department`、`owner` |
| 设备 | 59 台，状态全部 `online`，分属 15 个类别 |
| 关系类型 | 12 种，其中 `owns` 已停用 |
| 关系 | 112 条，状态全部 `active`，都没有 `attributes` |
| `project_id` 参数 | 不起过滤作用 |
| 同步范围内的设备 | 54、59、60 |
| 涉及这些设备的关系 | 8 条：3 条写入，5 条因另一端不在范围内跳过 |
| 服务类设备 | 0 台 |

采集脚本放在 `/tmp/cmdb-probe/`，是 `probe.py` 和 `probe2.py`。它们复用参考工程的配置和登录方式，输出经过聚合，不含 token、密码和 IP 的值。这个目录会被系统清理，需要长期保留时应放进项目。

## 10. 已确认的决定

2026-12-28 确认下面八项，它们对新产品的 CMDB 同步生效。本文第 2 到 8 节描述的是参考工程的现状，这些决定带来的流程和变量变化见 [CMDB 工程化](cmdb-engineering.md)。

| 编号 | 事项 | 决定 | 依据 |
|---|---|---|---|
| D1 | 5 条被跳过的关系 | 把 55 到 58 号 4 台虚拟机加入同步范围。业务线不同步 | 4 条关系是 K8s 集群运行在它的 4 个节点上，加入后可以写入。UModel 模型里没有业务线这类实体 |
| D2 | 关系的 `status` 和 `attributes` 是否带入 uModel | 暂不带入 | 实测状态全部 `active`、没有 `attributes`，当前没有需要区分的数据 |
| D3 | 字段映射是否按设备模型区分 | 在第 3 步定方案，见 [CMDB 工程化](cmdb-engineering.md) 第 9 节 | 设备的字段按模型不同，固定映射取不到键名叫 `IP` 的字段 |
| D4 | `project_id` 参数 | 删除 | 实测不起过滤作用 |
| D5 | 设备的归属类型变化后，旧实体和旧关系留在 uModel 里 | 不做过期，在同步结果里给出提示 | 与 00 文档 Q9“不做过期”一致 |
| D6 | CMDB 里清空的字段，uModel 里留着旧值 | 写入空字符串覆盖 | CMDB 是主数据，以它为准 |
| D7 | hostname、ip_address 写进了模型没有声明它们的实体 | 不写入。模型没有声明的字段不写 | 实体只带模型定义的字段 |
| D8 | CMDB 里有而参考工程没有取用的字段 | 给应用实体加 `app_code`，创建应用实体时必填。2026-12-28 确认，已在线上模型执行，见 [CMDB 工程化](cmdb-engineering.md) 第 9 节 E2 | `app_code` 的值 mall 与指标、日志里使用的应用标识相同，可以作为关联的纽带；取用它需要在模型里加字段 |
| D9 | 设备归为应用还是服务，参考工程按设备模型和类别两张表判定，并用 `service_key_field` 单独指定服务的业务键。2026-12-31 用户确认 | 只按设备模型判定，去掉类别；服务的业务键改为字段映射里 `service_key` 的候选路径，取不到就报错 | 按当前数据类别的规则一台设备都没命中，两张表加优先级让用户不知道该改哪里；见 [CMDB 工程化](cmdb-engineering.md) 5.4 |

D1 生效后的结果（2026-12-28 用实测数据试算）：同步范围 7 台设备，应用 1 台、资源 6 台。涉及的关系仍是 8 条，写入 7 条，跳过 1 条，即应用 54 归属业务线“后市场”。新增的 4 台虚拟机归为资源，`resource_type` 是 server，带有 hostname 和 ip_address 的值。

**同步结构**　2026-12-28 另外确认了同步的整体结构：各子系统把原始数据存入本地 SQLite，全部按实体类型合成一份完整数据后写入 uModel。用户配置分两份，采集配置定哪些原始数据进入转换，映射配置定字段怎么对应，转换层只执行这两份配置。整体流程见 [同步引擎](sync-engine.md)，它的六项设计点同日确认，其中 S2 按你的决定改为：启用的子系统必须全部采集成功才合成和写入。对上表的影响：D5 的检测方法改为与上一轮写入的数据比对；D6、D7 在转换阶段执行；D8 已执行；合并与保护字段不再需要，cmdb-engineering.md 的 E4 作废。测试写入在专用工作空间 `ymall-test` 里做，2026-12-28 创建，见 [UModel 模型设计](umodel-model.md) 第 10 节。
