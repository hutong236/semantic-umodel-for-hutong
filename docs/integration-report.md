# 真实平台只读联调报告

检查日期：2026-11-27，Asia/Shanghai。五源完整检查约 11:49；健康检查分类复核约 11:56。所有请求均为读取数据、登录或无持久化副作用的模型校验。未向远端 Umodel 创建 ymall 空间或写入模型、对象、关系。

## 接入结果

| 平台 | 实际接入方式 | 本地预览结果 |
|---|---|---|
| Umodel | /api/v1/workspaces、/api/v1/umodel/demo/validate | 可读；当前仅 demo 空间；30 个基础模型元素及动态 MetricSet 校验通过 |
| CMDB | Token 登录；/api/v1/devices、/api/v1/device-relations；page/size | 范围内 3 个对象、3 条静态关系 |
| 日志 | Dashboards Basic 认证；/api/console/proxy 转发 field_caps/search | app-log-* 字段可读；最近 24 小时匹配服务标签为空；1 个数据目录 |
| VictoriaMetrics | Basic 认证；/api/v1/series | 7 类 app:* 指标，9 个服务名称；生成 11 个对象和 18 条关系 |
| Jaeger | /api/services、/api/dependencies、/api/traces | 8 个服务名称；7 条采样调用边；主要是 monitor 健康检查 |
| 夜莺 | Token 登录；当前与历史事件 list 接口 | 接口返回成功，当前均为空 |

本地完整预览保存在 data/doctor/，Trace 分类复核保存在 data/trace-check/。这些运行结果默认被 Git 排除，可能包含内部服务名称和关联证据 ID。

## CMDB 范围

目前 CMDB 项目 1 中共有 59 个 CI，配置只选择与本次商城直接对应的三个对象：

| CI ID | 名称 | 语义对象 |
|---|---|---|
| 54 | 电子商城 | aiops.application |
| 59 | jm-poc | aiops.resource，K8s 集群 |
| 60 | 电子商城数据库01 | aiops.resource，数据库 |

实际关系：60 belongs_to 54、60 runs_on 59、54 runs_on 59。范围外的业务线和其他 CI 不写入本项目对象图。与选中对象相邻但不在范围内的 5 条关系在预览中给出提示。

尚未看到对应的 yshop 微服务 CI。配置目录中的服务状态是 mapped，不会伪装为 CMDB verified。后续登记服务 CI 时，设置 service_model_ids、service_key_field，并将新 CI 纳入 include_device_ids；应保留相同 canonical service_key。

## 日志元数据与新鲜度

日志 URL 是 OpenSearch Dashboards。账号认证可用，_cat/indices 返回权限不足；_cat API 不是当前 adapter 的依赖。

已确认 app-log-* 映射包含 app_id、service_name、timestamp、severity、trace_id、span_id 等字段。service_name 是可聚合 keyword，env 为 text 并有 env.keyword。正式配置使用 app_id=mall、env.keyword=prod 和最近 24 小时窗口。

该窗口聚合没有服务标签，adapter 保留字段目录并给出数据新鲜度提示。额外查看历史索引聚合时，可见样本时间为 2026-11-03；该请求还返回 terminated_early=true，因此不能把其 max 时间解释成全量索引的最终更新时间。应检查日志采集链路是否持续写入目标索引。

历史标签中还见到 xxl-job-admin。它与 yshop-xxljob 是否为同一服务需确认后配置别名。

## 指标范围与语义

VMUI 页面对应 API 根地址 vmauth.observe.io。商城指标实际具有 app_id=mall、namespace=shopping、env=prod、service_name 标签。

采集采用以下范围：

    {__name__=~"app:.*",app_id="mall",env="prod",namespace="shopping"}

发现的七类指标：

- app:container_cpu_limit:cores
- app:container_cpu_usage:cores
- app:container_memory_limit:bytes
- app:container_memory_working_set:bytes
- app:container_network_transmit:rate_bytes
- app:container_restarts:total
- app:pod_status:ready

对应服务名称：yshop-monitor、yshop-gateway、yshop-h5、yshop-gen、yshop-weixin、yshop-auth、yshop-mall、yshop-upms、yshop-xxljob。

本部署 /api/v1/metadata 返回 HTTP 400，所以关闭该可选端点。adapter 从 series 获取指标名称和标签，将指标表达为原始 gauge 查询；未定义业务错误率、延迟分位数、SLO，也未自动进行 rate 转换。MetricSet 的 query_mode 校验通过，同时收到实验字段提示。

指标中的 service 标签有时代表 kube-state-metrics 等采集器。当前使用 service_name 关联业务服务，避免混淆监控目标和商城微服务。

## Trace 依赖与健康检查

Jaeger 包含 9 个名称，排除 jaeger 自身后有 8 个商城相关服务。依赖聚合接口返回空列表。fallback 按每服务最多 100 条 Trace，提取跨进程 CHILD_OF 引用，并去除同进程调用、FOLLOWS_FROM 和重复 Trace。

复核得到七条调用边，调用方均为 yshop-monitor，被调用方分别是 mall、xxljob、gateway、auth、gen、weixin、umps。路径证据包含 /actuator/health，当前样本全部标记为 interaction_kind=health_check。

**这些边证明监控健康检查存在，不能证明商城业务依赖完整。** 业务请求可能被最新健康检查样本挤出。后续应启用依赖聚合，或提高采样窗口覆盖和分类规则，在有实际业务流量的窗口复核调用图。

Trace 中的 yshop-umps 与日志、指标中的 yshop-upms 尚未合并。名称近似不足以确认同一对象。

## 验证与部署边界

- 29 项自动测试通过：身份映射、环境隔离、CMDB 属性优先级、分页、故障重放、跨源 Outbox 顺序、HTTP 重试、健康检查分类、本机 HTTP 端到端接入及运行状态检查。
- 合成端到端示例生成 8 个唯一对象、9 条唯一关系，覆盖告警关联与恢复行为。
- 基础模型和真实指标发现生成的动态模型均通过现有 Umodel schema 校验。
- Compose 配置校验通过。Docker daemon 当前未启动，镜像构建及容器运行尚未验证。
- 真实 Umodel 实体/关系写入尚未执行；写入需运行 README 中的 init --apply 和 sync --apply。

现阶段可进入接入部署与数据质量修补：补齐微服务 CI、核对服务别名、恢复近期日志写入、完善业务 Trace 覆盖，然后建设根因分析与告警处理消费端。
