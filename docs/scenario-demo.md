# ymall 语义关联平台：四个场景 Demo

这组 Demo 使用合成对象、调用关系、慢 SQL 和指标，演示如何消费 Umodel 对象图。第三个场景将 yshop-mall 视为 ymall 应用中的服务。样例时间窗口为 2026-11-30 10:00—10:05，Asia/Shanghai。

已生成的样例在 examples/scenarios/，可直接查看结果，也可以重新运行：

    python3 -m ymall_aiops scenario-demo

输出写入 data/scenario-demo/。默认离线执行：先通过本地 Umodel 契约接收端注册模型和对象，再由 Python 层执行图遍历、影响面分析和候选排序。没有向真实数据源或 Umodel 写入数据。

## 1. 查询 ymall 应用拓扑

输入：应用 ymall，环境 prod。

    python3 -m ymall_aiops scenario-demo --scenario topology

查询应用成员，再扩展成员的调用、资源依赖和运行关系。完整返回 14 个对象、37 条关系：1 个应用、10 个服务、3 个资源。

以下是业务调用与资源依赖的简化视图；完整 JSON 同时包含应用成员、运行集群和健康检查关系。

```mermaid
flowchart LR
  H[yshop-h5] --> G[yshop-gateway]
  A[yshop-admin] --> G
  G --> M[yshop-mall]
  G --> AUTH[yshop-auth]
  WX[yshop-weixin] --> M
  JOB[yshop-xxljob] --> M
  M --> UPMS[yshop-upms]
  M --> DB[(mall-mysql)]
  M --> REDIS[(mall-redis)]
```

Umodel 查询的第一步是定位应用对象：

    .entity with(domain='aiops', name='aiops.application', query='ymall') | limit 10

获取其一跳关系：

    .topo | graph-call getDirectRelations([(:"aiops@aiops.application" {__entity_id__: 'a97731ea303b544d80bde27d8a423715'})]) | limit 100

后续沿 contains、calls、depends_on、runs_on 逐跳展开，使用 visited 集合处理环。该多跳处理由 Demo 的 Python 层实现；queries.spl 提供 Umodel 的一跳查询模板。

## 2. yshop-monitor 的下游查询

输入：服务 yshop-monitor，方向 outgoing，保留健康检查。

    python3 -m ymall_aiops scenario-demo --scenario downstream

直接目标：

| 下游目标 | 关系 | 调用类别 |
|---|---|---|
| yshop-mall | calls | health_check |
| yshop-gateway | calls | health_check |
| yshop-auth | calls | health_check |
| yshop-gen | calls | health_check |
| yshop-weixin | calls | health_check |
| yshop-upms | calls | health_check |
| yshop-xxljob | calls | health_check |

判定条件：关系的 __src_entity_id__ 等于 monitor ID，再取 __dest_entity_id__。与目标服务进一步关联的资源属于图可达对象，不属于 monitor 的直接调用目标。

Umodel 一跳查询：

    .topo | graph-call getDirectRelations([(:"aiops@aiops.service" {__entity_id__: 'dc7da0b5ad115893a74724bfb4f7b3b3'})]) | limit 100

只看排除健康检查后的依赖：

    python3 -m ymall_aiops scenario-demo --scenario downstream --exclude-health-checks

此样例结果为空。monitor 的七条边表示健康探测，不应据此认为它承载商城业务调用。

## 3. yshop-mall 故障的潜在影响面

输入：故障对象 yshop-mall，排除健康检查，沿业务调用的 incoming 方向展开。

    python3 -m ymall_aiops scenario-demo --scenario impact

| 潜在受影响对象 | 距离 | 依赖路径 |
|---|---|---|
| yshop-gateway | 1 跳 | gateway → mall |
| yshop-weixin | 1 跳 | weixin → mall |
| yshop-xxljob | 1 跳 | xxljob → mall |
| yshop-h5 | 2 跳 | h5 → gateway → mall |
| yshop-admin | 2 跳 | admin → gateway → mall |

例如 H5 下单依赖 gateway，gateway 再调用 mall。mall 故障可能导致网关请求失败或超时，进一步影响 H5 与管理端。

一跳分析取关系的 __dest_entity_id__ 等于 mall ID，返回 __src_entity_id__，再递归查这些调用方的上游。结果中的路径仍按“调用方 → 被调用方”展示。

    .topo | graph-call getDirectRelations([(:"aiops@aiops.service" {__entity_id__: '280b09bdf8cd5f27858736c17dadf5de'})]) | limit 100

health_observers 单独返回 yshop-monitor。mall-mysql、mall-redis 和 yshop-upms 是 mall 使用的下游，不会仅因这条依赖关系而被列为此次服务故障的上游影响面。

这里报告的是潜在退化：实际影响还取决于失败请求、调用是否必需，以及熔断和降级是否成功。一个图路径不能直接证明业务已经中断。

## 4. 根据慢调用筛选根因候选

输入：yshop-mall，窗口 10:00—10:05，慢调用阈值 500 ms，样本 p95 至少为历史基线的 3 倍。

    python3 -m ymall_aiops scenario-demo --scenario root-causes --slow-ms 500 --min-ratio 3

