# semantic-umodel-for-hutong

## uModel 同步平台

V1 采用 Go、Vue 3 和 SQLite。当前交付范围为产品设计、离线交互原型、数据库空库基线、平台接口契约，以及 M0 的实体 ID 算法、三层测试夹具与契约校验入口、M2 的 CMDB 纵向交付（后端任务管线与前端五页）。

- [产品概述](docs/product/00-product-overview.md) · [当前规则](docs/product/product-decisions.md) · [验收场景](docs/product/acceptance-scenarios.md)
- [打开原型](docs/product/prototype/index.html) · [开发文档](docs/development/README.md) · [运行文档检查](docs/development/05-testing-strategy.md) · [测试夹具](testdata/README.md)

```sh
make contract   # 原型回归、OpenAPI、contracts.py、空库 DDL、夹具摘要与凭据扫描
make test       # go test ./...
make web-check  # 前端检查：npm install、OpenAPI 类型生成+typecheck、vitest、vite build（scripts/ci.sh 末尾已接入）
```

## 前端 e2e（Playwright，本地执行，不进 CI）

```sh
npx --prefix web playwright install chromium   # 首次安装浏览器
make web-e2e                                   # 运行 web/e2e 七组用例
```

e2e 用 `page.route` mock `/api/v1/*`（[web/e2e/mock-api.ts](web/e2e/mock-api.ts)），不依赖真实 Go 服务与 CMDB 上游；覆盖登录/守卫回跳/登出、发现页（表单→测试连接→采集 202 轮询→七页签）、采集配置勾选保存（If-Match）、映射三条件头与 412、输入页试算与确认写入（confirm_workspace 拦截/Idempotency-Key 跳转）、运行详情 partial 横幅与 summary.readback、401 会话过期重登。真实端到端联调（含 ymall-test 真实回读）由 AC13 验收活动承担。

## AC13 全程界面操作验收路径（合并后执行）

管理员登录 → 设置页录入 observe.io 凭据 → 登记/激活 ymall-test → 发现页配置 CMDB 连接并测试连接 → 立即采集 → 采集配置勾选 7 台保存 → 映射配置核对预填并保存 → 输入页试算并核对结论条与写入内容 → 确认写入（输入目标工作空间名）→ RunDetail 核对 summary.readback 一致（matched，计划/回读数量相同）。
