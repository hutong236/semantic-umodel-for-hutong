# 从仓库根目录执行。
#   make contract  契约校验的单一入口：原型离线回归、OpenAPI 结构、contracts.py、空库 DDL、夹具摘要与凭据扫描
#   make fixtures  从离线原型重新导出 testdata/ 三层夹具
#   make test      Go 测试
#   make openapi   只做 OpenAPI 结构校验
#   make web-check 前端检查：npm ci（按 lockfile 安装）、OpenAPI 类型生成+typecheck、vitest、vite build
PYTHON ?= python3
NODE ?= node
SQLITE3 ?= sqlite3
CHECKS := docs/development/checks
OPENAPI := docs/development/openapi.yaml

.PHONY: contract fixtures test openapi web-check web-e2e

contract:
	@echo "== 1/5 原型离线回归"
	$(NODE) --test $(CHECKS)/prototype.test.js
	@echo "== 2/5 OpenAPI 结构校验"
	$(MAKE) --no-print-directory openapi
	@echo "== 3/5 契约 schema、示例、SQLite 约束、原型默认规则与链接"
	$(PYTHON) $(CHECKS)/contracts.py
	@echo "== 4/5 空库 DDL 核验（期望 ok、无外键违规、user_version 1）"
	@$(SQLITE3) -bail :memory: '.read docs/development/001-init.sql' 'PRAGMA integrity_check;' 'PRAGMA foreign_key_check;' 'PRAGMA user_version;' | awk '\
		NR == 1 { if ($$0 != "ok") { print "SQLite integrity_check: " $$0; bad = 1; exit 1 } print "SQLite integrity_check: ok"; next } \
		/^[0-9]+$$/ { version = $$0; next } \
		{ print "SQLite foreign_key_check 违规: " $$0; bad = 1 } \
		END { if (version != "1") { print "SQLite user_version 应为 1，实际 " (version == "" ? "无输出" : version); exit 1 } \
		      if (bad) exit 1; print "SQLite user_version: 1" }'
	@echo "== 5/5 夹具摘要与凭据扫描"
	$(NODE) $(CHECKS)/export-fixtures.js --check
	$(NODE) $(CHECKS)/scan-fixtures.js

# CI 由 scripts/ci.sh 安装 openapi-spec-validator 并设置 OPENAPI_VALIDATOR_REQUIRED，不允许回退；
# 本地未安装时回退到 @redocly/cli lint（需要网络下载一次）。
openapi:
	@if $(PYTHON) -c 'import openapi_spec_validator' 2>/dev/null; then \
		$(PYTHON) -m openapi_spec_validator $(OPENAPI) && echo "OpenAPI structure: valid (openapi-spec-validator)"; \
	elif [ -n "$$OPENAPI_VALIDATOR_REQUIRED" ]; then \
		echo '未安装 openapi-spec-validator，请先执行 python3 -m pip install --target "$$(python3 -m site --user-site)" --ignore-installed -r $(CHECKS)/requirements.txt' >&2; exit 1; \
	else \
		echo "未安装 openapi-spec-validator，回退 @redocly/cli lint；CI 必须安装该包（见 scripts/ci.sh）" >&2; \
		npx --yes @redocly/cli lint $(OPENAPI); \
	fi

fixtures:
	$(NODE) $(CHECKS)/export-fixtures.js

test:
	go test ./...

web-check:
	npm --prefix web ci
	npm --prefix web run typecheck
	npm --prefix web run test
	npm --prefix web run build

# M2b：Playwright e2e 只在本地跑（不进 CI，browser.py 先例）。
# 首次需要：npx --prefix web playwright install chromium
web-e2e:
	npm --prefix web run e2e
