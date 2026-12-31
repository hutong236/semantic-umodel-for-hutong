#!/usr/bin/env bash
# 本地与 PR 检查共用的入口（.github/scripts/hulane-pr-checks.sh 先执行本脚本，再执行 go test ./...）。
# 安装文档与契约检查的 Python 依赖，然后执行 make contract 与 Go 测试。从仓库根目录执行：bash scripts/ci.sh
# 不运行依赖 Playwright 的 docs/development/checks/browser.py。
set -euo pipefail

cd "$(dirname "$0")/.."

python3 -m pip install --user -r docs/development/checks/requirements.txt
# CI 已安装 openapi-spec-validator，make contract 不允许回退到 @redocly/cli
export OPENAPI_VALIDATOR_REQUIRED=1

make contract
go test ./...
