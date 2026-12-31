#!/usr/bin/env bash
# 本地与 PR 检查共用的入口（.github/scripts/hulane-pr-checks.sh 先执行本脚本，再执行 go test ./...）。
# 安装文档与契约检查的 Python 依赖，然后执行 make contract 与 Go 测试。从仓库根目录执行：bash scripts/ci.sh
# 不运行依赖 Playwright 的 docs/development/checks/browser.py。
set -euo pipefail

cd "$(dirname "$0")/.."

# --prefix "$HOME/.local" 而不是 --user：GitHub ubuntu-latest 的系统 Python 带 PEP 668 EXTERNALLY-MANAGED 标记，
# pip 只对 --root/--target/--prefix/--dry-run --report 跳过该检查；~/.local 下的 site-packages 就是默认用户 site 目录，
# 在 sys.path 上先于 /usr/lib/python3/dist-packages。
# --ignore-installed：pip 即使带 --prefix 也会对照已安装包决定是否卸载；pydantic 要求 typing-extensions>=4.16 时，
# pip 会尝试卸载 Debian 安装的 typing_extensions 4.15.0，该包无 RECORD 文件，以 uninstall-no-record-file 失败。
# 该开关让 pip 不对照已安装包、不卸载任何东西，把 requirements 及其完整依赖集全部装进 --prefix 目录，新版本遮蔽系统版本。
python3 -m pip install --prefix "$HOME/.local" --ignore-installed -r docs/development/checks/requirements.txt
# CI 已安装 openapi-spec-validator，make contract 不允许回退到 @redocly/cli
export OPENAPI_VALIDATOR_REQUIRED=1

make contract
go test ./...
