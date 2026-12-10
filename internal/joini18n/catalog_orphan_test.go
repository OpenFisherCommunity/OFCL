package joini18n

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// 本文件守住「翻译表里不留孤儿键」这条契约。
//
// 背景（评审 P2 的延伸）：#33 这个 PR 只做「登录并入启动按钮」，但它的
// catalog.go 里混进了 16 条属于 #31「数据迁移」页的文案——那页的绘制代码
// 根本不在本 PR 里。这些键在运行期永远不会被 Text() 查到，属于纯死重。
//
// 更糟的是那批键里有一条过时且有害的文案：
//   「4. 新版 data 里若残留 rf4server.db-wal / rf4server.db-shm，删掉它们。」
// #31 的评审已指出「删 WAL 会静默丢进度」并要求改写，而这份副本仍是旧说法。
// 留着它，下一个把迁移页接进来的人很可能直接拿来用——一句本该删掉的话，
// 就这样跟着翻译表活在仓库里。
//
// 判据：catalog 的每个键都必须能在某个非 catalog 的 Go 源码里找到它的
// **Go 字符串字面量形式**。用 strconv.Quote 生成字面量再直接 Contains，
// 比写正则稳：正则里反斜杠的层数极易写错，而错一次就会给出成片假阳性。

// catalogSourceRoots 是可能引用 joini18n 文案的源码目录（相对 internal/joini18n）。
var catalogSourceRoots = []string{"..", "../.."}

// catalogSelfPaths 是翻译表自身，不参与「谁引用了它」的统计。
var catalogSelfPaths = map[string]bool{
	filepath.Join("..", "catalog.go"):         true,
	filepath.Join("..", "i18n.go"):            true,
	filepath.Join("..", "i18n_test.go"):       true,
	filepath.Join("..", "i18n_fixes_test.go"): true,
}

// collectSourceBodies 读出仓库 Go 源码正文（**排除 joini18n 包自身**）。
//
// 排除自身是这条检查成立的前提：catalog.go 里每个键本身就写在这个包里，
// 把它算进「引用方」会让判据恒真。第一版写成「路径里不含分隔符才算本包」
// 正好写反了，结果 catalog.go 被当成引用者，363 个键全部「有引用」——
// 一条永远通过的测试比没有测试更糟，所以这里既修正判据，也用
// TestOrphanGuardIsNotVacuous 自检「扫描到一定数量的外部源码」。
func collectSourceBodies(t *testing.T) []string {
	t.Helper()
	pkgDir := mustAbs(t, ".")
	var bodies []string
	seen := map[string]bool{}
	for _, root := range catalogSourceRoots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			abs, absErr := filepath.Abs(path)
			if absErr != nil || seen[abs] {
				return nil
			}
			seen[abs] = true
			// joini18n 包自己的文件不参与：翻译表与被测包内的测试本来就会
			// 提到每个键（map 定义、完整性断言），算进来等于让检查恒真。
			if rel, relErr := filepath.Rel(pkgDir, abs); relErr == nil && !strings.HasPrefix(rel, "..") {
				return nil
			}
			body, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			bodies = append(bodies, string(body))
			return nil
		})
		if err != nil {
			t.Fatalf("扫描 %s: %v", root, err)
		}
	}
	return bodies
}

// TestOrphanGuardIsNotVacuous 自检：孤儿判据必须真的扫到了包外源码。
//
// 一条恒真的测试比没有测试更糟——第一版就是把排除条件写反，导致 catalog.go
// 自己成了「引用者」，363 个键全部通过。这条断言要求扫描到的外部源码数量
// 足够多，并且抽查一个**确定在用**的键能被判为「有引用」。
func TestOrphanGuardIsNotVacuous(t *testing.T) {
	bodies := collectSourceBodies(t)
	if len(bodies) < 20 {
		t.Fatalf("只扫到 %d 个包外 Go 文件，判据可能退化（catalog 有 %d 个键）", len(bodies), len(catalog))
	}
	// 这个键确定被 cmd/join 引用；若判据把包外源码也一起排除了，会在这里暴露。
	const knownUsed = "连接诊断"
	if _, ok := catalog[knownUsed]; !ok {
		t.Skipf("catalog 里没有基准键 %q，跳过抽查", knownUsed)
	}
	quoted := strconv.Quote(knownUsed)
	for _, body := range bodies {
		if strings.Contains(body, quoted) {
			return
		}
	}
	t.Fatalf("基准键 %q 在 %d 个包外源码里都找不到引用，判据已失效", knownUsed, len(bodies))
}

