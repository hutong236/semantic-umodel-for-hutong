## 3. 规格增量全文（4 个能力，全部 ADDED）

Orchestrator 已用 Python 对 `entity-identity` 的 7 组文档向量独立复算，`uuid5(NAMESPACE_URL, json.dumps([...], ensure_ascii=False)).hex` 结果 7/7 一致。

### capability: entity-identity

#### ADDED Requirements

**Requirement: 实体 ID 按 UUIDv5 兼容算法计算**

平台 SHALL 通过 `EntityID(workspace, environment, kind, key string) string` 计算实体 ID：将 `[workspace, environment, kind, key]` 按 Python `json.dumps(..., ensure_ascii=False)` 默认格式序列化（元素分隔符为 `", "`；字符串只转义 `"`、`\`、`\b`、`\f`、`\n`、`\r`、`\t`，其余 U+0000–U+001F 写成小写 `\u00xx`；U+0020 及以上字符含非 ASCII 原样输出，不做 Unicode 归一化），以 UTF-8 编码后拼接在 NAMESPACE_URL（`6ba7b811-9dad-11d1-80b4-00c04fd430c8`）的 16 字节之后做 SHA-1，取前 16 字节，设置版本位为 5、变体位为 RFC 4122，输出 32 位小写十六进制且不含连字符。`kind` 为实体类型短名。

- **Scenario: 七组兼容向量逐字节一致** — WHEN 以 `ymall`、`prod` 和 `docs/product/umodel-model.md` 第 7 节的 7 组 kind/key 调用 `EntityID`，THEN 7 个结果与该表逐字节相同，其中 `service`/`yshop-mall` 为 `09b8876149a55f0ab669e7a37c861d48`
- **Scenario: 序列化输入固定** — WHEN 以 `ymall`、`prod`、`service`、`yshop-mall` 取序列化中间值，THEN 结果为 `["ymall", "prod", "service", "yshop-mall"]`，含逗号后的空格
- **Scenario: 中文与转义字符与参考工程一致** — WHEN 以 `testdata/id-vectors.json` 列出的含中文、`"`、`\`、制表符、换行、`<> &`、U+2028、非 BMP 字符和控制字符的输入调用 `EntityID`，THEN 每个结果与该文件记录的期望值逐字节相同，期望值由参考工程 `ymall_aiops/semantics.py` 的 `stable_id` 生成并注明生成命令
- **Scenario: 不沿用 Go 默认 JSON 转义** — WHEN key 含 `<`、`>`、`&`、U+2028、`\b` 或 `\f`，THEN 结果仍与参考工程一致，序列化中不出现 `\u003c`、`\u2028`、`\u0008`、`\u000c`
- **Scenario: 输出格式固定** — WHEN 对任意输入调用 `EntityID`，THEN 结果匹配 `^[0-9a-f]{32}$`，同一输入重复调用结果相同，四元组任一分量变化则结果不同
- **Scenario: 工作空间参与身份** — WHEN 以 `ymall-test` 替代 `ymall` 调用 `EntityID`，THEN 结果与 `ymall` 下的值不同，且与 `testdata/aiops/graph.json` 中 `service_key` 为 `yshop-mall` 的服务实体 `__entity_id__` 相同

### capability: test-fixtures

#### ADDED Requirements

**Requirement: 夹具按三层结构保存并带摘要**

M0 导出的夹具 SHALL 按「原型固定快照 → 各源转换结果 → 最终图」三层保存在 `testdata/` 下，每层目录的 `manifest.json` 记录 `collected_at`、`workspace`、`environment`、`domain`、来源原型文件的 SHA-256，以及每个数据文件的相对路径、SHA-256、字节数与记录数。

- **Scenario: 摘要校验通过** — WHEN 执行 `go test ./internal/testkit`，THEN 遍历 `testdata/**/manifest.json`，每个文件的 SHA-256、字节数与记录数与清单一致
- **Scenario: 篡改可被发现** — WHEN 修改任一夹具文件的一个字节后执行同一测试，THEN 测试失败并指出文件路径

