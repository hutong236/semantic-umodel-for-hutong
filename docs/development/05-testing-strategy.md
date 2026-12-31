# 05 · 测试策略与证据

## 文档和原型回归

在仓库根目录执行。Node 使用内置测试运行器，`contracts.py` 也调用它读取原型默认配置。Python 只用于文档工具，需要带 STRICT 和 JSON 函数的 SQLite、PyYAML、jsonschema、openapi-spec-validator。浏览器检查另需 Playwright 及 Chromium。脚本不访问业务系统。

```sh
node --test docs/development/checks/prototype.test.js
python3 -m openapi_spec_validator docs/development/openapi.yaml
python3 docs/development/checks/contracts.py
python3 docs/development/checks/browser.py
```

| 层级 | 负责方与输入 | 断言与证据 |
|---|---|---|
| 离线规则 | 产品与前端，固定快照和补充夹具 | 两套模型的精确计数、别名、服务可达性、字段证据、端点去重、空关系、缺失与恢复优先 |
| 契约 | 后端，空库 DDL 与 OpenAPI | 示例可解析，反例被拒，条件头与权限完整，外键、目标切换、快照回滚、历史冻结和异常核查约束生效，原型两套模型的默认映射与合成规则符合契约（见 [09 对齐](09-contract-alignment.md)） |
| 浏览器 | 前端，离线演示 | 所有来源页面无脚本异常，历史切换不串目标，故障轮次不推进基线，补充样本独立 |
| Go 单测与集成 | 后端，模拟 HTTP、可控时钟、临时文件库 | 跑 [F-01 至 F-14](04-roadmap.md)，覆盖超时、重复页、重启、磁盘不足、并发和幂等，观察上游实际请求序列 |
| 真实回读 | 运维与测试，授权隔离目标 | 校验 UUID、端点、首次观测保留、空值语义、模型兼容和重复 Update。记录版本、窗口、脱敏回执及残留差异 |

## 发布基准

每个失败都须能定位到目标、来源和步骤。错误写入、失败推进游标、权限绕过、秘密泄漏或无法恢复任一项阻断发布。交付报告分别记录通过、失败、未执行。用 [场景表](../product/acceptance-scenarios.md) 固定样本来源，保留配置修订和不含凭据的输出摘要。真实当前事件与依赖聚合仍需采样验证。
