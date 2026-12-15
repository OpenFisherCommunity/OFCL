#!/usr/bin/env bash
# Build a stable client-side release from a v* tag.
set -euo pipefail

TAG="${1:-}"
COMMIT_SHA="${2:-}"
if [[ ! "${TAG}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$ ]]; then
  echo "usage: $0 <vX.Y.Z tag> <40-character-commit-sha>" >&2
  exit 2
fi
if [[ ! "${COMMIT_SHA}" =~ ^[0-9a-f]{40}$ ]]; then
  echo "usage: $0 <vX.Y.Z tag> <40-character-commit-sha>" >&2
  exit 2
fi

SHORT_SHA="${COMMIT_SHA:0:7}"
BUILD_NUM_TS="$(date -u +%Y%m%d%H%M%S)"
BUILD_TS="$(date -u +%Y%m%dT%H%M%SZ)"
VERSION="${TAG}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${ROOT}"
export CGO_ENABLED=0 GOOS=windows GOARCH=amd64

DIST="${ROOT}/dist/release/${VERSION}"
PACKAGE_NAME="OFCL-${VERSION}-windows-amd64"
STAGE="${DIST}/${PACKAGE_NAME}"
ASSET_NAME="${PACKAGE_NAME}.zip"
ASSET_PATH="${DIST}/${ASSET_NAME}"
RELEASE_NOTES="${DIST}/release-notes.md"

rm -rf "${DIST}"
mkdir -p "${STAGE}/bin"

LDFLAGS="-s -w -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.Version=${VERSION}'"
LDFLAGS="${LDFLAGS} -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.BuildTs=${BUILD_NUM_TS}'"
LDFLAGS="${LDFLAGS} -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.GitCommit=${SHORT_SHA}'"
LDFLAGS="${LDFLAGS} -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.SourceDir=${ROOT}'"

if command -v python3 >/dev/null 2>&1; then
  python3 tools/sync_credits.py || true
fi
go build -trimpath -ldflags "${LDFLAGS} -H=windowsgui" -o "${STAGE}/bin/launcher.exe" ./cmd/launcher
go build -trimpath -ldflags "${LDFLAGS} -H=windowsgui" -o "${STAGE}/bin/RF4 开源版启动器.exe" ./cmd/join
go build -trimpath -ldflags "${LDFLAGS}" -o "${STAGE}/bin/join-config-key.exe" ./tools/join-config-key

cp README.md LICENSE "${STAGE}/"
mkdir -p "${STAGE}/docs"
cp docs/README.md docs/join-exe.md docs/release.md docs/packaging.md "${STAGE}/docs/"

cat > "${STAGE}/ofcl-package.json" <<EOF
{
  "schema": 1,
  "channel": "stable",
  "version": "${VERSION}",
  "build_ts": "${BUILD_NUM_TS}",
  "git_commit": "${COMMIT_SHA}",
  "entrypoints": [
    "bin/launcher.exe",
    "bin/RF4 开源版启动器.exe",
    "bin/join-config-key.exe"
  ]
}
EOF

# 快速开始的正文只有一个来源：tools/quickstart.txt。
# 本脚本与 tools/package-launcher.ps1 渲染同一个模板，三处各自手写一份文案
# 必然漂移（例如本地脚本改了红线、官方 Release/Preview 仍是旧说法）。
# 这里只做占位符替换，不要在脚本里内联正文。
QUICKSTART_TEMPLATE="${ROOT}/tools/quickstart.txt"
if [[ ! -f "${QUICKSTART_TEMPLATE}" ]]; then
  echo "missing quickstart template: ${QUICKSTART_TEMPLATE}" >&2
  exit 1
fi
sed -e "s|{{VERSION}}|${VERSION}|g" -e "s|{{COMMIT}}|${COMMIT_SHA}|g" \
  "${QUICKSTART_TEMPLATE}" > "${STAGE}/快速开始.txt"

cat > "${RELEASE_NOTES}" <<EOF
# OFCL ${VERSION}

- Commit：${COMMIT_SHA}
- 短 Commit ID：${SHORT_SHA}
- 构建时间（UTC）：${BUILD_TS}
- 构建方式：GitHub Actions

## 包内内容

- bin/launcher.exe：rf4ss 服务端二进制监督器
- bin/RF4 开源版启动器.exe：开源版登录/联机启动器
- bin/join-config-key.exe：从 Ed25519 私钥输出 join.json 所需公钥
- 客户端侧使用说明与许可证

## 获取完整游戏包

rf4ss 的 Windows Release/Preview 会自动引用本 OFCL 版本，并把上述程序放进同一个 zip。
单独下载本包时，需要自备 rf4ss 服务端发布包。
EOF
cp "${RELEASE_NOTES}" "${STAGE}/发布说明.md"

(cd "${DIST}" && python3 -m zipfile -c "${ASSET_NAME}" "${PACKAGE_NAME}")
ASSET_SHA256="$(sha256sum "${ASSET_PATH}" | awk '{print $1}')"

if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
  {
    echo "version=${VERSION}"
    echo "build_ts=${BUILD_NUM_TS}"
    echo "asset_path=${ASSET_PATH}"
    echo "asset_name=${ASSET_NAME}"
    echo "asset_sha256=${ASSET_SHA256}"
    echo "release_notes=${RELEASE_NOTES}"
  } >> "${GITHUB_OUTPUT}"
fi

echo "PACKAGE=${ASSET_PATH}"
echo "SHA256=${ASSET_SHA256}"
