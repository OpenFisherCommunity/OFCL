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
go build -trimpath -ldflags "${LDFLAGS} -H=windowsgui" -o "${STAGE}/bin/join.exe" ./cmd/join
go build -trimpath -ldflags "${LDFLAGS}" -o "${STAGE}/bin/join-config-key.exe" ./tools/join-config-key

cp README.md LICENSE "${STAGE}/"
mkdir -p "${STAGE}/docs"
cp docs/README.md docs/join-exe.md docs/release.md "${STAGE}/docs/"

cat > "${STAGE}/ofcl-package.json" <<EOF
{
  "schema": 1,
  "channel": "stable",
  "version": "${VERSION}",
  "build_ts": "${BUILD_NUM_TS}",
  "git_commit": "${COMMIT_SHA}",
  "entrypoints": [
    "bin/launcher.exe",
    "bin/join.exe",
    "bin/join-config-key.exe"
  ]
}
EOF

cat > "${STAGE}/快速开始.txt" <<EOF
OFCL ${VERSION}

Commit: ${COMMIT_SHA}
支持客户端版本：4.0.25034

推荐下载：
  rf4ss 的 Windows 发布包已经自动包含本包中的 OFCL 客户端工具，解压后即可直接启动。
  本仓库 Release 中的 OFCL 包用于单独更新客户端工具或供服务端打包流程引用。

RF4 开源版启动器：
  运行 bin\\join.exe，填写服务器地址、账号和密码即可连接现有 rf4ss 服务端。

本地服务控制中心：
  launcher.exe 只负责监督 rf4ss 发布的 seed.exe、gameserver.exe、gateway.exe、admin.exe。
  请先解压 rf4ss 的 Windows 服务端发布包，再把本包 bin\\launcher.exe 放到同一 bin 目录。
  启动后打开 http://127.0.0.1:9500 。

本仓库不再包含服务端、数据库、协议实现、钓玩逻辑或后台源码。
EOF

cat > "${RELEASE_NOTES}" <<EOF
# OFCL ${VERSION}

- Commit：${COMMIT_SHA}
- 短 Commit ID：${SHORT_SHA}
- 构建时间（UTC）：${BUILD_TS}
- 构建方式：GitHub Actions

## 包内内容

- bin/launcher.exe：rf4ss 服务端二进制监督器
- bin/join.exe：开源版登录/联机启动器
- bin/join-config-key.exe：从 Ed25519 私钥输出 join.json 所需公钥
- 客户端侧使用说明与许可证

## 获取完整游戏包

rf4ss 的 Windows Release/Preview 会自动引用本 OFCL 版本，并把上述程序放进同一个 zip。
单独下载本包时，需要自备 rf4ss 服务端发布包。
EOF
cp "${RELEASE_NOTES}" "${STAGE}/发布说明.md"

(cd "${DIST}" && zip -qr "${ASSET_NAME}" "${PACKAGE_NAME}")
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
