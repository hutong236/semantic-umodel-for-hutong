# testdata · 三层测试夹具

本目录是 M0 建立的离线回归基准，供各里程碑的 Go 测试通过 `internal/testkit` 读取。全部夹具由仓库内脚本 `docs/development/checks/export-fixtures.js` 从离线原型的 `data.js` 与 `business-fixture.js` 导出，不含任何来自授权测试环境的原始响应。期望值抄自产品文档，不由被测实现生成。

## 目录结构

| 目录 | 层 | 内容 | 模型 |
|---|---|---|---|
| `snapshot/` | 1 原型固定快照 | `cmdb.json`、`log.json`、`metric.json`、`trace.json`、`alert.json`，即 `SAMPLE` 的五个来源 | 模型无关 |
| `aiops/` | 2、3 | `convert/<source>.json`（各来源 `E.convert` 输出）、`graph.json`（`E.compose` 输出）、`expected.json` | aiops + 默认样本 |
| `modelB/` | 2、3 | 同上 | 示例模型 B + 默认样本 |
| `aiops-business/` | 2、3 | `snapshot.json`（叠加层）、`convert/`、`graph.json`、`expected.json` | aiops + 补充样本 |
| `third/` | 无 | 只有说明：M3 第三套模型夹具的位置与验收口径 | 未内置模型 |
| `id-vectors.json` | 无 | 实体 ID 兼容向量，见下文 | 无 |

`aiops-business/snapshot.json` 只记录补充样本相对第 1 层追加的一条模拟事件及其标签组合；使用时把它叠加到 `../snapshot/alert.json` 的 `events` 与 `tagCombos` 末尾。

## 身份参数与固定采集时钟

每目录 `manifest.json` 记录：`collected_at=1798473797`（`data.js` 的 `collectedAt`，原型页面演示时的时钟平移不进入夹具）、`workspace=ymall-test`、`environment=prod`、`domain=aiops`，以及来源原型五个文件（`data.js`、`business-fixture.js`、`adapt.js`、`model.js`、`engine.js`）的 SHA-256。

实体 ID 包含工作空间名。`graph.json` 里的 `__entity_id__` 按 `ymall-test` 计算；[模型设计](../docs/product/umodel-model.md) 第 7 节的七组向量按 `ymall` 计算，两者不可混用。Go 测试通过清单取工作空间，不要写死。

## manifest.json 的文件摘要

`files[]` 对目录下每个数据文件记录 `path`、`sha256`、`bytes`、`records`。摘要按文件字节计算；`records` 是文件顶层每个数组的长度（例如 `aiops/graph.json` 的 `entities: 557`、`relations: 573`、`elements: 1`、`dangling: 0`），没有顶层数组的文件记为 `{}`。`go test ./internal/testkit` 遍历四个清单逐项核对，篡改任一字节即失败并指出路径；`make contract` 另以 `export-fixtures.js --check` 确认整个目录与重新导出的结果逐字节相同。

## 来源与脱敏规则

`data.js` 是 2026-12-28 对 observe.io 五个来源的只读采集结果，已按原型约定脱敏：负责人、部门、IP、负载均衡器 ID 等自由文本值替换为占位符 `<已脱敏>`，指标行里的 Pod 名、容器名替换为 `<Pod 名>`、`<容器名>`；服务名、规则名、设备名、业务标签保留，全文不含 IP 地址。夹具只是 `data.js` 的拆分与引擎派生，不再做二次脱敏，也不补充任何新字段。补充样本的事件 `900001` 是 `business-fixture.js` 构造的模拟数据，不代表线上观测。

进入仓库前由 `docs/development/checks/scan-fixtures.js` 扫描全部文件，命中其列出的凭据类键名或值模式即失败。本说明不重复列出这些模式，以免自触发。

## 告警事件列含义

`snapshot/alert.json` 的 `events` 每行是一个事件元组，列依次为：

| 下标 | 列 | 含义 |
|---|---|---|
| 0 | `id` | 事件 ID |
| 1 | `rule_id` | 规则 ID |
| 2 | `rule_name` | 规则名 |
| 3 | `severity` | 级别，1、2、3 |
| 4 | `is_recovered` | 1 已恢复，0 未恢复 |
| 5 | `trigger_time` | 触发时间，Unix 秒 |
| 6 | `recover_time` | 恢复时间，Unix 秒；未恢复为 0 |
| 7 | `hash` | 事件组 hash，episode 键的组成部分 |
| 8 | `tagCount` | 该事件标签组合的标签键数 |
| 9 | `comboIndex` | 指向 `tagCombos` 的下标；`tagCombos[i]` 是 `[标签键列表, 标签键值对象]` |

episode 键为 `episode:{rule_id}:{hash}:{trigger_time}`；三元组任一缺失时退回 `history:{id}`。`convert/alert.json` 的 `episodes[]` 记录每个 episode 键对应的事件 ID 列表，供 M4d 核对归并与恢复优先。

