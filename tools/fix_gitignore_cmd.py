"""让仓库自带的入口 .cmd 进入版本库。

.gitignore 里 `*.cmd` 把本地开服脚本全部忽略；但「一键启动服务端.cmd」
「一键打包服务端.cmd」「打包加入包.cmd」是发布给使用者看的正式入口，
必须入库，否则新克隆的仓库里没有它们。

用法：python tools/fix_gitignore_cmd.py
幂等：已经加过例外就只做检查，不重复追加。
"""
import io
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GITIGNORE = os.path.join(ROOT, ".gitignore")

# 需要入库的入口脚本（相对仓库根）。
KEEP = [
    "一键启动服务端.cmd",
    "一键打包服务端.cmd",
    "打包加入包.cmd",
]

MARKER = "# 仓库自带的正式入口脚本"


def main():
    if not os.path.exists(GITIGNORE):
        print("missing .gitignore", file=sys.stderr)
        return 1
    with io.open(GITIGNORE, encoding="utf-8") as fh:
        lines = fh.read().split("\n")

    if not any(line.strip() == "*.cmd" for line in lines):
        print("no '*.cmd' rule; nothing to do")
        return 0

    existing = {line.strip() for line in lines}
    if MARKER in existing:
        missing = [name for name in KEEP if ("!" + name) not in existing]
        if missing:
            print("marker present but rules missing: " + ", ".join(missing), file=sys.stderr)
            return 1
        print("already configured")
        return 0

    # 在 `*.cmd` 那一行后面插入例外规则。
    out = []
    inserted = False
    for line in lines:
        out.append(line)
        if not inserted and line.strip() == "*.cmd":
            out.append(MARKER + "：必须入库，否则新克隆拿不到「一键启动/打包」入口。")
            for name in KEEP:
                out.append("!" + name)
            inserted = True

    with io.open(GITIGNORE, "w", encoding="utf-8", newline="\n") as fh:
        fh.write("\n".join(out))
    print("gitignore updated: keep %d cmd files" % len(KEEP))
    return 0


if __name__ == "__main__":
    sys.exit(main())
