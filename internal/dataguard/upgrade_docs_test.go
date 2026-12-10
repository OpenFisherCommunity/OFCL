package dataguard

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// 本文件守住 docs/upgrade.md 的一条硬约束：**文档不能教用户自己删除 data/ 里的
// -wal / -shm**（评审 P1-1）。
//
// 为什么测试放在 internal/dataguard，而不是原先的 cmd/join/purge_legacy_test.go：
// 那边整个文件是 //go:build windows，CI 的 go test ./internal/... 根本不会编译它，
// 等于这条 P1 在 CI 上没有守卫。文档守卫必须落在无 build tag 的包里，任何平台跑
// go test ./internal/... 都会检查。
//
// 为什么不用关键词黑名单：评审指出的漏洞正是「换个说法就绕过」——旧断言只禁
// 「删掉残留的 -wal/-shm」等两个固定短语，而文档第 113 行改写后的
// 「只有在……时，才手工删除 data/rf4server.db-wal」照样通过。所以这里按
// **主语 / 否定** 判据判断语义，而不是按短语匹配：
//
//   - 同一段里只要同时出现旁路文件和删除类动作，就必须带上「否定」
//     （不要 / 别 / 不会 / 禁止……）或「自动 / 启动器主语」（启动器 / 自动 /
//     控制中心）之一；两者都没有，这段就是在让用户动手。
//   - 出现「手工删 / 手动删」时，同一段必须带明确的禁止词，且不能带
//     「才手工删」「最后手段」这类放行词。
//
// 这样合法的说法不会被误伤：主语是启动器的「启动器会先整份备份，只在迁移报损坏
// 时才清理并重试」、否定式的「不会无条件删 WAL」、以及还原语义的「快照里的
// rf4server.db-wal 一起复制回去」。

const upgradeDocPath = "../../docs/upgrade.md"

// nl 单独抽出来，是为了让折行文案在测试里可读（Go 没有多行字符串字面量）。
const nl = "\n"

// bt 是反引号。文档里的路径都包在反引号里，断言要与之一致；直接写反引号会结束
// 这里的 Go 原始字符串，所以抽成常量。
const bt = "`"

// fence 是 Markdown 代码块围栏，用来在切段时区分代码块。
const fence = "```"

var (
	// 旁路文件的说法。裸 WAL 也算，否则「删掉 WAL」这种漏网。
	sidecarTokens = []string{"-wal", "-shm", "旁路文件", "wal"}

	// 会改动 data/ 的动作。刻意不含「复制 / 还原 / 备份 / 重放」——把快照里的
	// -wal 一起还原回去是正确操作，不能算删除指引。
	destructiveVerbs = []string{"删", "清理", "清掉", "清空", "清除", "移除", "移走", "覆盖", "改写", "动手"}

	// 否定语义。只收明确的禁止/否认：裸「不」会把「不管用」「没有进程在跑」这种
	// 句子误判成否定，而「只有……才手工删除」恰恰靠这类字眼洗白。
	negations = []string{"不要", "不得", "不能", "不会", "不准", "不必", "无需", "别", "禁止", "切勿", "严禁", "不碰", "不动"}

	// 自动 / 主体语义：动作的执行者不是用户。
	automationSubjects = []string{"启动器", "launcher", "自动", "控制中心"}

	// 「手工删」类说法只允许出现在禁止语境里。
	manualDeleteWords = []string{"手工删", "手动删"}

	strictProhibitions = []string{"不要", "别", "禁止", "切勿", "严禁", "不得", "无需", "不必"}

	// 放行词：出现即是在教用户动手，哪怕同一段里另有否定词。
	manualDeleteEnablers = []string{
		"才手工删", "才手动删", "最后手段",
		"可以手工删", "可以手动删", "就手工删", "就手动删",
		"再手工删", "再手动删",
	}
)

// docBlock 是文档里的一个「逻辑段」：连续的非空行合成一段（中文会折行，
// 按物理行判断会把一句话拆散），表格、代码块、标题单独标记，供判据区别对待。
type docBlock struct {
	startLine int
	lines     []string
	code      bool
	table     bool
	heading   bool
}

func (b docBlock) text() string { return strings.Join(b.lines, nl) }

