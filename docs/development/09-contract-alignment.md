# 09 · 原型默认规则与契约对齐

[开发导航](README.md) · [OpenAPI 契约](openapi.yaml) · [模型适配](../product/model-adaptation.md) · [执行规则](../product/mapping-rule-spec.md) · [分阶段计划](04-roadmap.md)

**原型随包发布的默认映射与合成规则已按 OpenAPI 收口，并由 `contracts.py` 持续校验。** 收口前它们不通过契约的 `Mapping`、`Composition` 校验，而当时的三项检查都没有覆盖这一项。M3 前要写定的派生规则清单已在 M0 写定，见[派生规则清单](../product/derived-rules.md)；第 5 节保留当时的现状记录。本文记录 2026-12-31 的实测结果、处理方式和复核方法。

## 1. 收口前的实测结果

把原型 `adapt.js`、`model.js` 导出的两套内置模型的默认配置，逐项按 `openapi.yaml` 的 schema 校验：

| 配置 | aiops | 示例模型 B | 原因 |
|---|---|---|---|
| 日志、指标、Trace 映射 | 通过 | 通过 | 键与字段已用 `paths`、`const`、`template` |
| CMDB 映射 | 23 个字段不通过 | 39 个字段不通过 | 每条字段规则带 `fixed`，`ValueRule` 不允许额外属性 |
| 夜莺映射 | 7 个字段不通过 | 7 个字段不通过 | 6 个用 `mode: "path"` 加单数 `path`，1 个用 `mode: "tags"`，均不在 `mode` 枚举内 |
| 合成规则 | 不通过 | 不通过 | `derivedRelations[]` 条目带 `attrs`，只允许 `type`、`src`、`when` |

## 2. 处理方式

统一原则是以 OpenAPI 为准修改原型，只有契约本身缺字段时才改契约。

| 项 | 处理 | 判定 |
|---|---|---|
| `fixed` | 从映射配置移除，必填只由 `required` 表达。应用的 `app_code`、服务的 `service_key` 在界面上固定为必填且不能删除，这是前端按字段名决定的约束，不进配置（`pages-config.js` 第 149 行的 `LOCKED_FIELD`） | 两套模型的 CMDB 映射校验通过 |
| 夜莺 `path`、`tags` | 配置改为 `paths` 数组和 `block: "tags"`。`engine.js` 的 `alertValue`、`explainAlertEpisode` 改读 `paths`、`block`，候选路径按顺序取第一个有值的 | 夜莺映射校验通过，`prototype.test.js` 的数字不变 |
| `derivedRelations[].attrs` | 契约增加 `attrs`，与 `RelationMapping.attrs` 同为 `ValueRule` 映射。原型的属性值改为字段规则，`engine.js` 第 75 行的 `derivedAttrs` 实现常量和模板两种取值 | 合成规则校验通过 |

回归结果：默认样本 557/573、模型 B 557/566 等全部断言不变，派生的 contains 关系仍带 `evidence_kind`。三项取舍已记入[决策表](../product/product-decisions.md)。

## 3. 复核方法

`contracts.py` 末尾读取两套模型的默认合成规则和五份映射，按契约 schema 逐项校验，任何一项不通过时脚本以异常退出。从项目根目录执行：

```sh
python3 docs/development/checks/contracts.py
```

输出中的 `Prototype default rules: 12` 表示 12 项全部通过。这一步调用 Node 读取原型配置，依赖与 `prototype.test.js` 相同。

## 4. 当时的检查为何没有发现

| 检查 | 实际覆盖 | 未覆盖本项的原因 |
|---|---|---|
| `prototype.test.js` | 用原型引擎跑样本，核对数量和行为 | 引擎与 `adapt.js` 是同一套写法，自洽即通过 |
| `contracts.py` | OpenAPI 内的 schema 示例、`03-api.md` 与 `02-database.md` 的示例、SQLite 约束、角色和请求头、链接 | 只校验手写示例，不读取原型配置 |
| `browser.py` | 页面导航、异常流程、脚本错误和外部网络 | 不读取配置结构 |

第 3 节的校验并入 `contracts.py` 后，这个缺口已补上。

## 5. M3 前：派生规则清单

**M0 结论（2027-01-01）**：四张清单已写入[派生规则清单](../product/derived-rules.md)，逐项标注落点。其中 `FieldOwner` 的 `mode` 分支、`FieldFallback` 只允许一层、派生函数注册名枚举、`'*'` 通配语义与派生关系 `attrs` 为**契约已约束**，`contracts.py` 校验原型默认规则仍是 12 项通过；`derivedRelations[]` 的目标形状（起点与终点各带实体类型与键来源、条件键引用根参数名、端点按模型关系元素校验）、`Composition` 根参数泛化为 `params`、`perSource` 取值语义、未注册派生名报错与字段目录为**M3 随原型收口**。以下是写定前记录的三处现状。

需要先写定的三处现状：

1. **派生函数注册名没有清单**。[执行规则](../product/mapping-rule-spec.md)第 9 行要求“派生函数使用注册名称及类型”，[模型适配](../product/model-adaptation.md)第 89 行列了名单判定、来源名、常量、模板四类，原型只实现 `identityStatus`、`alertStatus`、`correlationStatus` 三个，其余名称返回空字符串（`engine.js` 第 67 行的 `derivedValue`）。
2. **`FieldOwner` 的 `value`、`template`、`fallback` 没有和 `mode` 绑定**。`mode` 枚举只有 `source`、`perSource`、`derived`、`key`，没有常量和模板模式；`fallback` 是自由对象。原型 `composedFields` 实现了 `fallback`，即取不到值时按回退规则再取一次（`engine.js` 第 801 行），没有实现 `value`、`template`。
3. **派生关系规则三处写法不同**。模型适配第 4 节的示例是 `src` 带 `entityType` 和 `keyTemplate`，加 `when: { "keyIn", "needs" }`；OpenAPI 的 `src`、`when` 是自由对象。原型 `membership()`（`engine.js` 第 85 至 93 行）把终点写死为 `service`，并只认 `when.keyIn` 等于 `serviceKeys`，与同一节“参数化后任何实体类型对都能用”不符。

需要写定的清单：

| 清单 | 内容 |
|---|---|
| 派生函数 | 注册名、输入（名单、别名、候选值）、输出类型、缺值时的结果 |
| `FieldOwner` | 每种 `mode` 允许的属性，用 `oneOf` 约束；`fallback` 是否引用 `FieldOwner`、是否只允许一层；`fields` 里 `'*'` 通配键的语义，原型用它表示该实体类型其余字段的默认规则 |
| `derivedRelations[]` | 起点和终点的类型与键、`when` 的条件键、属性、端点校验 |
| 字段目录 | 每种记录种类允许的模板变量和 `block` 名称。夜莺的标签块已命名为 `tags`，其余目录仍未列出 |

判定标准沿用 M3 的退出条件：未内置的第三套模型只改配置即可通过试算。
