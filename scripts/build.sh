#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

export PATH="$PATH:/usr/local/go/bin"
export GOPROXY=https://goproxy.cn,direct

SKIP_WEB=0
for arg in "$@"; do
  case "$arg" in
    --skip-web)
      SKIP_WEB=1
      ;;
    -h|--help)
      echo "用法：$0 [--skip-web]"
      echo "  默认先构建 web 前端（pnpm install --frozen-lockfile && pnpm build），再编译内嵌前端的 Go 二进制。"
      echo "  --skip-web  跳过前端构建，直接编译后端（要求 web/dist 已存在）。"
      exit 0
      ;;
    *)
      echo "未知参数：$arg" >&2
      echo "用法：$0 [--skip-web]" >&2
      exit 2
      ;;
  esac
done

if [ "$SKIP_WEB" -eq 0 ]; then
  (
    cd "$ROOT_DIR/web"
    pnpm install --frozen-lockfile
    pnpm build
  )
elif [ ! -f "$ROOT_DIR/web/dist/index.html" ]; then
  echo "错误：使用了 --skip-web，但找不到 $ROOT_DIR/web/dist/index.html。" >&2
  echo "请先不带 --skip-web 运行 scripts/build.sh 以构建前端。" >&2
  exit 1
fi

mkdir -p "$ROOT_DIR/bin"
go build -o bin/dev-assistant ./cmd/dev-assistant

echo "构建完成，二进制路径：$ROOT_DIR/bin/dev-assistant"
