# entity-identity Specification

## Purpose

定义平台实体 ID 的跨语言兼容算法：Go 实现必须与参考工程 Python 的 uuid.uuid5(json.dumps(..., ensure_ascii=False)) 逐字节一致，并以文档向量、转义向量与导出夹具交叉验证。

## Requirements

### Requirement: 实体 ID 按 UUIDv5 兼容算法计算

平台 SHALL 通过 `EntityID(workspace, environment, kind, key string) string` 计算实体 ID：将 `[workspace, environment, kind, key]` 按 Python `json.dumps(..., ensure_ascii=False)` 默认格式序列化（元素分隔符为 `", "`；字符串只转义 `"`、`\`、`\b`、`\f`、`\n`、`\r`、`\t`，其余 U+0000–U+001F 写成小写 `\u00xx`；U+0020 及以上字符含非 ASCII 原样输出，不做 Unicode 归一化），以 UTF-8 编码后拼接在 NAMESPACE_URL（`6ba7b811-9dad-11d1-80b4-00c04fd430c8`）的 16 字节之后做 SHA-1，取前 16 字节，设置版本位为 5、变体位为 RFC 4122，输出 32 位小写十六进制且不含连字符。`kind` 为实体类型短名。

#### Scenario: 七组兼容向量逐字节一致

- **WHEN** 以 `ymall`、`prod` 和 `docs/product/umodel-model.md` 第 7 节的 7 组 kind/key 调用 `EntityID`
- **THEN** 7 个结果与该表逐字节相同，其中 `service`/`yshop-mall` 为 `09b8876149a55f0ab669e7a37c861d48`

#### Scenario: 序列化输入固定

- **WHEN** 以 `ymall`、`prod`、`service`、`yshop-mall` 取序列化中间值
- **THEN** 结果为 `["ymall", "prod", "service", "yshop-mall"]`，含逗号后的空格

#### Scenario: 中文与转义字符与参考工程一致

- **WHEN** 以 `testdata/id-vectors.json` 列出的含中文、`"`、`\`、制表符、换行、`<> &`、U+2028、非 BMP 字符和控制字符的输入调用 `EntityID`
- **THEN** 每个结果与该文件记录的期望值逐字节相同，期望值由参考工程 `ymall_aiops/semantics.py` 的 `stable_id` 生成并注明生成命令

#### Scenario: 不沿用 Go 默认 JSON 转义

- **WHEN** key 含 `<`、`>`、`&`、U+2028、`\b` 或 `\f`
- **THEN** 结果仍与参考工程一致，序列化中不出现 `\u003c`、`\u2028`、`\u0008`、`\u000c`

#### Scenario: 输出格式固定

- **WHEN** 对任意输入调用 `EntityID`
- **THEN** 结果匹配 `^[0-9a-f]{32}$`，同一输入重复调用结果相同，四元组任一分量变化则结果不同

#### Scenario: 工作空间参与身份

- **WHEN** 以 `ymall-test` 替代 `ymall` 调用 `EntityID`
- **THEN** 结果与 `ymall` 下的值不同，且与 `testdata/aiops/graph.json` 中 `service_key` 为 `yshop-mall` 的服务实体 `__entity_id__` 相同
