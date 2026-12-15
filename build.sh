#!/usr/bin/env bash
# SERIES cross-platform release builder.
#
# The default mode builds one target and embeds the already-exported frontend.
# `./build.sh --release` builds and packages all supported desktop/server targets.
#
# Environment variables:
#   SERIES_TARGET_OS=linux             One target OS in single-target mode.
#   SERIES_TARGET_ARCH=amd64           One target arch in single-target mode.
#   SERIES_TARGETS=linux/amd64,...     Comma-separated targets for multi-target mode.
#   SERIES_BUILD_VERSION=v0.4.0        Optional release version for the binary and archive name.
#   SERIES_OUTPUT=/path/to/series       Explicit binary path in single-target mode.
#   SERIES_OUTPUT_DIR=dist             Directory for default binary paths.
#   SERIES_PACKAGE=1                   Create a zip archive for each target.
#   SERIES_PACKAGE_DIR=dist            Directory for release archives.
#   SERIES_COMPRESS=off                UPX mode for non-macOS targets: off, auto, or required.
#   SERIES_UPX_ARGS="--best --lzma"    Arguments passed to UPX.
#   SERIES_SKIP_FRONTEND=1             Reuse server/webui/dist (for CI artifact builds).
#   SERIES_SKIP_NPM_CI=1               Skip npm ci while rebuilding the frontend.
#   SERIES_GOSUMDB=sum.golang.org      Go checksum database.
set -euo pipefail

cd "$(cd "$(dirname "$0")" && pwd)"

info() { printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok() { printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn() { printf '\033[33m[!]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
用法：
  ./build.sh                         编译当前系统当前架构
  ./build.sh --target linux/amd64   编译一个指定目标
  ./build.sh --release               编译并打包全部支持的目标

选项：
  --release              构建 Linux、macOS、Windows 的 amd64/arm64 目标并生成 zip
  --target OS/ARCH       设置单个目标，例如 windows/amd64
  --upx                  强制压缩非 macOS 目标，macOS 目标跳过 UPX
  --no-compress          不使用 UPX，仅使用 Go linker 裁剪并压缩 zip
  --help                 显示帮助

多目标列表可通过 SERIES_TARGETS 覆盖，例如：
  SERIES_TARGETS=linux/amd64,windows/amd64 ./build.sh --release
EOF
}

RELEASE_TARGETS_DEFAULT="windows/amd64,windows/arm64,darwin/arm64,darwin/amd64,linux/arm64,linux/amd64"
SERIES_RELEASE="${SERIES_RELEASE:-0}"
SERIES_COMPRESS="${SERIES_COMPRESS:-off}"
SERIES_PACKAGE="${SERIES_PACKAGE:-0}"

while [ "$#" -gt 0 ]; do
  case "$1" in
    --release)
      SERIES_RELEASE=1
      SERIES_PACKAGE=1
      shift
      ;;
    --target)
      [ "$#" -ge 2 ] || die "--target 需要 OS/ARCH 参数"
      target_arg="$2"
      case "$target_arg" in
        */*)
          SERIES_TARGET_OS="${target_arg%%/*}"
          SERIES_TARGET_ARCH="${target_arg##*/}"
          SERIES_TARGETS="$target_arg"
          ;;
        *) die "目标必须是 OS/ARCH，例如 linux/amd64" ;;
      esac
      shift 2
      ;;
    --no-compress)
      SERIES_COMPRESS=0
      shift
      ;;
    --upx)
      SERIES_COMPRESS=required
      shift
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *) die "未知参数：$1（使用 --help 查看用法）" ;;
  esac
done

command -v go >/dev/null 2>&1 || die "未检测到 Go（项目需要 Go 1.26 或更高版本）"

SERIES_GOSUMDB="${SERIES_GOSUMDB:-sum.golang.org}"
SERIES_BUILD_VERSION="${SERIES_BUILD_VERSION:-}"
# Release tags are commonly passed as v0.4.0; keep the binary version consistent.
SERIES_BUILD_VERSION="${SERIES_BUILD_VERSION#v}"
SERIES_OUTPUT_DIR="${SERIES_OUTPUT_DIR:-dist}"
SERIES_PACKAGE_DIR="${SERIES_PACKAGE_DIR:-$SERIES_OUTPUT_DIR}"
SERIES_UPX_ARGS="${SERIES_UPX_ARGS:---best --lzma}"

