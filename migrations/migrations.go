// Package migrations 内嵌版本化迁移脚本。SQL 内容与 docs/development/001-init.sql 保持
// 逐字节一致（docs/ 是人读的基线，migrations/ 是运行时真实执行来源）；两者由迁移器测试
// 断言一致，修改时必须同步更新。
package migrations

import (
	_ "embed"
)

//go:embed 001-init.sql
var initSQL string

// InitSQL 返回空库基线（user_version 0 → 1）的完整脚本，自带 BEGIN IMMEDIATE / COMMIT。
func InitSQL() string {
	return initSQL
}
