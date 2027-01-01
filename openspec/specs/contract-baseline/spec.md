# contract-baseline Specification

## Purpose

定义契约校验的单一入口、PR 检查行为与 M0 决策记录：make contract 依次执行原型回归、OpenAPI 结构、contracts.py、空库 DDL 与夹具扫描，任一步失败即失败。

## Requirements

### Requirement: make contract 是契约校验的单一入口

仓库 SHALL 提供根目录 `Makefile` 的 `contract` 目标，依次执行原型离线回归、OpenAPI 结构校验、`contracts.py`、空库 DDL 核验与夹具摘要及凭据扫描，任一步失败则目标失败。

#### Scenario: 干净检出通过

- **WHEN** 在干净检出上执行 `make contract`
- **THEN** 依次输出原型测试全部通过、`Prototype default rules: 12`、`SQLite constraints: 33`、`ok` 与 `user_version` 1，退出码 0

### Requirement: PR 检查运行契约与 Go 测试

仓库 SHALL 以 chore 提交入库 `.github/workflows/pr-checks.yml` 与 `.github/scripts/hulane-pr-checks.sh`，并提供可执行的 `scripts/ci.sh`：安装 `docs/development/checks/requirements.txt` 列出的 Python 依赖后执行 `make contract` 与 `go test ./...`；PR 检查不运行依赖浏览器的 `browser.py`。

#### Scenario: PR 检查通过

- **WHEN** 提交包含 `go.mod` 与 `scripts/ci.sh` 的 PR
- **THEN** `hulane-pr-checks.sh` 先执行 `scripts/ci.sh` 再执行 `go test ./...`，均通过

#### Scenario: 不触发 pytest 探测

- **WHEN** 仓库不存在 `pyproject.toml`、`pytest.ini` 与顶层 `tests/` 目录
- **THEN** PR 检查不执行 `python -m pytest`

#### Scenario: 本地与 CI 同源

- **WHEN** 在本地执行 `bash scripts/ci.sh`
- **THEN** 执行内容与 PR 检查中的 `scripts/ci.sh` 步骤一致

### Requirement: 决策表记录 M0 结论

`docs/development/README.md` 的「决策边界与实测复核」表 SHALL 为部署与范围、G4 一致性、S1 与输入页、Q4 调度四项记录 M0 结论；`08-capacity-design.md` SHALL 记录发布演练的现场指标目标。

#### Scenario: 四项结论可查

- **WHEN** 打开 README 决策表
- **THEN** 四项各有「M0 结论」：不做多环境同时调度；不做远端原子发布，沿用最终一致性并区分 partial 与 unknown；试算读已有快照、正式运行重新采集并报告差异的接受条件；默认 300 秒、重试 0、不重放未知结果

#### Scenario: 指标目标可查

- **WHEN** 打开 `08-capacity-design.md`
- **THEN** 记录正常样本 p95 低于配置间隔、故障场景零并发写入/零误报成功/零凭据泄漏，并要求外部异常与程序错误分开统计