if [ "${SERIES_RELEASE}" = "1" ]; then
  SERIES_TARGETS="${SERIES_TARGETS:-$RELEASE_TARGETS_DEFAULT}"
else
  SERIES_TARGET_OS="${SERIES_TARGET_OS:-$(GOSUMDB="$SERIES_GOSUMDB" go env GOOS)}"
  SERIES_TARGET_ARCH="${SERIES_TARGET_ARCH:-$(GOSUMDB="$SERIES_GOSUMDB" go env GOARCH)}"
  SERIES_TARGETS="${SERIES_TARGETS:-${SERIES_TARGET_OS}/${SERIES_TARGET_ARCH}}"
fi

# Reject invalid targets before installing dependencies or exporting the UI.
IFS=',' read -r -a raw_targets <<< "$SERIES_TARGETS"
[ "${#raw_targets[@]}" -gt 0 ] || die "SERIES_TARGETS 不能为空"
supported_targets="$(GOSUMDB="$SERIES_GOSUMDB" go tool dist list)" || die "无法读取 Go 支持的构建目标"
targets=()
for target in "${raw_targets[@]}"; do
  target="${target//[[:space:]]/}"
  [ -n "$target" ] || continue
  case "$target" in
    /*|*/|*/*/*) die "无效目标：${target}（必须是 OS/ARCH）" ;;
    */*) ;;
    *) die "无效目标：${target}（必须是 OS/ARCH）" ;;
  esac
  case "${target%%/*}" in
    linux|darwin|windows) ;;
    *) die "不支持的系统：${target%%/*}（支持 linux、darwin、windows）" ;;
  esac
  case $'\n'"$supported_targets"$'\n' in
    *$'\n'"$target"$'\n'*) targets+=("$target") ;;
    *) die "当前 Go 不支持构建目标：${target}" ;;
  esac
done
[ "${#targets[@]}" -gt 0 ] || die "SERIES_TARGETS 不能为空"

if [ "${SERIES_SKIP_FRONTEND:-0}" = "1" ]; then
  [ -d server/webui/dist ] || die "SERIES_SKIP_FRONTEND=1 但 server/webui/dist 不存在"
else
  command -v npm >/dev/null 2>&1 || die "未检测到 npm（前端静态构建需要 Node.js/npm）"
  command -v rsync >/dev/null 2>&1 || die "未检测到 rsync"
  info "构建前端静态资源"
  if [ "${SERIES_SKIP_NPM_CI:-0}" != "1" ]; then
    (cd web && HUSKY=0 npm ci --include=dev)
  fi
  (cd web && npm run build:static)
  info "同步前端资源到 server/webui/dist"
  mkdir -p server/webui/dist
  rsync -a --delete web/out/ server/webui/dist/
fi

compress_binary() {
  binary="$1"
  goos="$2"
  case "$SERIES_COMPRESS" in
    0|off|false|none)
      info "跳过 UPX：$binary"
      return 0
      ;;
    auto|required|true|1) ;;
    *) die "SERIES_COMPRESS 必须是 off、auto 或 required" ;;
  esac

  if [ "$goos" = "darwin" ]; then
    warn "macOS 目标跳过 UPX，保留原始可执行文件：$binary"
    return 0
  fi

  if ! command -v upx >/dev/null 2>&1; then
    if [ "$SERIES_COMPRESS" = "required" ]; then
      die "SERIES_COMPRESS=required 但未检测到 upx"
    fi
    warn "未检测到 upx，保留 linker 压缩结果：$binary"
    return 0
  fi

  before=$(wc -c < "$binary" | tr -d ' ')
  upx_args="$SERIES_UPX_ARGS"
  # shellcheck disable=SC2086
  if ! upx $upx_args -- "$binary"; then
    if [ "$SERIES_COMPRESS" = "required" ]; then
      die "UPX 压缩失败：$binary"
    fi
    warn "UPX 不支持该目标格式，保留未压缩二进制：$binary"
    return 0
  fi
  after=$(wc -c < "$binary" | tr -d ' ')
  ok "UPX 压缩完成：$binary (${before} -> ${after} bytes)"
}

