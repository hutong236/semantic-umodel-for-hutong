#!/usr/bin/env bash
# 本地与 PR 检查共用的入口（.github/scripts/hulane-pr-checks.sh 先执行本脚本，再执行 go test ./...）。
# 安装文档与契约检查的 Python 依赖，然后执行 make contract 与 Go 测试。从仓库根目录执行：bash scripts/ci.sh
# 不运行依赖 Playwright 的 docs/development/checks/browser.py。
set -euo pipefail

cd "$(dirname "$0")/.."

# 用 --prefix 而不是 --user：GitHub ubuntu-latest 的系统 Python 带 PEP 668 EXTERNALLY-MANAGED 标记，
# pip 只对 --root/--target/--prefix/--dry-run --report 跳过该检查；~/.local 下的 site-packages 就是默认用户 site 目录。
python3 -m pip install --prefix "$HOME/.local" -r docs/development/checks/requirements.txt
# CI 已安装 openapi-spec-validator，make contract 不允许回退到 @redocly/cli
export OPENAPI_VALIDATOR_REQUIRED=1

make contract
go test ./...
