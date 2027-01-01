# mapping-engine Specification

## Purpose

定义统一结构映射配置的执行（模型适配第 3 节）：实体映射（含 `'*'` 默认与「不转换」）、业务键规则、字段映射候选路径与关系映射，转换代码不含写死对应；转换预览只读；保存映射按当前模型与字段目录校验，错误阻止保存、警告允许保存。

## Requirements

### Requirement: 转换按映射配置执行且不含写死对应

Convert SHALL 按统一结构的映射配置执行：实体映射（含 `'*'` 默认条目与「不转换」）、业务键规则（template/paths/const，paths 按顺序取第一个有值，0 与 false 有值）、字段映射（候选路径，目标字段必须为当前模型声明的字段）、关系映射（CMDB 关系类型到模型关系元素及 attrs 模板）；合法端点组合 SHALL 从模型关系元素推导；转换代码 SHALL NOT 携带写死的字段对应。

#### Scenario: C-01 固定样本逐字段一致

- **WHEN** 以 testdata/snapshot/cmdb.json、默认 selection（include_device_ids 54,59,60,55,56,57,58）与 aiops 默认映射执行 Convert，时钟取夹具 collected_at
- **THEN** 结果为 []int{7,7,1}，候选与 testdata/aiops/convert/cmdb.json 逐字段一致，含 7 条字段取值警告与 ymall-test 工作空间实体 ID

#### Scenario: 必填字段缺失阻断

- **WHEN** mock 数据中应用 54 号的 field_values.app_code 无值后执行试算或正式任务
- **THEN** 报必填错误并指明设备与字段，本轮不合成、不写入，远端写入数为 0

#### Scenario: 可选文本缺失写空字符串

- **WHEN** 54 号的 owner、department 与 59 号的 hostname、ip_address 无值
- **THEN** 按模型声明字段写入空字符串且不产生警告

#### Scenario: 关系跳过分类

- **WHEN** 关系另一端不在同步范围、类型未映射或端点组合不合法
- **THEN** 该边不输出并按原因计入跳过清单；两端均不在范围内的不记提示

#### Scenario: 同键异设备阻断

- **WHEN** 两台不同设备映射出同类型同业务键
- **THEN** 转换阻断并列出双方设备 ID，不静默合并

### Requirement: 转换预览只读

POST S/preview SHALL 以传入的 snapshot_id、selection、mapping 执行转换，最多返回 20 个例子与逐记录命中/跳过原因，且 SHALL NOT 写配置、快照或产生远端请求。

#### Scenario: 预览不改持久状态

- **WHEN** 以与已保存配置不同的草稿 mapping 调用 preview
- **THEN** 返回按草稿计算的预览，config_versions 与 snapshots 无任何变化

### Requirement: 映射配置保存校验

保存映射 SHALL 校验目标实体类型/字段/关系元素在当前模型中、必填字段已配候选路径、候选路径写法符合字段目录、模板占位符在目录白名单内；错误阻止保存，警告允许保存。

#### Scenario: 非法候选路径告警

- **WHEN** 保存自定义字段候选路径缺 `field_values.` 前缀或根字段带前缀的配置
- **THEN** 返回警告并说明正确写法；路径在设备上一条都取不到时按字段取值警告报告