筛选流程：

1. 定位包含慢 mall span 的业务 Trace，排除健康检查。
2. 从该 mall span 向下展开子 span，限定在对象图的下游范围。
3. 排除同 Trace 的上游、兄弟调用以及窗口外数据。
4. 按目标对象聚合样本耗时，与历史基线比较。
5. 结合专属 span 耗时、独立指标异常和发生时间排序。

合成样例包含 5 条下单 Trace。最慢一条：

    gateway                    2400 ms
      mall                     2250 ms
        SQL → mall-mysql       1950 ms
        upms                     80 ms
        redis                    10 ms

upms、redis 调用与 SQL 区间重叠。因此 mall 的专属 span 时间是 2250 - 1950 = 300 ms，不能将并行子调用耗时直接相加后扣减。这里的专属时间是 span 在子区间之外的墙钟时间，并不等同于 CPU 执行时间。

候选结果：

| 优先级 | 对象 | 历史基线 p95 | 当前样本 p95 | 倍数 | 专属样本 p95 | 规则分 |
|---|---|---:|---:|---:|---:|---:|
| 1 | mall-mysql | 100 ms | 1950 ms | 19.5 | 1950 ms | 100 |
| 2 | yshop-mall | 180 ms | 2250 ms | 12.5 | 300 ms | 38.5 |

MySQL 的独立演示指标：磁盘延迟从基线 5 ms 升至 85 ms，异常发生于 09:59:30，先于慢调用。mall 的 CPU 样例正常。因此优先排查数据库查询等待与存储 I/O；mall 也保留为候选，其大部分延迟已由下游 SQL 等待解释。

规则分是可解释的排查优先级：

- 延迟退化：min(40, (当前样本 p95 / 基线 p95 - 1) × 3)。
- 专属时间：min(30, 30 × 专属样本 p95 / 当前样本 p95)。
- 同窗口独立异常证据：20 分。
- 独立异常先于慢调用且位于前置观察窗口：10 分。

100 分不表示 100% 根因概率。这里仅有 5 个 Trace 样本，样本 p95 采用 nearest-rank，不能当作全量线上 p95。

样例额外加入了 3 秒健康检查、无关的 4 秒 auth 调用、窗口外的 9 秒 SQL，回归测试验证它们不会污染候选排序。

## 语义模型如何连接证据

演示包包含 34 个模型元素：现有 30 个基础元素，加上服务依赖资源的关系、MySQL MetricSet 及其 DataLink/StorageLink。

    mall-mysql 资源对象的 id
      → DataLink: aiops.resource_related_to_mysql_metrics
      → aiops.metric.mysql.resource_id
      → StorageLink
      → demo_mysql_disk_latency_ms{resource_id="对象ID"}

demo_mysql_disk_latency_ms 是合成指标，未声称它已在真实 VictoriaMetrics 中采集。所有演示存储地址使用保留的 .invalid 域名。慢调用和指标样例保存在 telemetry.json；source-query-plan.json 展示查询意图和字段映射，未执行这些数据源请求。

生产接入需将 Jaeger SQL span 的 db.instance 等字段映射到 CMDB 数据库 ID，并登记实际数据库指标与基线口径。服务 → 数据库是 depends_on；数据库不作为服务的 runs_on 运行节点。

## 在 Umodel Web UI 展示对象图

需要把合成图写入独立演示空间时执行：

    python3 -m ymall_aiops scenario-demo --apply

该命令向 config.toml 配置的 Umodel 写入专用 ymall-scenario-demo 工作空间，注册演示模型与 14 个对象、37 条关系，并刷新实体与关系的保活时间。数据源地址仍为演示占位符。慢调用和指标样例仍由本地 Python 层读取并分析。

在 Umodel Web UI 选择 ymall-scenario-demo，使用 examples/scenarios/queries.spl 的查询。也可通过命令行查询：

    python3 -m ymall_aiops query --workspace ymall-scenario-demo ".entity with(domain='aiops', name='aiops.application', query='ymall') | limit 10"

本次仅执行离线 Demo 和无持久化的模型校验，未运行 --apply。

## 文件索引

| 文件 | 用途 |
|---|---|
| examples/scenarios/manifest.json | 演示范围、数量和执行说明 |
| examples/scenarios/umodel.json | Umodel 模型注册批次 |
| examples/scenarios/entities.json | CMS 2.0 对象写入样例 |
| examples/scenarios/relations.json | CMS 2.0 关系写入样例 |
| examples/scenarios/telemetry.json | 合成 Trace、指标和基线 |
| examples/scenarios/results.json | 四场景的完整结果 |
| examples/scenarios/queries.spl | 对象 ID 已填好的 Umodel 一跳查询 |
| examples/scenarios/source-query-plan.json | Trace/Metric 查询计划样例 |

2026-11-30 验证：34 个演示模型元素通过现有 Umodel 校验接口；39 项自动测试通过，覆盖图环、上游影响传播、健康检查过滤、并行子 span 区间合并、基线与时间窗口、远端演示空间隔离。