## 再生成

```sh
make fixtures                                                       # 导出全部夹具并改写清单
make fixtures && make fixtures && git status --porcelain testdata   # 重复导出无差异：两次导出后 git status 应无输出
node docs/development/checks/export-fixtures.js --check             # 只比对
```

脚本在 Node `vm` 上下文里按 `data.js`、`business-fixture.js`、`adapt.js`、`model.js`、`engine.js` 的顺序加载原型，用 `MODEL.defaultSettings()` 与 `MODEL.defaultSubsystems(SAMPLE.collectedAt)` 跑五源转换与合成，并把引擎输出与 `expected.json` 中的文档期望逐项比对，不一致即非零退出。脚本不读时钟、不访问网络、不引用绝对路径。修改原型后必须重新导出并一并提交。

`id-vectors.json` 不由上述脚本生成：期望值由参考工程 `ymall_aiops/semantics.py` 的 `stable_id` 生成，文件内注明了等价的一行 Python 命令。

## 独立期望值与 A-01 两套输入

`expected.json` 的数字全部来自 [分阶段计划](../docs/development/04-roadmap.md) 第 1 节、[验收场景](../docs/product/acceptance-scenarios.md) 与 [模型适配](../docs/product/model-adaptation.md) 第 7 节：

| 样本 | 转换 | 整图 | 可达性 |
|---|---|---|---|
| aiops | CMDB 7/7 跳过 1；日志 10/15；指标 11/18；Trace 11/24（calls 7）；夜莺 533 episode + 2 服务、535/523 | 557/573，悬空 0 | 电子商城 contains 10 服务、可达 3 数据集、0 关联告警 |
| 模型 B | CMDB 7/0 跳过 8；四个观测来源同 aiops | 557/566（contains 10、has_dataset 26、calls 7、affects 523） | 无 |
| 补充样本 | 只增加一条模拟事件，其余来源同 aiops | 558/574 | 电子商城恰好 1 条可达告警，事件 ID 900001 |

A-01 两套输入分列在 `aiops/expected.json` 的 `a01.sets`：

| 套 | 事件数 | episode | 服务 | 实体 | affects | 输入可用性 |
|---|---|---|---|---|---|---|
| 固定快照 | 1,056 | 533 | 2 | 535 | 523 | 可用，`snapshot/alert.json` |
| 12-28 夜莺 30 天历史实测 | 1,058 | 534 | 2 | 536 | 524 | 原始事件未逐条落盘，M4d 从授权测试环境只读重采或由参考工程重跑生成后补齐 |

## 原始层可用性清单与协议待验证项

三层之中，第 1 层是 `data.js` 的压缩投影，不是原始协议响应。各来源的可用内容与缺口如下，缺口由 M4 各连接器在授权测试环境用模拟响应与实测补齐，M0 不导出任何原始响应。

| 来源 | 夹具已有 | 缺口（待验证） |
|---|---|---|
| CMDB | 设备模型 62、分类 18、关系类型 12、设备 59（根字段加 `fv` 自定义字段）、关系 112；采集范围（勾选 7 台）由采集配置的 `collect.include` 给出 | 分页与原始字段定义的响应形状；设备自定义字段的原始类型 |
| 日志 | 字段能力表 32 个字段、24 小时服务桶 8 个、各段字节数与分片信息 | 原始聚合响应、第二页内容、重复页与缩窗样本 |
| 指标 | series 63 行、原始字节数、元数据接口状态 400 | `/api/v1/series` 原始响应、元数据成功样本、空结果与超限样本 |
| Trace | 服务 10、依赖聚合 0、采样 trace 165、调用边 72 | Jaeger 原始响应、依赖聚合非空样本、重复 traceID 与排除 jaeger 的边界 |
| 夜莺 | 事件 1,056 条元组、标签组合 8、39 个根键 | 原始事件对象、当前告警非零样本、分页失败与恢复记录先到的样本；1,058 条实测事件未落盘 |

2026-12-28 的实测脚本与原始响应保存在采集人开发机的临时目录（`{cmdb,log,metric,trace,alert,proto}-probe`），含真实环境数据，不入库；需要时按授权流程只读导出白名单字段并经人工复核后，再作为对应来源的 `testdata/<source>/` 夹具提交。

## 已知基准差异

以下两项是原型现状，基准按现状固定，修复原型后必须重新导出并更新摘要：

1. 数据集 `model_name` 的转换预览与转换结果不一致：`engine.js` 的 `explainDataset` 对日志、Trace 数据集都取指标观测集名，`convertLog`、`convertTrace` 分别取 `log_set`、`trace_set`。夹具以转换结果为准。
2. `calls` 关系的 `window_start`、`window_end` 取自采集时刻，每轮都进入与上一轮的差异。基准中它们等于固定采集时钟减回看窗口与固定采集时钟。
