# 派生规则清单

> 本文是 [规则对齐](../development/09-contract-alignment.md)第 5 节要求写定的四张清单，M0 写定，M3 据此收口。每项标注落点：**契约已约束**（OpenAPI 已按本清单收紧，`contracts.py` 持续校验）或 **M3 随原型收口**（M0 只写定结论，M3 同时修改契约与原型并补测试）。

**判定标准**沿用 M3 的退出条件：未内置的第三套模型只改配置即可通过试算。M0 对契约的唯一改动是 `FieldOwner` 按 `mode` 分支并新增 `FieldFallback`；`derivedRelations[]`、`Composition` 根参数与字段目录的契约在 M3 变更。

09 第 5 节三处现状的结论：

| 现状 | 结论 | 落点 |
|---|---|---|
| 派生函数注册名没有清单，未注册名返回空字符串 | 注册名固定为三个；未注册名改为校验错误 | `FieldOwner.derived` 枚举契约已约束；`ValueRule.derived` 枚举与未注册名报错 M3 随原型收口 |
| `FieldOwner` 的 `value`、`template`、`fallback` 没有和 `mode` 绑定 | 六种 `mode` 各自允许的属性写定，`fallback` 只允许一层 | 契约已约束；原型未实现 `const`、`template`，M3 随原型收口 |
| 派生关系规则三处写法不同，原型把终点写死为 `service` | 目标形状见第 3 节，任何实体类型对都能用 | M3 随原型收口（契约与 `membership()` 一起改） |

## 1. 派生函数

派生函数是封闭集合，只按注册名调用，不执行脚本、SQL 或任意表达式（[执行规则](mapping-rule-spec.md)第 9 行）。模型适配第 4 节列的四类里，名单判定是派生函数；来源名、常量、模板分别是 `perSource`、`const`、`template` 三种 `mode`，不是函数。

| 注册名 | 输入 | 输出类型 | 缺值结果 | 落点 |
|---|---|---|---|---|
| `identityStatus` | 归一后的业务键；是否存在 CMDB 完整候选；合成规则里的服务名单 | string | 不缺值：CMDB 提供 → `verified`；名单内 → `mapped`；否则 → `discovered` | 契约已约束（`FieldOwner.derived` 枚举）；原型已实现 |
| `alertStatus` | 代表记录是否已恢复：`is_recovered` 为 1 或 `recover_time` 非零 | string | 不缺值：`recovered` 或 `active` | `FieldOwner.derived` 枚举已约束；实际使用处 `ValueRule.derived` 仍为自由字符串，枚举 **M3 随原型收口**；用于告警字段映射，原型已实现 |
| `correlationStatus` | 代表记录是否命中服务标签候选键 | string | 不缺值：`service_label` 或 `unmatched` | `FieldOwner.derived` 枚举已约束；实际使用处 `ValueRule.derived` 仍为自由字符串，枚举 **M3 随原型收口**；同上 |
| 未注册名 | 无 | 无 | 不允许：保存配置时校验报错并定位到字段，不静默为空字符串 | M3 随原型收口（原型 `derivedValue` 现返回 `''`） |

说明：`alertStatus`、`correlationStatus` 的输入来自告警 episode 的代表记录，只在告警字段映射里有意义；在合成规则的 `FieldOwner` 里引用它们时输入不存在，M3 收口为校验错误而不是返回常量。M0 只约束了 `FieldOwner.derived` 的枚举；这两个函数真正的使用处 `ValueRule.derived` 在契约里仍是 `minLength/maxLength` 的自由字符串，`ValueRule.derived` 增加同名枚举（三个注册名）与未注册名校验属于 M3 待办，M0 不改 `ValueRule` 的 schema。

## 2. FieldOwner：mode 与允许的属性

`FieldOwner` 以 `oneOf` 按 `mode` 分支，分支之间属性不互通；`fallback` 引用 `FieldFallback`，分支与 `FieldOwner` 相同但不允许再出现 `fallback`。两者与每个分支都是 `additionalProperties: false`。

| `mode` | 必带 | 可选 | 语义 | 原型现状 | 落点 |
|---|---|---|---|---|---|
| `source` | — | `source`（cmdb、log、metric、trace、alert）、`fallback` | 指定来源时取该来源的完整候选；省略 `source` 取 `providers` 顺序的首个完整候选 | 已实现（`composedFields`） | 契约已约束 |
| `perSource` | — | 不允许其他属性 | 各来源各写一个同名字段：**按目标字段同名从各来源的完整候选读取** | 已实现，但把候选字段前缀写死为 `service_name_` | 契约已约束；取值语义 M3 随原型收口 |
| `key` | — | 不允许其他属性 | 归一后的业务键 | 已实现 | 契约已约束 |
| `derived` | `derived`（第 1 节三个注册名之一） | 不允许其他属性 | 调用注册的派生函数 | 已实现 `identityStatus` | 契约已约束 |
| `const` | `value` | 不允许其他属性 | 常量，类型按目标字段校验 | 未实现（返回空） | 契约已约束；原型 M3 随原型收口 |
| `template` | `template` | 不允许其他属性 | 只插值合成规则允许的变量，未知变量在校验时报错 | 未实现（返回空） | 契约已约束；原型与变量命名空间 M3 随原型收口 |

