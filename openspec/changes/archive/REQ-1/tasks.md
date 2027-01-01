# REQ-1 · Tasks

## 1. 契约与基线（M0）

- [x] 以 chore 提交入库 `.github/workflows/pr-checks.yml` 与 `.github/scripts/hulane-pr-checks.sh`，内容不改
- [x] 创建 `go.mod`（`github.com/hutong236/semantic-umodel-for-hutong`，go 1.27，无第三方依赖）
- [x] 用参考工程 `ymall_aiops/semantics.py` 的 `stable_id` 只读生成 `testdata/id-vectors.json`（7 组文档向量 + 中文、引号、反斜杠、制表符、换行、`<> &`、U+2028/U+2029、非 BMP、控制字符、分量变化），文件内注明等价生成命令
- [x] 先写 `internal/domain/id_test.go`，运行 `go test ./internal/domain` 确认因缺少实现失败
- [x] 实现 `internal/domain/id.go`：手写 Python 兼容序列化与 UUIDv5 派生，`go test ./internal/domain` 通过
- [x] 实现 `internal/testkit`：`Load`、`Expect`、清单校验；`fixture_test.go` 遍历四个清单并验证篡改一字节即失败
- [x] 编写 `docs/development/checks/export-fixtures.js`：vm 上下文加载原型，导出三层夹具与 `manifest.json`，断言文档期望，支持 `--check`；`make fixtures` 连续两次无差异
- [x] 编写 `docs/development/checks/scan-fixtures.js` 凭据扫描，`testdata/` 零命中
- [x] 编写 `testdata/README.md`（来源、脱敏、事件列、再生成、A-01 两套、原始层可用性、已知差异）与 `testdata/third/README.md`
- [x] `openapi.yaml`：`FieldOwner` 按 `mode` 以 `oneOf` 分支，新增 `FieldFallback`，`Composition.fields` 写明 `'*'` 语义
- [x] `contracts.py`：新增 `FieldOwner` 六个反例与五个正例，`Invalid cases rejected: 14`，`Prototype default rules: 12` 不变
- [x] `prototype.test.js`：新增 ID-01 七组向量用例，9/9 通过
- [x] 根目录 `Makefile`：`contract`、`fixtures`、`test`、`openapi` 目标；`docs/development/checks/requirements.txt`；可执行 `scripts/ci.sh`；`.gitignore` 补 `node_modules/`
- [x] 写定 `docs/product/derived-rules.md` 四张清单并逐项标注落点；`09-contract-alignment.md`、`model-adaptation.md`、`product-decisions.md` 链接到它
- [x] README 决策表四项 M0 结论；`08-capacity-design.md` 发布演练指标目标；`05-testing-strategy.md` 补入口；计划文档勾选 M0 复选框
- [x] 建立 `openspec/`：归档 `proposal.md`、`spec-delta.md`、`decisions.md`、`tasks.md`，合并四个能力主规格，`openspec validate --specs` 通过

## 2. 验证

- [x] `go test ./...`、`go test ./internal/domain -run TestEntityID -v`、`go test ./internal/testkit -v` 通过
- [x] `make fixtures && git status --porcelain testdata` 无输出
- [x] `make contract` 退出码 0，输出含 `Prototype default rules: 12`、`SQLite constraints: 33`、`user_version: 1`
- [x] `python3 docs/development/checks/contracts.py`、`node --test docs/development/checks/prototype.test.js`（9/9）、`python3 -m openapi_spec_validator docs/development/openapi.yaml`、`npx --yes @redocly/cli lint docs/development/openapi.yaml` 通过
- [x] `bash scripts/ci.sh` 通过
- [x] 按逻辑分组提交，`git add` 与 `git commit` 分开执行，`git status` 干净
