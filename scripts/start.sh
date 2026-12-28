#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [ ! -x "./bin/dev-assistant" ]; then
  echo "未找到可执行文件 bin/dev-assistant，请先运行 scripts/build.sh 构建。" >&2
  exit 1
fi

exec ./bin/dev-assistant