**Requirement: 两套内置模型与事件样本有独立期望值**

仓库 SHALL 为 aiops 与示例模型 B 分别保存 `expected.json`，其数值取自产品文档而非被测实现生成，并由导出脚本在导出时与原型引擎输出核对。

- **Scenario: aiops 默认样本** — WHEN 读取 `testdata/aiops/expected.json` 并与同目录 `graph.json` 对照，THEN 记录 CMDB 7/7 跳过 1、日志 10/15、指标 11/18、Trace 11/24 且 calls 7、夜莺 1,056 事件折合 533 episode 与 2 服务、535 实体、523 affects，整图 557/573、悬空 0；电子商城 contains 10 个服务、可达 3 个数据集、0 条关联告警
- **Scenario: 示例模型 B** — WHEN 读取 `testdata/modelB/expected.json`，THEN 记录 CMDB 7/0 跳过 8，整图 557/566，关系分布 contains 10、has_dataset 26、calls 7、affects 523
- **Scenario: 补充样本独立于默认样本** — WHEN 读取 `testdata/aiops-business/expected.json`，THEN 记录 558/574、电子商城恰好 1 条可达告警、事件 ID 900001；默认样本文件及其摘要不变
- **Scenario: A-01 两套输入分列** — WHEN 读取 `testdata/README.md` 与 A-01 清单，THEN 1,056 条输入对应 535/523 并指向输入文件；1,058 条对应 536/524 单列为期望值条目，并注明原始输入是否可用及补齐里程碑

**Requirement: 导出可重复且不依赖开发机路径**

夹具 SHALL 只能由仓库内脚本 `docs/development/checks/export-fixtures.js` 从原型 `data.js` 与 `business-fixture.js` 重新生成，脚本不读取浏览器时钟、不访问网络、不引用绝对路径。

- **Scenario: 重复导出无差异** — WHEN 连续两次执行 `make fixtures`，THEN `git status` 不显示 `testdata/` 变化

**Requirement: 夹具不含凭据**

进入仓库的夹具 SHALL 不含凭据、Token 与会话头；来自 `/tmp/*-probe` 的内容只按白名单字段导出并先经人工复核。

- **Scenario: 凭据扫描** — WHEN 执行 `make contract` 中的夹具扫描，THEN `testdata/` 下不出现 `Authorization`、`Cookie`、`Bearer `、`access_token`、`password` 等键或值模式，出现即失败

### capability: derived-rules

#### ADDED Requirements

**Requirement: 派生规则清单写定**

`docs/product/derived-rules.md` SHALL 写定四张清单并逐项标注落点：派生函数注册名（注册名、输入、输出类型、缺值结果）、`FieldOwner` 各 `mode` 允许的属性与 `'*'` 通配语义、`derivedRelations[]` 的目标形状（起点与终点的类型和键、`when` 条件键、属性、端点校验）、字段目录（每种记录种类的模板变量与 `block` 名称）；每项标注「契约已约束」或「M3 随原型收口」。

- **Scenario: 覆盖 09 第 5 节** — WHEN 对照 `docs/development/09-contract-alignment.md` 第 5 节的三处现状与四张表，THEN 每一项在清单中都有结论、落点和负责里程碑，09 第 5 节与 `model-adaptation.md` 链接到该清单，`contracts.py` 的链接检查通过

**Requirement: FieldOwner 按 mode 约束属性**

OpenAPI 的 `FieldOwner` SHALL 以 `oneOf` 按 `mode` 约束：`source` 可选 `source`（五源枚举，省略表示取 providers 顺序的首个完整候选）与 `fallback`；`perSource`、`key` 不带其他属性；`derived` 必带 `derived` 且取值为注册名枚举 `identityStatus`、`alertStatus`、`correlationStatus`；`const` 必带 `value`；`template` 必带 `template`；`fallback` 引用 `FieldFallback`，其定义与 `FieldOwner` 相同但不允许再出现 `fallback`；两者 `additionalProperties: false`。`fields` 中的 `'*'` 键表示该实体类型其余可映射字段的默认规则，显式字段名整体替换 `'*'` 规则（含 `fallback`）。