package_binary() {
  binary="$1"
  goos="$2"
  goarch="$3"
  package_name="series-${SERIES_BUILD_VERSION:-dev}-${goos}_${goarch}"
  package_root="${SERIES_PACKAGE_DIR}/${package_name}"
  archive="${SERIES_PACKAGE_DIR}/${package_name}.zip"

  command -v zip >/dev/null 2>&1 || die "打包需要 zip"
  rm -rf "$package_root" "$archive"
  mkdir -p "$package_root"
  cp "$binary" "$package_root/"
  # 打包对应平台的守护脚本，用于崩溃退避重启；Unix 脚本同时转发停止信号。
  if [ "$goos" = "windows" ]; then
    cp start.bat "$package_root/"
  else
    cp start.sh "$package_root/"
    chmod +x "$package_root/start.sh"
  fi
  cp -R skills "$package_root/"
  cp config.example.json "$package_root/"
  if [ -f README.md ]; then cp README.md "$package_root/"; fi
  (cd "$SERIES_PACKAGE_DIR" && zip -q -r -9 "$(basename "$archive")" "$(basename "$package_root")")
  rm -rf "$package_root"
  ok "Release 压缩包：$archive"
}

build_target() {
  target="$1"
  goos="${target%%/*}"
  goarch="${target##*/}"

  binary_name="series"
  [ "$goos" = "windows" ] && binary_name="series.exe"
  if [ -n "${SERIES_OUTPUT:-}" ] && [ "$SERIES_RELEASE" != "1" ]; then
    output="$SERIES_OUTPUT"
  else
    output="${SERIES_OUTPUT_DIR}/series-${goos}-${goarch}/${binary_name}"
  fi
  mkdir -p "$(dirname "$output")"

  local ldflags="-s -w -buildid="
  if [ -n "$SERIES_BUILD_VERSION" ]; then
    ldflags+=" -X main.version=${SERIES_BUILD_VERSION}"
  fi
  info "编译 ${goos}/${goarch}${SERIES_BUILD_VERSION:+，版本 ${SERIES_BUILD_VERSION}}"
  GOSUMDB="$SERIES_GOSUMDB" \
  CGO_ENABLED=0 \
  GOOS="$goos" \
  GOARCH="$goarch" \
  go build \
    -mod=readonly \
    -buildvcs=false \
    -tags embedui \
    -trimpath \
    -ldflags "$ldflags" \
    -o "$output" \
    ./cmd/series

  compress_binary "$output" "$goos"
  if command -v file >/dev/null 2>&1; then file "$output"; fi
  if [ "$SERIES_PACKAGE" = "1" ]; then package_binary "$output" "$goos" "$goarch"; fi
  ok "编译完成：$output"
}

write_checksums() {
  [ "$SERIES_PACKAGE" = "1" ] || return 0
  checksum_file="$SERIES_PACKAGE_DIR/SHA256SUMS"
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$SERIES_PACKAGE_DIR" && for archive in *.zip; do sha256sum "$archive"; done > "$(basename "$checksum_file")")
  elif command -v shasum >/dev/null 2>&1; then
    (cd "$SERIES_PACKAGE_DIR" && for archive in *.zip; do shasum -a 256 "$archive"; done > "$(basename "$checksum_file")")
  else
    warn "未检测到 sha256sum 或 shasum，跳过 SHA256SUMS"
    return 0
  fi
  ok "校验文件：$checksum_file"
}

mkdir -p "$SERIES_OUTPUT_DIR"
if [ "$SERIES_PACKAGE" = "1" ]; then mkdir -p "$SERIES_PACKAGE_DIR"; fi

for target in "${targets[@]}"; do
  build_target "$target"
done

if [ "$SERIES_PACKAGE" = "1" ]; then
  write_checksums
  info "Release 包已生成于：$SERIES_PACKAGE_DIR"
fi