// splitDocBlocks 把文档切成逻辑段。
func splitDocBlocks(text string) []docBlock {
	rawLines := strings.Split(text, nl)
	var (
		blocks  []docBlock
		current docBlock
		inFence bool
	)
	flush := func() {
		if len(current.lines) == 0 {
			return
		}
		if !current.code {
			table := true
			for _, line := range current.lines {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" && !strings.HasPrefix(trimmed, "|") {
					table = false
					break
				}
			}
			current.table = table
			current.heading = strings.HasPrefix(strings.TrimSpace(current.lines[0]), "#")
		}
		blocks = append(blocks, current)
		current = docBlock{}
	}
	for i, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, fence) {
			flush()
			inFence = !inFence
			continue
		}
		if inFence {
			if len(current.lines) == 0 {
				current = docBlock{startLine: i + 1, code: true}
			}
			current.lines = append(current.lines, raw)
			continue
		}
		// 空行与「>」分隔行（引用块之间的空行）都切断逻辑段。
		if trimmed == "" || trimmed == ">" {
			flush()
			continue
		}
		if len(current.lines) == 0 {
			current = docBlock{startLine: i + 1}
		}
		current.lines = append(current.lines, raw)
	}
	flush()
	return blocks
}

// docViolations 按「主语 / 否定」判据扫描整篇文本，返回人可读的违规说明。
func docViolations(text string) []string {
	var problems []string
	for _, block := range splitDocBlocks(text) {
		problems = append(problems, blockViolations(block)...)
	}
	return problems
}

func blockViolations(block docBlock) []string {
	var problems []string
	body := block.text()
	lower := strings.ToLower(body)
	where := "第 " + strconv.Itoa(block.startLine) + " 行起的段落"

	// 判据一：旁路文件 + 删除类动作 => 必须有否定语义或自动/启动器主语。
	// 表格行、代码块、标题只做陈述（例如「| rf4server.db-wal | 新版启动时写的 |」
	// 与升级顺序示意），不是操作指引，不参与这条判据。
	if !block.table && !block.code && !block.heading &&
		containsAny(lower, sidecarTokens) &&
		containsAny(body, destructiveVerbs) &&
		!containsAny(body, negations) &&
		!containsAny(body, automationSubjects) {
		problems = append(problems, where+"提到了旁路文件与删除动作，却既没有否定语义也没有"+
			"自动/启动器主语，读起来就是在教用户自己动手: "+quoteOneLine(body))
	}

	// 判据二：「手工删 / 手动删」只能出现在禁止语境里。
	for _, word := range manualDeleteWords {
		if !strings.Contains(body, word) {
			continue
		}
		if !containsAny(body, strictProhibitions) {
			problems = append(problems, where+"出现「"+word+"」却没有明确的禁止词: "+quoteOneLine(body))
		}
		if enabler := firstContained(body, manualDeleteEnablers); enabler != "" {
			problems = append(problems, where+"出现「"+word+"」且带着放行词「"+enabler+"」，"+
				"等于告诉用户可以手工删: "+quoteOneLine(body))
		}
	}
	return problems
}

func containsAny(s string, subs []string) bool { return firstContained(s, subs) != "" }

func firstContained(s string, subs []string) string {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return sub
		}
	}
	return ""
}

// quoteOneLine 把段落压成一行，报错信息里不至于糊成一片。
func quoteOneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, nl, " ")), " ")
}

// docSection 取某个 ### 小节（到下一个 ### 为止）的正文。
func docSection(text, heading string) string {
	idx := strings.Index(text, heading)
	if idx < 0 {
		return ""
	}
	rest := text[idx+len(heading):]
	if next := strings.Index(rest, nl+"### "); next >= 0 {
		rest = rest[:next]
	}
	return heading + rest
}

// TestUpgradeDocsDoNotTellUsersToDeleteWAL 文档不能指导用户手工删 -wal/-shm。
//
// 评审 P1-1 的回归：PR 已实测「保留 WAL 有 6 行、删掉只剩 1 行」，但
// docs/upgrade.md 第五节仍写着「确认没有服务端进程时，才手工删除
// data/rf4server.db-wal 和 data/rf4server.db-shm」——即使没有进程在跑，
// WAL 里也可能有未合并的数据。正确出路只有：保留原文件，用 data/backups/
// 里的快照恢复，仍不行就带日志与快照提 issue。
func TestUpgradeDocsDoNotTellUsersToDeleteWAL(t *testing.T) {
	doc, err := os.ReadFile(upgradeDocPath)
	if err != nil {
		t.Fatalf("读 upgrade.md: %v", err)
	}
	text := string(doc)

	// 1. 必须先讲「不要删」「不要动手」，并保留备份失败即中止的说明。
	for _, want := range []string{
		"不要自己动手删",
		"不要手工删",
		"备份失败会直接中止迁移",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("upgrade.md 缺少「%s」的明确指引", want)
		}
	}

	// 2. 全文不得出现「唯有……才手工删除」这类放行句式，以及旧的一句话修法。
	for _, banned := range []string{
		"才手工删除",
		"才手动删除",
		"删掉残留的 " + bt + "-wal" + bt + "/" + bt + "-shm" + bt + " 就能正常迁移",
		"删掉它们（这两个是 SQLite 的 WAL 临时文件",
	} {
		if strings.Contains(text, banned) {
			t.Fatalf("upgrade.md 仍在指导用户删 WAL: %q", banned)
		}
	}

	// 3. 逐段扫描：任何「旁路文件 + 删除动作」都必须带否定或自动语义。
	for _, problem := range docViolations(text) {
		t.Errorf("upgrade.md 违反「主语/否定」判据: %s", problem)
	}

	// 4. 第五节报 malformed 的小节：不能再有任何手工删的说法，而且必须给出
	//    「用快照恢复 + 打包日志与快照提 issue」这条出路。
	section := docSection(text, "### 报 "+bt+"database disk image is malformed"+bt)
	if section == "" {
		t.Fatal("upgrade.md 找不到「报 database disk image is malformed」小节")
	}
	for _, word := range manualDeleteWords {
		if strings.Contains(section, word) {
			t.Fatalf("报 malformed 小节仍出现「%s」", word)
		}
	}
	for _, want := range []string{
		"不要动 " + bt + "data/" + bt + " 里的任何文件",
		"data/backups/",
		"logs/launcher.log",
		"issue",
	} {
		if !strings.Contains(section, want) {
			t.Fatalf("报 malformed 小节的出路缺少 %q", want)
		}
	}
	// 小节自身也要过一遍主语/否定判据，防止「换个位置又写回来」。
	for _, problem := range docViolations(section) {
		t.Errorf("upgrade.md 报 malformed 小节违反判据: %s", problem)
	}
}

