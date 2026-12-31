# uModel 同步平台 · V1 开发基线

**已确认采用 Go + Vue 3 + SQLite。** 这里描述待开发的产品，包含平台接口契约和空库建表基线。当前 HTML 原型离线使用样本，未连接平台 API。文档和测试样本不构成生产实现或线上验收记录。

## 按任务阅读

| 读者要解决的问题 | 文档 | 可以直接使用的内容 |
|---|---|---|
| 产品做什么，哪些暂缓 | [产品概述](../product/00-product-overview.md) · [全局设置](../product/global-settings.md) | G1–G5、S1–S7、D1–D14 与权限 |
| 各模块如何分工，失败如何恢复 | [01 技术架构](01-architecture.md) · [同步引擎](../product/sync-engine.md) | 模块边界、并发、任务状态、重启处理 |
| 如何建库和升级 | [02 数据库设计](02-database.md) · [SQLite DDL](001-init.sql) | 21 张表、外键、索引、触发器及事务边界 |
| 如何开发和联调控制台 | [03 API 接口](03-api.md) · [OpenAPI 契约](openapi.yaml) · [交互原型](../product/prototype/index.html) | 请求与响应、角色、条件更新、幂等与错误处理 |
| 如何推进开发和验收 | [04 分阶段计划](04-roadmap.md) · [任务级清单](../superpowers/plans/2026-12-31-umodel-v1.md) | M0–M6、任务依赖、测试样本、发布条件 |
| 如何兼容 uModel | [模型与协议](../product/umodel-model.md) · [模型适配](../product/model-adaptation.md) · [默认字段来源](../product/subsystem-fields.md) | ID 向量、协议、模型指纹与规则格式 |
| 原型默认配置与契约是否一致 | [09 原型规则与契约对齐](09-contract-alignment.md) · [派生规则清单](../product/derived-rules.md) | 收口记录与复核方式、派生函数、`FieldOwner` 分支、派生关系形状与字段目录 |
| 如何跑离线回归与契约校验 | [05 测试](05-testing-strategy.md) · [测试夹具说明](../../testdata/README.md) | `make contract`、`make fixtures`、`scripts/ci.sh`，三层夹具与独立期望值 |

| 来源 | 业务与样本 | 工程与参数 | Vue 3 页面 |
|---|---|---|---|
| CMDB | [逻辑](../product/cmdb-logic.md) | [工程](../product/cmdb-engineering.md) | [交互](../product/cmdb-ui.md) |
| OpenSearch | [逻辑](../product/log-logic.md) | [工程](../product/log-engineering.md) | [交互](../product/log-ui.md) |
| VictoriaMetrics | [逻辑](../product/metric-logic.md) | [工程](../product/metric-engineering.md) | [交互](../product/metric-ui.md) |
| Jaeger | [逻辑](../product/trace-logic.md) | [工程](../product/trace-engineering.md) | [交互](../product/trace-ui.md) |
| 夜莺 | [逻辑](../product/alert-logic.md) | [工程](../product/alert-engineering.md) | [交互](../product/alert-ui.md) |

## 公共设计与交付

- [决策表](../product/product-decisions.md) · [执行规则](../product/mapping-rule-spec.md) · [版本管理](../product/config-lifecycle.md) · [数据生命周期](../product/data-lifecycle.md)
- [总览](../product/overview-ui.md) · [结果和外部查询](../product/composition-result-ui.md) · [身份与质量](../product/identity-quality.md) · [异常核查](../product/sync-exception-handling.md) · [权限](../product/security-permissions.md)
- [场景验收](../product/acceptance-scenarios.md) · [05 测试](05-testing-strategy.md) · [06 部署](06-deployment.md) · [07 监控](07-observability.md) · [08 容量](08-capacity-design.md)

## 决策边界与实测复核

业务定义以产品文档为准。字段和状态分别由 OpenAPI、DDL 精确定义。下表的处理方式是便于开发评审的建议，除三项技术选型及原有已确认决定外，未追加用户决策。「M0 结论」列记录 2027-01-01 M0 复核的结果；有变动时联动修改关联文档和测试。

