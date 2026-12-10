package packaging

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 本文件守住「打包产物里给用户看的快速开始」的几条硬约束。
//
// 为什么单独放 internal/packaging 而不是某个 cmd 包：这些约束属于「打包/发布
// 契约」，与具体命令无关；而且这里没有 build tag，CI 的 go test ./internal/...
// 一定会跑到。放在 cmd/launcher 或 cmd/join 会被 Windows/Playwright 那些
// 平台相关用例牵连，容易被跳过。本包只有测试：它守的是仓库里的文本契约
// （脚本与文案），没有可被 import 的运行时 API。
//
// 三份东西必须一起守住：
//   1. tools/quickstart.txt —— 快速开始正文的唯一来源；
//   2. tools/package-launcher.ps1 —— 本地打包脚本；
//   3. .github/scripts/build-release.sh、build-preview.sh —— 官方 Release/Preview。
//
// 背景是两轮真实评审：
//   - P1：快速开始教用户「删掉 data\rf4server.db-wal 和 -shm」。WAL 里可能有
//     已提交但未合并的进度，删掉会静默丢数据，不能作为通用排障步骤。
//   - P2：只改了本地 PS 脚本，官方 shell 脚本仍生成旧的简短快速开始，
//     GitHub Release/Preview 产物拿不到新手指引。
//   - P2：快速开始引用 docs\upgrade.md，但该文件不在产物 docs\ 里，是死链。

const (
	quickstartTemplate = "../../tools/quickstart.txt"
	localPackScript    = "../../tools/package-launcher.ps1"
	releaseScript      = "../../.github/scripts/build-release.sh"
	previewScript      = "../../.github/scripts/build-preview.sh"
	// 快速开始会作为产物根目录下的这个文件名落地。
	quickstartFileName = "快速开始.txt"
)

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		t.Fatalf("读 %s: %v", rel, err)
	}
	return string(b)
}

// TestQuickstartDoesNotTellUsersToDeleteWAL 快速开始不能教用户手工删 -wal/-shm。
//
// 评审 P1 指出的原文是「退出程序，删掉 data\rf4server.db-wal 和 rf4server.db-shm，
// 再启动」。这句话把一个可能导致进度丢失的动作写成了通用排障步骤。
//
// 判据按「句子」判断而不是整篇关键词匹配：正文里合法地提到旁路文件是必要的
// （要讲清成因），只有**同一句里同时出现旁路文件和「让用户执行删除」**才算违规。
// 这样「不要手工删除 data\rf4server.db-wal」这类否定句不会被误伤。
func TestQuickstartDoesNotTellUsersToDeleteWAL(t *testing.T) {
	text := readRepoFile(t, quickstartTemplate)

	sidecar := regexp.MustCompile(`(?i)(-wal|-shm|旁路文件|\bwal\b)`)
	// 删除类动词。不含「清理」「备份」「还原」——讲「启动器会清理并重试」
	// 是合法的自动流程说明，判据靠后面的「执行者」再区分。
	deleteVerb := regexp.MustCompile(`删|移除|清掉|清空`)
	// 否定语义：出现即认为这句是在劝阻，不是指导。
	negation := regexp.MustCompile(`不要|不得|不能|不会|无需|不必|别|禁止|切勿|严禁`)
	// 自动执行主体：动作由启动器做，不是让用户做。
	agent := regexp.MustCompile(`启动器|launcher|自动|程序会`)

	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || !sidecar.MatchString(trimmed) || !deleteVerb.MatchString(trimmed) {
			continue
		}
		if negation.MatchString(trimmed) || agent.MatchString(trimmed) {
			continue
		}
		t.Errorf("快速开始在教用户自己删旁路文件（同句没有任何否定/自动语义）：%q", trimmed)
	}

	// 必须给出正确出路，而不是只说「别删」。
	for _, want := range []string{"不要手工删除", "启动器"} {
		if !strings.Contains(text, want) {
			t.Errorf("快速开始的 malformed 排障缺少 %q（应说明不要手删、交给启动器）", want)
		}
	}
}

// TestQuickstartHasNoDeadDocLinks 快速开始与打包脚本都不能引用产物里不存在的文档。
//
// 评审 P2：红线 4 让用户「详见 docs\\upgrade.md」，但打包脚本的 docs 复制清单里
// 没有该文件（该 PR 里文件本身也不存在），包内是死链。
//
// 三个方向都守住：
//  1. 快速开始正文里的每个 docs\\<name>.md 引用，必须在仓库 docs/ 下真实存在；
//  2. 该文件还必须真被三套打包流程复制进产物的 docs\\ —— 否则原文里的路径
//     在包内指不到东西；
//  3. 反过来，三套流程列出要复制的每个 docs/<name>.md 也必须真实存在，
//     免得清单里写了一个仓库里没有的文件（打包时 cp 直接失败或留下死链）。
func TestQuickstartHasNoDeadDocLinks(t *testing.T) {
	text := readRepoFile(t, quickstartTemplate)

	packers := map[string]string{
		"tools/package-launcher.ps1":       readRepoFile(t, localPackScript),
		".github/scripts/build-release.sh": readRepoFile(t, releaseScript),
		".github/scripts/build-preview.sh": readRepoFile(t, previewScript),
	}

	// 方向 1+2：正文引用必须存在且被打进包。
	// 注意模板里写的是反斜杠路径（Windows 产物），正则同时接受 / 与 \\。
	refs := regexp.MustCompile(`docs[\\\\/]([A-Za-z0-9._-]+\.md)`).FindAllStringSubmatch(text, -1)
	for _, m := range refs {
		name := m[1]
		if _, err := os.Stat(filepath.Join("..", "..", "docs", name)); err != nil {
			t.Errorf("快速开始引用了不存在的文档 docs\\%s", name)
			continue
		}
		for packer, body := range packers {
			if !strings.Contains(body, "docs/"+name) {
				t.Errorf("%s 没有把被引用的 docs/%s 复制进产物，包内会变成死链", packer, name)
			}
		}
	}

	// 方向 3：打包清单里的每个 docs/<name>.md 都要真实存在。
	listed := regexp.MustCompile(`docs/([A-Za-z0-9._-]+\.md)`)
	for packer, body := range packers {
		for _, m := range listed.FindAllStringSubmatch(body, -1) {
			name := m[1]
			if _, err := os.Stat(filepath.Join("..", "..", "docs", name)); err != nil {
				t.Errorf("%s 要复制 docs/%s，但该文件在仓库里不存在", packer, name)
			}
		}
	}
}

