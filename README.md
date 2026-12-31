# semantic-umodel-for-hutong

## uModel 同步平台

V1 采用 Go、Vue 3 和 SQLite。当前交付范围为产品设计、离线交互原型、数据库空库基线、平台接口契约，以及 M0 的实体 ID 算法、三层测试夹具与契约校验入口。

- [产品概述](docs/product/00-product-overview.md) · [当前规则](docs/product/product-decisions.md) · [验收场景](docs/product/acceptance-scenarios.md)
- [打开原型](docs/product/prototype/index.html) · [开发文档](docs/development/README.md) · [运行文档检查](docs/development/05-testing-strategy.md) · [测试夹具](testdata/README.md)

```sh
make contract   # 原型回归、OpenAPI、contracts.py、空库 DDL、夹具摘要与凭据扫描
make test       # go test ./...
```
