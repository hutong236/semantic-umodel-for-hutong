#!/usr/bin/env bash
# 本地与 PR 检查共用的入口（.github/scripts/hulane-pr-checks.sh 先执行本脚本，再执行 go test ./...）。
# 安装文档与契约检查的 Python 依赖，然后执行 make contract 与 Go 测试。从仓库根目录执行：bash scripts/ci.sh
# 不运行依赖 Playwright 的 docs/development/checks/browser.py。
set -euo pipefail

cd "$(dirname "$0")/.."

# --target 而不是 --user：GitHub ubuntu-26.04 runner 的系统 Python 带 PEP 668 EXTERNALLY-MANAGED 标记，
# pip 只对 --root/--target/--dry-run --report 等安装到当前环境之外的选项跳过该检查（pip install.py：target_dir is not None 时不调用 check_externally_managed）。
# --target "$(python3 -m site --user-site)"：落点按构造就是当前解释器的用户 site 目录，在 sys.path 上先于 /usr/lib/python3/dist-packages；
# 不硬编码 ~/.local，也不依赖 pip 前缀安装的 scheme——Debian 的 sysconfig-debian-schemes 补丁让 get_preferred_scheme('prefix')
# 返回 posix_local，按该 scheme 安装到 ~/.local 的包落在 ~/.local/local/lib/python3.14/dist-packages，该目录不在 sys.path 上，随后 import 失败。
# --ignore-installed：不对照已安装包、不卸载任何东西，把 requirements 的完整闭包装进 target，新版本遮蔽系统版本。
# 返工第 2 轮在 pip 前缀安装（指向 ~/.local）下需要它：pip 对照已安装包后尝试卸载 Debian 的 typing_extensions 4.15.0（pydantic 要求 typing-extensions>=4.16），
# 该包无 RECORD 文件，以 uninstall-no-record-file 失败。pip 对 --target 本身也会设置 ignore_installed，这里显式写出以表明意图。
python3 -m pip install --target "$(python3 -m site --user-site)" --ignore-installed -r docs/development/checks/requirements.txt
# 快速失败：安装后立刻导入并打印解释器与落点。失败说明当前解释器的用户 site 不在 sys.path（venv、PYTHONNOUSERSITE、-s），
# 请改为把 requirements 装入当前解释器环境。
python3 -c 'import sys, jsonschema, yaml, openapi_spec_validator; print("python:", sys.executable); print("deps:", openapi_spec_validator.__file__)'
# CI 已安装 openapi-spec-validator，make contract 不允许回退到 @redocly/cli
export OPENAPI_VALIDATOR_REQUIRED=1

make contract
go test ./...

# M2b：前端检查进 CI（npm install + OpenAPI 类型生成 + typecheck + vitest + build；Playwright e2e 只在本地跑）。
make web-check