| 项 | 规则 | 落点 |
|---|---|---|
| `fallback` 求值时机 | 只在主规则取不到值时执行；取到值也不与主规则合并。回退仍取不到值按目标类型的缺失处理（string 空串、json_object `{}`、json_array `[]`、time 省略） | 契约已约束（一层）；行为与[执行规则](mapping-rule-spec.md)一致 |
| `'*'` 通配键 | `fields` 里键为 `'*'` 的规则是该实体类型其余可映射字段的默认规则；显式字段名的规则**整体替换** `'*'` 规则，含 `fallback`，不做合并。模型声明的每个字段最终只对应一条规则 | 契约 description 已约束；原型 `rules[f.name] \|\| rules['*']` 已是整体替换 |
| 未声明任何规则的字段 | 按缺失处理写默认值，不报错；必填由映射配置的 `required` 表达 | 契约已约束 |

模板变量命名空间：`template` 模式与 `derivedRelations[].src.keyTemplate` 共用同一决定，随第 4 节的根参数泛化在 M3 一起定。

## 3. derivedRelations[] 的目标形状

现状三处写法不同：模型适配第 4 节示例的 `src` 带 `entityType` 与 `keyTemplate`、`when` 带 `keyIn`/`needs`；OpenAPI 的 `src`、`when` 是自由对象；原型 `membership()` 把终点写死为 `service`，只认 `when.keyIn === 'serviceKeys'`。目标形状如下，**M0 不改 `derivedRelations` 的 schema**，契约与原型在 M3 一起收口。

```jsonc
{ "type": "contains",
  "src": { "entityType": "application", "keyTemplate": "cmdb:{application_cmdb_id}" }, // 起点：实体类型 + 键来源（模板）
  "dst": { "entityType": "service", "key": "candidate" },                              // 终点：实体类型 + 键来源（本轮该类型候选键）
  "when": { "keyIn": "serviceKeys", "needs": "applicationCmdbId" },                     // 条件键引用合成规则的根参数名
  "attrs": { "evidence_kind": { "mode": "const", "value": "configured_application_membership" } } }
```

| 项 | 规则 | 落点 |
|---|---|---|
| 起点 `src` | `entityType` 是模型里的实体类型短名；键来源二选一：模板（变量来自合成规则参数）或「本轮该类型候选键」。模板型起点只产生仅含 ID 的占位候选，计入 `observed_sources`，不独立写实体 | M3 随原型收口 |
| 终点 `dst` | `entityType` 与键来源同起点；原型的「候选键」型终点写死为 `service`，M3 改为配置 | M3 随原型收口 |
| 条件 `when.keyIn` | 引用根参数里的名单名；候选的归一化业务键在名单内才产生关系 | M3 随原型收口 |
| 条件 `when.needs` | 引用根参数名；该参数为空时整条规则不生效 | M3 随原型收口 |
| 属性 `attrs` | 与关系映射的 `attrs` 同为 `ValueRule` 映射，按字段规则取值；原型只实现 `const` 与 `template` | 契约已约束（2026-12-31 已加）；`paths`、`derived` 等分支 M3 随原型收口 |
| 端点校验 | `(src.entityType, type, dst.entityType)` 必须是模型关系元素声明的合法组合，否则保存时报错；本轮候选里不存在的端点计入悬空项并解释，不产边 | M3 随原型收口（与映射关系的端点校验同一实现） |

根参数：`Composition` 顶层的 `serviceKeys`、`aliases`、`applicationCmdbId` 是 aiops 的显式属性，`additionalProperties: false` 使第三套模型的参数无法通过校验。登记为 M3 契约变更为通用 `params` 对象，M0 不改。

## 4. 字段目录

每种记录种类带一份字段目录：可以取值的位置（候选路径）、模板允许的变量、整块取值的 `block` 名称。候选路径写法与目录不一致、模板引用目录外变量都在保存校验时报错。契约只约束了结构（`ValueRule` 的 `paths`、`template`、`block` 都是字符串），目录内容随连接器落地。

| 记录种类 | 候选路径 | 模板变量 | `block` | 落点 |
|---|---|---|---|---|
| CMDB 设备 | 根字段 `id`、`cmdb_id`、`name`、`status`、`model_id`、`model_name`、`model_category`；`field_values.<自定义字段或通用字段>` | 设备模板变量同根字段七项 | 无 | M3 随原型收口（目录由 M2 的 CMDB 连接器提供） |
| CMDB 关系 | 两端设备、关系类型 | `url`、`source_device_id`、`target_device_id`、`relation_id` | 无 | M3 随原型收口（同上） |
| 日志服务桶 | `key.service`、`doc_count` | 数据集键的 `index_pattern` | 无 | M3 随原型收口（M4a 连接器核对） |
| 指标服务标签 | `tag.<标签名>` | 数据集键的 `dataset_name` | 无 | M3 随原型收口（M4b 连接器核对） |
| Trace 服务、调用边 | `serviceName`；调用边的次数、路由、证据等固定字段 | 调用边的 `healthCheckMarkers` 参数 | 无 | M3 随原型收口（M4c 连接器核对） |
| 夜莺告警 episode | 39 个根字段（`id`、`rule_id`、`rule_name`、`severity`、`is_recovered`、`trigger_time`、`recover_time`、`hash` 等）；服务标签候选 `tag:<标签名>` | `url`、`lifecycle`、`id` | `tags` | M3 随原型收口（`tags` 已命名，M4d 连接器核对） |

M3 交付时把各记录种类的目录从连接器导出为本表的机器可读版本，界面下拉与保存校验都读它，不再各自维护名单。