// TestAllPackagingPathsShareOneQuickstart 三套打包流程必须渲染同一份正文。
//
// 评审 P2：本 PR 只改了本地 tools/package-launcher.ps1，而官方 workflow 实际调用
// .github/scripts/build-{release,preview}.sh；两个官方脚本仍内联旧的简短快速开始，
// 于是 GitHub Release/Preview 产物拿不到本次新增的玩家指引。
//
// 判据：三个脚本都必须引用 tools/quickstart.txt，且都不许再出现自己的快速开始
// 正文（用红线里的特征句与二进制名做探针）。
func TestAllPackagingPathsShareOneQuickstart(t *testing.T) {
	packers := map[string]string{
		"tools/package-launcher.ps1":       readRepoFile(t, localPackScript),
		".github/scripts/build-release.sh": readRepoFile(t, releaseScript),
		".github/scripts/build-preview.sh": readRepoFile(t, previewScript),
	}
	for name, body := range packers {
		if !strings.Contains(body, "tools/quickstart.txt") {
			t.Errorf("%s 没有引用 tools/quickstart.txt（快速开始正文必须只有一份来源）", name)
		}
		// 内联正文的特征：只要出现玩家指引的标题，就说明这个脚本自己又写了一份。
		for _, inlined := range []string{
			"我是玩家：怎么进游戏",
			"必须遵守（违反会出问题）",
			"包里有什么",
		} {
			// tools/package-launcher.ps1 自己的注释里也可能出现这些词，
			// 所以只在非注释行里找。
			for _, line := range strings.Split(body, "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" {
					continue
				}
				// 注释行（PS 的 # / bash 的 #）与 echo 提示行不算内联正文。
				if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
					continue
				}
				if strings.Contains(trimmed, inlined) {
					t.Errorf("%s 内联了快速开始正文（%q）；应只渲染 tools/quickstart.txt", name, inlined)
				}
			}
		}
	}
}

// TestQuickstartNameIsShared 三套流程生成的产物文件名必须是同一个。
//
// 文件名含中文，本地脚本用码位拼装（保持脚本纯 ASCII，避免 PS 5.1 按 ANSI
// 解码 UTF-8 脚本），shell 脚本直接写 UTF-8 字面量。两边拼出来必须是同名，
// 否则同一份包在不同通道里会出现两个快速开始文件。
func TestQuickstartNameIsShared(t *testing.T) {
	local := readRepoFile(t, localPackScript)
	// PS 脚本从码位拼名字，这里直接验证码位序列，不依赖脚本里的字面量。
	codes := regexp.MustCompile(`\(0x5FEB, 0x901F, 0x5F00, 0x59CB\)`).FindString(local)
	if codes == "" {
		t.Fatal("package-launcher.ps1 的快速开始文件名不再是预期码位，请同步本测试")
	}
	if got := string([]rune{0x5FEB, 0x901F, 0x5F00, 0x59CB}); got != "快速开始" {
		t.Fatalf("码位解出 %q，期望「快速开始」", got)
	}
	for _, path := range []string{releaseScript, previewScript} {
		body := readRepoFile(t, path)
		if !strings.Contains(body, quickstartFileName) {
			t.Errorf("%s 没有生成 %s", path, quickstartFileName)
		}
	}
}

// TestQuickstartTemplateIsCommittable 模板必须真的能入库。
//
// 踩过的坑：.gitignore 里有 `tools/*` 白名单规则（只放行 *.ps1 / *.py 等），
// 新增 tools/quickstart.txt 时它被静默忽略了。本地测试全绿、打包冒烟也过，
// 但一提交根本不带上——CI 与别人克隆下来直接找不到模板。
// 这种「本地能跑、仓库里没有」的失败必须由测试拦住，不能靠人记得看 git status。
func TestQuickstartTemplateIsCommittable(t *testing.T) {
	if _, err := os.Stat(filepath.FromSlash(quickstartTemplate)); err != nil {
		t.Fatalf("快速开始模板不存在：%s（%v）", quickstartTemplate, err)
	}
	// 用 .gitignore 自身的内容判断，不依赖 git 可执行文件（CI 上不保证有 git，
	// 也不该为了一个纯文本契约去起子进程）。
	body := readRepoFile(t, "../../.gitignore")
	var whitelisted bool
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "!tools/*.txt" {
			whitelisted = true
		}
	}
	if !whitelisted {
		t.Fatal(".gitignore 没有放行 tools/*.txt；tools/quickstart.txt 会被 tools/* 规则忽略，" +
			"导致模板进不了仓库而 CI/新克隆拿不到")
	}
}
