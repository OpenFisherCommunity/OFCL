#!/usr/bin/env bash
# 把刚发布的版本写进仓库根 version.json，并通过 PR 更新 main。
# 用法: update-version-json.sh <preview|stable> <version> <build_ts> <asset_name>
set -euo pipefail

CHANNEL="${1:?usage: update-version-json.sh <preview|stable> <version> <build_ts> <asset_name>}"
VERSION="${2:?}"
BUILD_TS="${3:?}"
ASSET_NAME="${4:?}"
RELEASED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

git config user.name "rf4-bot"
git config user.email "rf4-bot@users.noreply.github.com"
# 回写基于远端 main 最新：tag/workflow checkout 可能是 detached 或落后于 main。
# 本地/普通发布可用 origin；版本回写 workflow 会传入专用 SSH deploy key 的 URL。
WRITE_REMOTE="${VERSION_WRITEBACK_REMOTE:-origin}"
WRITE_BRANCH="${VERSION_WRITEBACK_BRANCH:-release-writeback-${CHANNEL}-${VERSION}}"
git fetch "${WRITE_REMOTE}" main
git checkout -B "${WRITE_BRANCH}" FETCH_HEAD

python3 - "${CHANNEL}" "${VERSION}" "${BUILD_TS}" "${RELEASED_AT}" "${ASSET_NAME}" <<'PY'
import json, os, sys

channel, version, build_ts, released_at, asset_name = sys.argv[1:6]
assert channel in ("preview", "stable"), channel
base = "https://github.com/" + os.environ.get("GITHUB_REPOSITORY", "OpenFisherCommunity/OFCL")
with open("version.json", encoding="utf-8") as f:
    data = json.load(f)
if data.get("schema") != 1:
    raise SystemExit(f"unexpected schema in version.json: {data.get('schema')!r}")

entry = {
    "version": version,
    "build_ts": build_ts,
    "released_at": released_at,
    "notes_url": f"{base}/releases/tag/{version}",
    # releases/latest 只指向正式版；preview 用户给列表页（含 Pre-release）。
    "download_url": f"{base}/releases/latest"
    if channel == "stable"
    else f"{base}/releases",
    # 国内加速直链：gh-proxy 包裹的本仓库 release 附件（2026-11 实测可用）。
    "download_mirror_url": (
        f"https://gh-proxy.com/{base}/releases/download/{version}/{asset_name}"
    ),
}
data[channel] = entry
with open("version.json", "w", encoding="utf-8") as f:
    json.dump(data, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY

git add version.json
if git diff --cached --quiet; then
  echo "version.json 无变化，跳过提交"
else
  git commit -m "chore(release): ${CHANNEL} ${VERSION}"
  git push --force-with-lease "${WRITE_REMOTE}" "HEAD:refs/heads/${WRITE_BRANCH}"

  existing="$(
    gh pr list \
      --repo "${GITHUB_REPOSITORY}" \
      --base main \
      --head "${WRITE_BRANCH}" \
      --state open \
      --json url \
      --jq '.[0].url // empty'
  )"
  if [[ -n "${existing}" ]]; then
    echo "version.json 更新 PR 已存在: ${existing}"
  else
    gh pr create \
      --repo "${GITHUB_REPOSITORY}" \
      --base main \
      --head "${WRITE_BRANCH}" \
      --title "chore(release): ${CHANNEL} ${VERSION}" \
      --body "自动回写 ${CHANNEL} 版本元数据。产物：\`${ASSET_NAME}\`"
  fi
fi
echo "version.json 已回写: ${CHANNEL}=${VERSION} build_ts=${BUILD_TS} asset=${ASSET_NAME}"
