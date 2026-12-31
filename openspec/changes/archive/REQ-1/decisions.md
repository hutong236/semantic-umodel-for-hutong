# REQ-1 · 决策记录

按时间顺序记录本单的裁定。Gate A 于 2027-01-01 批准，六条待确认事项按 Planner 默认建议执行。

| # | 事项 | 裁定 | 依据 |
|---|---|---|---|
| 1 | 范围 | 只做 M0「契约与基线」：不含 M1+ 的存储、会话、连接器与页面，不做网络调用，不新增 `internal/domain` 第 2.1 节核心接口类型 | 用户请求与 `04-roadmap.md` 的里程碑划分 |
| 2 | 实体 ID 序列化 | 手写 Python `json.dumps(ensure_ascii=False)` 兼容序列化，禁用 `encoding/json`（它会转义 `< > &` 与 U+2028）；算法与参考工程 `jsoncompat.go`/`hash.go` 的纯函数一致，不依赖该路径 | `umodel-model.md` 第 7 节、七组向量 7/7 一致 |
| 3 | Go 1.27 标准库 | 版本位与变体位按 RFC 9562 手工设置；标准库 `uuid` 用于解析 NAMESPACE_URL 与承载 16 字节，无 v5 派生函数 | modern-go-guidelines `stdlib_uuid` |
| 4 | JSON 解码 | 测试辅助的新 JSON 代码用 `encoding/json/v2` | modern-go-guidelines `json_v2` |
| 5 | 测试辅助命名 | 计划中的 `fixture(...)`/`expect(...)` 跨包使用，必须导出；Go 不允许函数与类型同名，故为 `testkit.Load`（返回 `Fixture`）与 `testkit.Expect` | 计划文档 Interfaces 行 |
| 6 | 夹具来源 | 只从仓库内已脱敏的 `data.js`/`business-fixture.js` 派生；不导出 `/tmp/*-probe` 的任何原始响应（决定 5） | Gate A 已知风险 1 |
| 7 | 期望值来源 | `expected.json` 抄自产品文档，导出脚本逐一断言引擎输出等于文档期望；未在文档出现的数字（如补充样本的告警转换计数）只进清单记录数，不列为期望值 | 规格 `test-fixtures` |
| 8 | 清单记录数 | `records` 定义为文件顶层每个数组的长度，而非单一整数；摘要按文件字节 SHA-256 计算 | 规格要求「记录数」可校验 |
| 9 | 补充样本第 1 层 | `testdata/aiops-business/snapshot.json` 只记录相对默认快照追加的事件与标签组合，第 1 层默认快照保持模型无关、单份保存 | 避免重复保存整份快照 |
| 10 | `derivedRelations[]` | M0 只写结论，不改 schema；契约与原型 `membership()` 在 M3 收口 | 待确认事项 1 |
| 11 | `Composition` 根参数 | 登记为 M3 契约变更（泛化为 `params`），M0 不改；模板变量命名空间同一决定 | 待确认事项 2 |
| 12 | `perSource` | 清单写定「按目标字段同名从各来源的完整候选读取」，原型在 M3 泛化 | 待确认事项 3 |
| 13 | A-01 两套 | 1,056 条有输入（`snapshot/alert.json`）；1,058 条只登记 536/524，标注 M4d 补齐输入 | 待确认事项 4 |
| 14 | CI 依赖 | `scripts/ci.sh` 用 `python3 -m pip install --prefix "$HOME/.local" --ignore-installed -r docs/development/checks/requirements.txt` 安装三个包。`--prefix "$HOME/.local"`：GitHub `ubuntu-latest` 的系统 Python 3.14（run 53021228831 下载的是 `cp314` wheel）带 PEP 668 `EXTERNALLY-MANAGED` 标记，pip 只对 `--root`、`--target`、`--prefix`、`--dry-run --report` 跳过检查，初版的 `--user` 会在远端 PR 检查以 `externally-managed-environment` 失败（本机 anaconda Python 无该标记，本地跑通是假阴性）；该安装位置就是默认用户 site 目录，在 `sys.path` 上先于 `/usr/lib/python3/dist-packages`，不用 `--break-system-packages`（旧 pip 不识别）也不依赖 venv。`--ignore-installed`：pip 即使带 `--prefix` 仍会对照已安装包决定是否卸载，`pydantic` 要求 `typing-extensions>=4.16.0` 时会尝试卸载 Debian 安装的 `typing_extensions` 4.15.0，该包无 RECORD 文件，以 `uninstall-no-record-file` 失败；该开关让 pip 不对照已安装包、不卸载任何东西，把 requirements 及其完整依赖集全部装进 `--prefix` 目录，新版本在用户 site 中遮蔽 Debian 版本。`make contract` 在 CI 设置 `OPENAPI_VALIDATOR_REQUIRED=1`，不允许回退 `@redocly/cli`；本地未安装时允许回退 | 待确认事项 6；返工第 1 轮 Reviewer Blocker；返工第 2 轮 远端 CI run 53021228831：`uninstall-no-record-file`（Debian `typing_extensions` 4.15.0 无 RECORD） |
| 15 | 顶层 `tests/` 陷阱 | 不创建顶层 `tests/`、`pyproject.toml`、`pytest.ini`，避免 PR 脚本触发 pytest 探测 | Gate A 已知风险 4 |
| 16 | 凭据扫描 | 以 `scan-fixtures.js` 扫描 `testdata/` 全部文件，模式清单只放在脚本内，`testdata/README.md` 不重复列出以免自触发 | 规格 `test-fixtures` 凭据场景 |
| 17 | 计划文档复选框 | M0 小节实际有六个复选框（brief 写四个），全部由本单完成，全部勾选 | 本单交付范围 |