| 事项 | 本版默认值 | 复核节点 | M0 结论 |
|---|---|---|---|
| 部署与范围 | 单进程、单活动写入目标，支持多目标隔离；选源试算，正式同步取全部启用来源 | M0 核对是否需要多环境同时调度 | **不做多环境同时调度**。一实例只有一个活动任务，多目标靠隔离与切换实现，切换目标后调度暂停（[架构](01-architecture.md)第 3 节、Q4） |
| G4 一致性 | 采集和校验失败零写入，跨批次采用最终一致性，区分部分写入和未知 | M0 确认是否需要远端原子发布，若需要则调整协议后再开发写入 | **不做远端原子发布**。uModel 无跨批回滚，`partial_success=false` 只覆盖校验阶段；沿用最终一致性，按 `write_state` 区分 `partial` 与 `unknown`，`unknown` 优先且不自动重发（[模型设计](../product/umodel-model.md)第 8.4 节、架构第 4 节） |
| S1 与输入页 | 试算读已有快照，正式运行重新采集并报告差异 | M0 确认预览与写入偏差的接受条件 | **接受**。接受条件：试算所用的快照、配置修订、模型指纹与来源集任一变化即失效、不可确认（F-04）；正式运行以重新采集的结果为准，必须同时报告与上次成功基线和与引用试算的两份差异，差异可见、不静默；离线试算结果不能用于确认 |
| Q4 调度 | 默认 300 秒、整轮重试 0；恢复策略不能重放未知结果 | M0、M5 | **默认 300 秒、最短 60 秒、重试 0、不重放未知结果**。部分写入或未知不自动重发该批，由下一次计划或人工全量写入并报告与上次完整基线的差异；M5 据此实现并验证 |
| MA1 与 M1 | 结构兼容指纹加完整指纹。默认每轮更新非空动态指标，忽略纯指标列表变化 | M3、M4 指标接入前 | 未复核，按复核节点执行 |
| T1/T5、A1/A4、L6 | Trace 采样投影与采集时刻、夜莺事件累积与恢复时间 0，别名未确认不自动合并 | 对应来源接入前，依据各工程文档末节 | 未复核，按复核节点执行 |
| Q14、Q15 | 值班运维查完整图，外部回读最近 24 小时；旧模型缺 app_code，旧 CLI 初始化前须校对，平台不得用旧文件覆盖线上定义 | M2 联调前校对模型，M6 前验证回读 | 未复核，按复核节点执行 |
| 历史与容量 | 运行和审计 90 天、脱敏样例 30 天、备份 30 份。每轮输出按压缩实测容量评审 | M5 核算，M6 验证恢复和留存 | 未复核，按复核节点执行 |

## 本地核验

从项目根目录执行。`make contract` 是契约校验的单一入口：原型离线回归、OpenAPI 结构校验、`contracts.py`、空库 DDL 核验、夹具摘要与凭据扫描，任一步失败即失败；它只写内存，不访问业务系统。依赖为 Node、Python 3（`python3 -m pip install --target "$(python3 -m site --user-site)" --ignore-installed -r docs/development/checks/requirements.txt`）与 `sqlite3`；本地未安装 `openapi-spec-validator` 时回退 `@redocly/cli lint`，CI 不允许回退。

```sh
make contract
make fixtures && make fixtures && git status --porcelain testdata   # 重复导出无差异：两次导出后 git status 应无输出
bash scripts/ci.sh                                                  # 与 PR 检查同源：安装 Python 依赖后 make contract 与 go test ./...
sqlite3 -bail :memory: '.read docs/development/001-init.sql' 'PRAGMA integrity_check; PRAGMA foreign_key_check; PRAGMA user_version;'
```

预期 `make contract` 退出码 0，输出含 `Prototype default rules: 12`、`SQLite constraints: 33`、`user_version: 1`；单独执行最后一条应得到 `ok`、无外键违规、版本 `1`。真实远端行为、容量和恢复需按阶段计划验证。