func mustAbs(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatalf("resolve %s: %v", rel, err)
	}
	return abs
}

// preexistingOrphans 是本 PR 之前就存在的孤儿翻译，作为基线固定住。
//
// 为什么需要基线而不是「所有孤儿都失败」：main 上已经有 17 条历史孤儿（例如
// 主题名、贡献者页文案），清理它们不属于本 PR 的范围，硬要求归零只会让这条
// 测试长期红着、然后被人加 `t.Skip` 掉——那才是真的失去守卫。
//
// 基线不装死：**新增**孤儿一律失败，且基线里某个键如果被删掉或被重新引用，
// 测试会提示缩减基线（见 TestOrphanBaselineIsAccurate），防止基线悄悄过期。
var preexistingOrphans = map[string]bool{
	"仅支持本地或局域网连接（禁止架设到公网）；密码只用于本次登录，不落盘。": true,
	"前往环境诊断": true,
	"名单来自仓库的提交记录。还有许多贡献者没有 git 账号或未使用 git 协作，他们的帮助同样重要，无法在此逐一列出。同时感谢广大玩家提供的 bug 反馈与参与测试，你们的每一条反馈都在让这个项目变得更好。": true,
	"密码来源与还原": true,
	"感谢每一位为本项目提交代码、反馈问题、参与测试的贡献者":     true,
	"支持本地或局域网游玩（禁止公网）；服务器、账号与目录会自动保存": true,
	"暗夜绯红": true,
	"本机 443 被其他程序占用，请先关闭占用程序":       true,
	"浅色 · 明亮护眼模式":                   true,
	"深色 · 石墨与绯樱红":                   true,
	"清爽浅色":                          true,
	"点击头像或名称可打开 GitHub 主页":          true,
	"环境诊断":                          true,
	"请填写服务器、账号和密码":                  true,
	"请输入局域网 IP，如 192.168.1.100:443": true,
	"返回": true,
	"连接诊断结果与自动修复 · 按 Esc 或「返回」回到连接设置": true,
}

// orphanKeys 返回 catalog 里没有任何包外源码引用的键。
func orphanKeys(t *testing.T) []string {
	t.Helper()
	bodies := collectSourceBodies(t)
	if len(bodies) < 20 {
		t.Fatalf("只扫到 %d 个包外 Go 文件，判据可能退化（catalog 有 %d 个键）", len(bodies), len(catalog))
	}
	var orphans []string
	for key := range catalog {
		quoted := strconv.Quote(key)
		found := false
		for _, body := range bodies {
			if strings.Contains(body, quoted) {
				found = true
				break
			}
		}
		if !found {
			orphans = append(orphans, key)
		}
	}
	sort.Strings(orphans)
	return orphans
}