- **Scenario: 原型默认规则仍通过** — WHEN 修改契约后执行 `python3 docs/development/checks/contracts.py`，THEN 输出 `Prototype default rules: 12`，脚本退出码 0
- **Scenario: 非法 FieldOwner 被拒** — WHEN 以 `{mode: derived}`、`{mode: const}`、`{mode: template}`、`{mode: key, source: cmdb}`、`{mode: perSource, derived: identityStatus}`、`{mode: source, fallback: {mode: key, fallback: {mode: key}}}` 校验 `FieldOwner`，THEN 均不通过
- **Scenario: 合法 FieldOwner 恰好匹配一个分支** — WHEN 以原型使用的形态（`source` 带 `source`、`source` 不带 `source`、`source` 带一层 `fallback`、`perSource`、`derived`）校验，THEN 均通过
- **Scenario: OpenAPI 结构有效** — WHEN 执行 `python3 -m openapi_spec_validator docs/development/openapi.yaml`，THEN 校验通过

### capability: contract-baseline

#### ADDED Requirements

**Requirement: make contract 是契约校验的单一入口**

仓库 SHALL 提供根目录 `Makefile` 的 `contract` 目标，依次执行原型离线回归、OpenAPI 结构校验、`contracts.py`、空库 DDL 核验与夹具摘要及凭据扫描，任一步失败则目标失败。

- **Scenario: 干净检出通过** — WHEN 在干净检出上执行 `make contract`，THEN 依次输出原型测试全部通过、`Prototype default rules: 12`、`SQLite constraints: 33`、`ok` 与 `user_version` 1，退出码 0

**Requirement: PR 检查运行契约与 Go 测试**

仓库 SHALL 以 chore 提交入库 `.github/workflows/pr-checks.yml` 与 `.github/scripts/hulane-pr-checks.sh`，并提供可执行的 `scripts/ci.sh`：安装 `docs/development/checks/requirements.txt` 列出的 Python 依赖后执行 `make contract` 与 `go test ./...`；PR 检查不运行依赖浏览器的 `browser.py`。

- **Scenario: PR 检查通过** — WHEN 提交包含 `go.mod` 与 `scripts/ci.sh` 的 PR，THEN `hulane-pr-checks.sh` 先执行 `scripts/ci.sh` 再执行 `go test ./...`，均通过
- **Scenario: 不触发 pytest 探测** — WHEN 仓库不存在 `pyproject.toml`、`pytest.ini` 与顶层 `tests/` 目录，THEN PR 检查不执行 `python -m pytest`
- **Scenario: 本地与 CI 同源** — WHEN 在本地执行 `bash scripts/ci.sh`，THEN 执行内容与 PR 检查中的 `scripts/ci.sh` 步骤一致

**Requirement: 决策表记录 M0 结论**

`docs/development/README.md` 的「决策边界与实测复核」表 SHALL 为部署与范围、G4 一致性、S1 与输入页、Q4 调度四项记录 M0 结论；`08-capacity-design.md` SHALL 记录发布演练的现场指标目标。

- **Scenario: 四项结论可查** — WHEN 打开 README 决策表，THEN 四项各有「M0 结论」：不做多环境同时调度；不做远端原子发布，沿用最终一致性并区分 partial 与 unknown；试算读已有快照、正式运行重新采集并报告差异的接受条件；默认 300 秒、重试 0、不重放未知结果
- **Scenario: 指标目标可查** — WHEN 打开 `08-capacity-design.md`，THEN 记录正常样本 p95 低于配置间隔、故障场景零并发写入/零误报成功/零凭据泄漏，并要求外部异常与程序错误分开统计
