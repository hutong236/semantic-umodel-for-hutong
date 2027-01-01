# REQ-1 · M0 契约与基线

## Why

用户请求「按文档和原型实现新产品开发和测试。当前测试环境 observe.io 也是可用的」。全量产品 uModel 同步平台 V1（Go + Vue 3 + SQLite）按 `docs/development/04-roadmap.md` 的 M0–M6 逐里程碑交付。M0 要先建立可重复的基准：实体 ID 算法、三层测试夹具与独立期望值、契约校验的单一入口、派生规则清单与四项决策结论。没有这些基线，后续里程碑的 Go 实现无法证明与原型和参考工程逐字节一致。

本单不含 M1+ 的存储、会话、连接器与页面，不做任何网络调用，不新增 `internal/domain` 第 2.1 节的核心接口类型（随 M2 首个消费者落地）。

## What（Gate A 已批准的规划）

| # | 交付 | 落点 |
|---|---|---|
| 1 | `EntityID(workspace, environment, kind, key string) string`：复刻 Python `uuid.uuid5(NAMESPACE_URL, json.dumps([...], ensure_ascii=False)).hex`，手写序列化，不用 `encoding/json` | `internal/domain/id.go`、`id_test.go` |
| 2 | 测试辅助：`Load(t, name) Fixture`（清单校验后读取 `testdata/`）、`Expect(t, got, want any)`、清单摘要测试 | `internal/testkit/` |
| 3 | 夹具导出脚本与三层夹具：原型快照、各来源转换结果、最终图，每目录带 `manifest.json`；期望值取自文档并由脚本断言；`id-vectors.json` 由参考工程 `stable_id` 生成 | `docs/development/checks/export-fixtures.js`、`testdata/`、`make fixtures` |
| 4 | 派生规则清单：派生函数注册名、`FieldOwner` 各 `mode` 的属性与 `'*'` 通配、`derivedRelations[]` 目标形状、字段目录，逐项标注「契约已约束」或「M3 随原型收口」 | `docs/product/derived-rules.md` |
| 5 | 契约收紧：`FieldOwner` 以 `oneOf` 按 `mode` 分支，新增 `FieldFallback`（只允许一层）；`contracts.py` 加六个反例与五个正例；`prototype.test.js` 加 ID-01 用例（8 → 9） | `docs/development/openapi.yaml`、`checks/contracts.py`、`checks/prototype.test.js` |
| 6 | `make contract`（原型回归 → OpenAPI 结构 → `contracts.py` → 空库 DDL → 夹具摘要与凭据扫描）、`make fixtures`、`make test`；`requirements.txt`；可执行的 `scripts/ci.sh`；不创建顶层 `tests/`、`pyproject.toml`、`pytest.ini` | 根目录 `Makefile`、`scripts/ci.sh`、`docs/development/checks/requirements.txt` |
| 7 | 决策记录：README 决策表四项 M0 结论；`08-capacity-design.md` 发布演练现场指标目标；三份文档链接到派生规则清单；测试策略补入口；计划文档勾选 M0 复选框 | `docs/development/README.md`、`08-capacity-design.md`、`05-testing-strategy.md`、`09-contract-alignment.md`、`docs/product/model-adaptation.md`、`product-decisions.md`、计划文档 |
| 8 | 规格基线：本目录的决策历史与四个能力的主规格 | `openspec/` |

## 六条范围决定（Planner 默认建议，Gate A 批准时接受）

| # | 问题 | 决定 |
|---|---|---|
| 1 | `derivedRelations[]` 参数化形状未定 | M0 只把结论写入 `derived-rules.md`：`src`/`dst` 各带 `entityType` 与键来源（模板或本轮该类型候选键），`when.keyIn`/`when.needs` 引用根参数名，`attrs` 为 `ValueRule` 映射，端点按模型关系元素校验；M0 不改 schema，契约与原型 `membership()` 在 M3 收口 |
| 2 | `Composition` 根参数 `serviceKeys`/`aliases`/`applicationCmdbId` 为显式属性 | 登记为 M3 契约变更（泛化为 `params`），M0 不改；模板变量命名空间同一决定 |
| 3 | `perSource` 取值约定 | 清单写定「按目标字段同名从各来源的完整候选读取」，原型在 M3 泛化 |
| 4 | A-01 第二套 1,058 条原始事件未落盘 | 仅登记期望值 536/524，标注「输入不可用，M4d 补齐」 |
| 5 | 最小协议样例是否纳入 M0 | 不纳入，只在 `testdata/README.md` 登记原始层可用性 |
| 6 | CI 从 PyPI 安装三个 Python 包 | 接受 |

## 风险

敏感数据进入仓库：夹具只从仓库内已脱敏的 `data.js` 派生，不导出任何原始响应；进入仓库前经凭据扫描。契约变更会拒绝此前可通过的 `FieldOwner` 配置，当前无存储配置与 API 消费者。CI 依赖 runner 从 PyPI 安装 PyYAML、jsonschema、openapi-spec-validator。