// TestCatalogHasNoNewOrphanKeys 本 PR 不能再往翻译表里塞没人引用的键。
//
// 事故口径：本 PR 删掉了独立的「登录」按钮与「请先登录服务器」这条分支，
// 但 catalog 里对应的三条文案留着——它们是**这个 PR 自己造出来的**孤儿。
// 更早的一次提交还把 #31「数据迁移」页的 16 条文案一起带了进来，其中一条
// 是已被评审否决的「删掉它们（删 WAL）」。孤儿本身不影响运行，所以只能静态检查。
//
// 判据按基线比较，只对**新增**孤儿报错；历史遗留的 17 条记录在
// preexistingOrphans 里，清理它们不属于本 PR 范围。
func TestCatalogHasNoNewOrphanKeys(t *testing.T) {
	var introduced []string
	for _, key := range orphanKeys(t) {
		if !preexistingOrphans[key] {
			introduced = append(introduced, key)
		}
	}
	if len(introduced) == 0 {
		return
	}
	limit := len(introduced)
	if limit > 15 {
		limit = 15
	}
	for _, key := range introduced[:limit] {
		t.Errorf("本 PR 新增了孤儿翻译（没有任何源码引用）: %q", key)
	}
	if len(introduced) > limit {
		t.Errorf("……另有 %d 条新增孤儿未逐条列出", len(introduced)-limit)
	}
}

// TestOrphanBaselineIsAccurate 基线必须与真实状态一致。
//
// 两种漂移都要报出来：基线里的键已经不存在（删掉后该从基线移除），
// 或基线里的键现在又被引用了（说明有人接回了对应功能，基线该缩减）。
// 不做这一步，基线会变成一份没人维护的清单，下次真出现孤儿时没人知道
// 该不该把它加进基线。
func TestOrphanBaselineIsAccurate(t *testing.T) {
	orphans := map[string]bool{}
	for _, key := range orphanKeys(t) {
		orphans[key] = true
	}
	for key := range preexistingOrphans {
		if _, exists := catalog[key]; !exists {
			t.Errorf("基线里的键已从 catalog 删除，请从 preexistingOrphans 移除: %q", key)
			continue
		}
		if !orphans[key] {
			t.Errorf("基线里的键现在已有源码引用，请从 preexistingOrphans 移除: %q", key)
		}
	}
}

// TestCatalogHasNoStaleWALDeletionText 翻译表里不能留着「让用户删 WAL」的旧文案。
//
// #31 的评审已明确：-wal/-shm 可能带着已提交但未合并的进度，删掉会静默丢数据，
// 文案必须统一成「启动器备份后自动修复/回滚」。本 PR 曾把 #31 修复前的旧版本
// 一起带进来（那条键正是「删掉它们」）。这条断言守住它不再回来——即使将来有人
// 真的把迁移页接进来，也必须用修正后的文案。
func TestCatalogHasNoStaleWALDeletionText(t *testing.T) {
	for source, item := range catalog {
		if !strings.Contains(source, "删掉它们") {
			continue
		}
		t.Errorf("翻译表仍有「删掉它们」这条让用户删 WAL 的旧文案: %q → %+v", source, item)
	}
}

// TestRevokedRecoveryStringsAreTranslated 吊销恢复路径的文案必须五语齐全。
//
// 本 PR 新增了两条用户可见文案（按钮禁用态标签与吊销提示）。它们出现在
// 「用户被服务端踢下线、正卡在死路里」的时刻，英文/日文/法文/俄文用户看到中文
// 等于没提示。catalog 缺键时 Text() 会原样返回中文，不会报错，所以只能静态守。
func TestRevokedRecoveryStringsAreTranslated(t *testing.T) {
	sources := []string{
		"请重新输入密码后登录",
		"会话已被服务端吊销（密码被修改、账号被停用或登录失效），请重新输入密码后再启动",
	}
	for _, source := range sources {
		item, ok := catalog[source]
		if !ok {
			t.Errorf("catalog 缺少吊销恢复文案: %q", source)
			continue
		}
		for lang, value := range map[string]string{
			"en": item.En, "ja": item.Ja, "fr": item.Fr, "ru": item.Ru,
		} {
			if value == "" || value == source {
				t.Errorf("lang=%s 未翻译吊销恢复文案: %q", lang, source)
				continue
			}
			// 日文正文允许汉字（本来就用汉字）；拉丁/西里尔语言不该残留中文。
			if lang == "ja" {
				continue
			}
			if hasHan(value) {
				t.Errorf("lang=%s 译文仍含汉字: %q", lang, value)
			}
		}
	}
}
