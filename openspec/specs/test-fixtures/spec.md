# test-fixtures Specification

## Purpose

定义离线回归夹具的结构、来源、摘要与期望值：三层夹具只从已脱敏的原型导出，带清单与独立期望值，可重复再生成且不含凭据。

## Requirements

### Requirement: 夹具按三层结构保存并带摘要

M0 导出的夹具 SHALL 按「原型固定快照 → 各源转换结果 → 最终图」三层保存在 `testdata/` 下，每层目录的 `manifest.json` 记录 `collected_at`、`workspace`、`environment`、`domain`、来源原型文件的 SHA-256，以及每个数据文件的相对路径、SHA-256、字节数与记录数。

#### Scenario: 摘要校验通过

- **WHEN** 执行 `go test ./internal/testkit`
- **THEN** 遍历 `testdata/**/manifest.json`，每个文件的 SHA-256、字节数与记录数与清单一致

#### Scenario: 篡改可被发现

- **WHEN** 修改任一夹具文件的一个字节后执行同一测试
- **THEN** 测试失败并指出文件路径

### Requirement: 两套内置模型与事件样本有独立期望值

仓库 SHALL 为 aiops 与示例模型 B 分别保存 `expected.json`，其数值取自产品文档而非被测实现生成，并由导出脚本在导出时与原型引擎输出核对。

#### Scenario: aiops 默认样本

- **WHEN** 读取 `testdata/aiops/expected.json` 并与同目录 `graph.json` 对照
- **THEN** 记录 CMDB 7/7 跳过 1、日志 10/15、指标 11/18、Trace 11/24 且 calls 7、夜莺 1,056 事件折合 533 episode 与 2 服务、535 实体、523 affects，整图 557/573、悬空 0；电子商城 contains 10 个服务、可达 3 个数据集、0 条关联告警

#### Scenario: 示例模型 B

- **WHEN** 读取 `testdata/modelB/expected.json`
- **THEN** 记录 CMDB 7/0 跳过 8，整图 557/566，关系分布 contains 10、has_dataset 26、calls 7、affects 523

#### Scenario: 补充样本独立于默认样本

- **WHEN** 读取 `testdata/aiops-business/expected.json`
- **THEN** 记录 558/574、电子商城恰好 1 条可达告警、事件 ID 900001；默认样本文件及其摘要不变

#### Scenario: A-01 两套输入分列

- **WHEN** 读取 `testdata/README.md` 与 A-01 清单
- **THEN** 1,056 条输入对应 535/523 并指向输入文件；1,058 条对应 536/524 单列为期望值条目，并注明原始输入是否可用及补齐里程碑

### Requirement: 导出可重复且不依赖开发机路径

夹具 SHALL 只能由仓库内脚本 `docs/development/checks/export-fixtures.js` 从原型 `data.js` 与 `business-fixture.js` 重新生成，脚本不读取浏览器时钟、不访问网络、不引用绝对路径。

#### Scenario: 重复导出无差异

- **WHEN** 连续两次执行 `make fixtures`
- **THEN** `git status` 不显示 `testdata/` 变化

### Requirement: 夹具不含凭据

进入仓库的夹具 SHALL 不含凭据、Token 与会话头；来自 `/tmp/*-probe` 的内容只按白名单字段导出并先经人工复核。

#### Scenario: 凭据扫描

- **WHEN** 执行 `make contract` 中的夹具扫描
- **THEN** `testdata/` 下不出现 `Authorization`、`Cookie`、`Bearer `、`access_token`、`password` 等键或值模式，出现即失败
