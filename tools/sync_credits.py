#!/usr/bin/env python3
"""同步 OpenFisherCommunity/rf4_server_simulator 与 OFCL 仓库的贡献者名单到 cmd/join/credits_builtin.json。"""

import argparse
import json
import os
import urllib.request


REPOS = [
    "OpenFisherCommunity/rf4_server_simulator",
    "OpenFisherCommunity/OFCL",
]
DEFAULT_OUT = os.path.join("cmd", "join", "credits_builtin.json")


def fetch_repo_contributors(repo: str) -> list[dict]:
    url = f"https://api.github.com/repos/{repo}/contributors?per_page=100"
    headers = {
        "Accept": "application/vnd.github+json",
        "User-Agent": "OFCL-Credits-Sync/1.0",
    }
    token = (os.environ.get("GITHUB_TOKEN") or os.environ.get("GH_TOKEN") or "").strip()
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(url, headers=headers)
    with urllib.request.urlopen(req, timeout=15) as resp:
        data = json.loads(resp.read().decode("utf-8"))
    if not isinstance(data, list):
        return []
    out = []
    for item in data:
        if not isinstance(item, dict):
            continue
        login = str(item.get("login") or "").strip()
        typ = str(item.get("type") or "").strip()
        if not login or typ.lower() == "bot" or login.lower().endswith("[bot]"):
            continue
        avatar = str(item.get("avatar_url") or "").strip()
        html = str(item.get("html_url") or f"https://github.com/{login}").strip()
        out.append({"login": login, "avatar_url": avatar, "html_url": html})
    return out


def merge_entries(base: list[dict], incoming: list[dict]) -> list[dict]:
    result = []
    index_by_key = {}
    for entry in base:
        login = str(entry.get("login") or "").strip()
        if not login or login.lower().endswith("[bot]"):
            continue
        key = login.lower()
        if key in index_by_key:
            continue
        item = {
            "login": login,
            "avatar_url": str(entry.get("avatar_url") or "").strip(),
            "html_url": str(entry.get("html_url") or f"https://github.com/{login}").strip(),
        }
        if entry.get("note"):
            item["note"] = str(entry["note"]).strip()
        index_by_key[key] = len(result)
        result.append(item)

    for entry in incoming:
        login = str(entry.get("login") or "").strip()
        if not login or login.lower().endswith("[bot]"):
            continue
        key = login.lower()
        if key in index_by_key:
            idx = index_by_key[key]
            if not result[idx].get("avatar_url") and entry.get("avatar_url"):
                result[idx]["avatar_url"] = entry["avatar_url"]
            if not result[idx].get("html_url") and entry.get("html_url"):
                result[idx]["html_url"] = entry["html_url"]
            continue
        index_by_key[key] = len(result)
        result.append(
            {
                "login": login,
                "avatar_url": str(entry.get("avatar_url") or "").strip(),
                "html_url": str(entry.get("html_url") or f"https://github.com/{login}").strip(),
            }
        )
    return result


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", default=DEFAULT_OUT, help="输出 JSON 文件路径")
    args = parser.parse_args()

    existing = []
    if os.path.isfile(args.out):
        with open(args.out, "r", encoding="utf-8") as f:
            loaded = json.load(f)
            if isinstance(loaded, list):
                existing = loaded

    fetched = []
    for repo in REPOS:
        fetched.extend(fetch_repo_contributors(repo))

    merged = merge_entries(existing, fetched)
    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    with open(args.out, "w", encoding="utf-8", newline="\n") as f:
        json.dump(merged, f, ensure_ascii=False, indent=2)
        f.write("\n")

    print(f"synced {len(merged)} contributors -> {args.out}")


if __name__ == "__main__":
    main()
