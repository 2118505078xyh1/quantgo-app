#!/usr/bin/env bash
# QuantGo App 一键发版脚本
#
# 用法：
#   bash scripts/release.sh             # 版本号末位 +1，构建并发布到 GitHub Release
#   bash scripts/release.sh --dry-run   # 只预演，不改版本、不构建、不发布
#   bash scripts/release.sh --no-release # 只构建，不发 Release
#
# 依赖：go（含 go tool nsgo）、gh（已登录，具备 repo 权限）
# 密钥（均不入库）：
#   keys/quantgo-release.p12        Android 签名 keystore（alias quantgo）
#   keys/keystore-password.txt      keystore 密码
#   keys/updates-secret.txt         更新清单签名私钥（NSGO_UPDATES_KEY）
set -euo pipefail

cd "$(dirname "$0")/.."

DRY_RUN=0
DO_RELEASE=1
for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --no-release) DO_RELEASE=0 ;;
    -h|--help) sed -n '2,14p' "$0"; exit 0 ;;
    *) echo "未知参数: $arg" >&2; exit 2 ;;
  esac
done

log() { printf '%s\n' "$*"; }
die() { printf '错误: %s\n' "$*" >&2; exit 1; }

command -v go >/dev/null 2>&1 || die "找不到 go"
command -v gh >/dev/null 2>&1 || die "找不到 gh（GitHub CLI）"

[ -f keys/keystore-password.txt ] || die "缺少 keys/keystore-password.txt（keystore 密码）"
[ -f keys/updates-secret.txt ] || die "缺少 keys/updates-secret.txt（更新清单私钥）"
[ -f keys/quantgo-release.p12 ] || die "缺少 keys/quantgo-release.p12（签名 keystore）"

REPO=$(awk '/^release:/{f=1;next} f&&/^[[:space:]]+github:/{print $2;exit}' nsgo.yaml)
[ -n "$REPO" ] || die "nsgo.yaml 里没有 release.github"
CUR=$(awk '/^version:/{print $2;exit}' nsgo.yaml)
[ -n "$CUR" ] || die "nsgo.yaml 里没有 version"

IFS=. read -r MAJOR MINOR PATCH <<<"$CUR"
case "$PATCH" in
  ''|*[!0-9]*) die "版本号末位必须是数字，当前为 '$CUR'" ;;
esac
NEXT="$MAJOR.$MINOR.$((PATCH + 1))"

log "仓库: $REPO"
log "版本: $CUR -> $NEXT"

if [ "$DRY_RUN" = 1 ]; then
  log "[dry-run] 将修改 nsgo.yaml 的 version，构建并发布 v$NEXT"
  exit 0
fi

sed -i "s/^version: .*/version: $NEXT/" nsgo.yaml
grep -q "^version: $NEXT$" nsgo.yaml || die "写回版本号失败"

export GOTOOLCHAIN=auto
export NSGO_KEYSTORE_PASSWORD="$(cat keys/keystore-password.txt)"
export NSGO_KEY_PASSWORD="$NSGO_KEYSTORE_PASSWORD"
export NSGO_UPDATES_KEY="$(cat keys/updates-secret.txt)"

log "生成图标并构建（正式签名 + 更新清单签名）"
go generate .
go tool nsgo build

APK="dist/releases/quantgo-$NEXT-android-arm64.apk"
EXE="dist/releases/quantgo-$NEXT-windows-x64-setup.exe"
[ -f "$APK" ] || die "构建产物缺失: $APK"
[ -f "$EXE" ] || die "构建产物缺失: $EXE"
[ -f dist/releases/nsgo-update.yaml ] || die "缺少 dist/releases/nsgo-update.yaml"

log "APK: $APK"
log "SHA-256: $(sha256sum "$APK" | awk '{print $1}')"

if [ "$DO_RELEASE" = 1 ]; then
  ASSETS=(
    "$APK" "$APK.sha256"
    "$EXE" "$EXE.sha256"
    "dist/releases/nsgo-update.yaml"
    "dist/releases/nsgo-update.yaml.sha256"
    "dist/releases/install.sh"
    "dist/releases/install.ps1"
  )
  for a in "${ASSETS[@]}"; do
    [ -f "$a" ] || die "发布资产缺失: $a"
  done
  log "发布 GitHub Release v$NEXT"
  gh release create "v$NEXT" --repo "$REPO" --title "QuantGo $NEXT" \
    --notes "QuantGo App $NEXT：纳指 513100 × 白酒 512690 研究 App（自动更新行情 + 版本内更新）" \
    "${ASSETS[@]}"
  log "发布完成: https://github.com/$REPO/releases/tag/v$NEXT"
fi
