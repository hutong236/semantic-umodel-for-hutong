# derived-rules Specification

## Purpose

定义派生规则清单与 FieldOwner 契约约束：四张清单逐项标注落点，FieldOwner 按 mode 分支并由 contracts.py 正反例校验。

## Requirements

### Requirement: 派生规则清单写定

`docs/product/derived-rules.md` SHALL 写定四张清单并逐项标注落点：派生函数注册名（注册名、输入、输出类型、缺值结果）、`FieldOwner` 各 `mode` 允许的属性与 `'*'` 通配语义、`derivedRelations[]` 的目标形状（起点与终点的类型和键、`when` 条件键、属性、端点校验）、字段目录（每种记录种类的模板变量与 `block` 名称）；每项标注「契约已约束」或「M3 随原型收口」。

#### Scenario: 覆盖 09 第 5 节

- **WHEN** 对照 `docs/development/09-contract-alignment.md` 第 5 节的三处现状与四张表
- **THEN** 每一项在清单中都有结论、落点和负责里程碑，09 第 5 节与 `model-adaptation.md` 链接到该清单，`contracts.py` 的链接检查通过

### Requirement: FieldOwner 按 mode 约束属性

OpenAPI 的 `FieldOwner` SHALL 以 `oneOf` 按 `mode` 约束：`source` 可选 `source`（五源枚举，省略表示取 providers 顺序的首个完整候选）与 `fallback`；`perSource`、`key` 不带其他属性；`derived` 必带 `derived` 且取值为注册名枚举 `identityStatus`、`alertStatus`、`correlationStatus`；`const` 必带 `value`；`template` 必带 `template`；`fallback` 引用 `FieldFallback`，其定义与 `FieldOwner` 相同但不允许再出现 `fallback`；两者 `additionalProperties: false`。`fields` 中的 `'*'` 键表示该实体类型其余可映射字段的默认规则，显式字段名整体替换 `'*'` 规则（含 `fallback`）。

#### Scenario: 原型默认规则仍通过

- **WHEN** 修改契约后执行 `python3 docs/development/checks/contracts.py`
- **THEN** 输出 `Prototype default rules: 12`，脚本退出码 0

#### Scenario: 非法 FieldOwner 被拒

- **WHEN** 以 `{mode: derived}`、`{mode: const}`、`{mode: template}`、`{mode: key, source: cmdb}`、`{mode: perSource, derived: identityStatus}`、`{mode: source, fallback: {mode: key, fallback: {mode: key}}}` 校验 `FieldOwner`
- **THEN** 均不通过

#### Scenario: 合法 FieldOwner 恰好匹配一个分支

- **WHEN** 以原型使用的形态（`source` 带 `source`、`source` 不带 `source`、`source` 带一层 `fallback`、`perSource`、`derived`）校验
- **THEN** 均通过

#### Scenario: OpenAPI 结构有效

- **WHEN** 执行 `python3 -m openapi_spec_validator docs/development/openapi.yaml`
- **THEN** 校验通过