// TestUpgradeDocWALGuardCatchesRephrasedDeleteAdvice 自检判据本身。
//
// 只测真文档通过是不够的：旧断言同样能通过修复前的文档，漏的正是「换个说法」。
// 这里用评审指出的原文和几种常见改写当反例，确认判据会拒绝；再用几条合法说法
// 确认不会误伤。
func TestUpgradeDocWALGuardCatchesRephrasedDeleteAdvice(t *testing.T) {
	reject := []string{
		// 评审 P1-1 指出的原文（第 113-117 行）。
		strings.Join([]string{
			"4. **只有在上面都不管用、且你确认这个库没有正在运行的服务端进程时**，才手工删除",
			"   " + bt + "data/rf4server.db-wal" + bt + " 和 " + bt + "data/rf4server.db-shm" + bt + "，然后重新启动。",
			"> 手工删 " + bt + "-wal" + bt + "/" + bt + "-shm" + bt + " 是最后手段，不是第一步。",
		}, nl),
		// 同义改写：不带「手工」二字。
		"实在不行就把 " + bt + "data/rf4server.db-wal" + bt + " 和 " + bt + "data/rf4server.db-shm" + bt + " 删掉再启动。",
		"如果还是报错，把 -wal 和 -shm 清掉再启动即可。",
		// 带「确认没有进程」前提的改写——评审特别指出这个前提不成立。
		"确认没有 seed 进程后，可以手动删除 " + bt + "data/rf4server.db-shm" + bt + "。",
		"只有确认库没人用，才手工删除 " + bt + "data/rf4server.db-wal" + bt + "。",
		// 直接说删旁路文件。
		"如果还是报错，就手工删掉旁路文件。",
	}
	for _, snippet := range reject {
		if problems := docViolations(snippet); len(problems) == 0 {
			t.Errorf("判据漏掉了这种改写：%s", quoteOneLine(snippet))
		}
	}

	accept := []string{
		// 主语是启动器：合法。
		"启动器会先整份备份，只在迁移确实报库损坏时才清理 " + bt + "data/rf4server.db-wal" + bt + "、" +
			bt + "data/rf4server.db-shm" + bt + " 并自动重试一次。",
		// 否定语义：合法。
		"**不会无条件删 WAL。** 正常重启时 " + bt + "-wal" + bt + " 里可能还有已提交但未合并的进度。",
		// 还原语义：合法。
		"把快照里的 " + bt + "rf4server.db-wal" + bt + " / " + bt + "-shm" + bt + " 一起复制回去（那是当时库的真实状态）。",
		// 表格里的文件归属陈述：合法。
		strings.Join([]string{
			"| 文件 | 实际归属 |",
			"| --- | --- |",
			"| " + bt + "rf4server.db-wal" + bt + " | 新版启动时写的 |",
		}, nl),
		// 「不要自己动手删」的警告本身：合法。
		"**不要自己动手删 " + bt + "-wal" + bt + "/" + bt + "-shm" + bt + "。** 正常重启时 " + bt + "-wal" + bt + " 里可能还有已提交但未合并的" +
			"玩家进度，手工删掉会静默丢数据。",
	}
	for _, snippet := range accept {
		if problems := docViolations(snippet); len(problems) != 0 {
			t.Errorf("判据误伤了合法说法 %q: %v", quoteOneLine(snippet), problems)
		}
	}
}
