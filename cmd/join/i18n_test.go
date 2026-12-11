//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
)

func TestParseLanguageOverride(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--lang", "en"}, "en"},
		{[]string{"--lang=fr"}, "fr"},
		{[]string{"--server", "127.0.0.1:443", "--lang", "ru"}, "ru"},
		{[]string{"--lang"}, ""},
	} {
		if got := scanLanguageArg(tc.args); got != tc.want {
			t.Fatalf("scanLanguageArg(%v)=%q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestConfigPersistsLanguage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	cfg := config{Cert: "server.crt", Region: "CN", Language: "ru"}
	if err := saveConfigAt(path, cfg, dir); err != nil {
		t.Fatal(err)
	}
	loaded, _ := loadConfigAt(path, dir)
	if loaded.Language != "ru" {
		t.Fatalf("loaded language=%q, want ru", loaded.Language)
	}
}

func TestStartupLanguageMigrationPersistsAcrossSystemChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	cfg := config{Cert: "server.crt", Region: "CN", Language: "fr"}
	if err := saveConfigAt(path, cfg, dir); err != nil {
		t.Fatal(err)
	}

	loaded, _ := loadConfigAt(path, dir)
	if !reconcileStartupLanguage(&loaded, "zh-CN") {
		t.Fatal("旧配置初始化 system_language 时应标记为已修改")
	}
	if loaded.Language != "fr" || loaded.SystemLanguage != "zh" {
		t.Fatalf("初始化系统基准后配置错误: language=%q system=%q", loaded.Language, loaded.SystemLanguage)
	}
	if err := saveConfigAt(path, loaded, dir); err != nil {
		t.Fatal(err)
	}

	reloaded, _ := loadConfigAt(path, dir)
	if reloaded.Language != "fr" || reloaded.SystemLanguage != "zh" {
		t.Fatalf("初始化结果未落盘: language=%q system=%q", reloaded.Language, reloaded.SystemLanguage)
	}
	if !reconcileStartupLanguage(&reloaded, "en-US") {
		t.Fatal("系统语言变化时应标记为已修改")
	}
	if reloaded.Language != "" || reloaded.SystemLanguage != "en" {
		t.Fatalf("系统语言变化后配置错误: language=%q system=%q", reloaded.Language, reloaded.SystemLanguage)
	}
	if err := saveConfigAt(path, reloaded, dir); err != nil {
		t.Fatal(err)
	}
	final, _ := loadConfigAt(path, dir)
	if final.Language != "" || final.SystemLanguage != "en" {
		t.Fatalf("系统语言变化结果未落盘: language=%q system=%q", final.Language, final.SystemLanguage)
	}
}

func TestDialogLanguageCyclePersistsAndTranslates(t *testing.T) {
	old := currentJoinLanguage()
	t.Cleanup(func() { setJoinLanguage(old) })
	setJoinLanguage("zh")

	dir := t.TempDir()
	d := &joinDialog{
		path:   filepath.Join(dir, "join.json"),
		base:   config{Cert: "server.crt", Region: "CN", Language: "zh"},
		local:  config{Cert: "server.crt", Region: "CN", Language: "zh"},
		result: runtimeConfig{Config: config{Cert: "server.crt", Region: "CN", Language: "zh"}},
		lang:   "zh",
	}
	d.cycleLanguage()
	if d.lang != "en" || currentJoinLanguage() != "en" {
		t.Fatalf("language after cycle: dialog=%q global=%q", d.lang, currentJoinLanguage())
	}
	if got := joinText("服务器地址"); got != "Server address" {
		t.Fatalf("translated server label=%q", got)
	}
	loaded, _ := loadConfigAt(d.path, dir)
	if loaded.Language != "en" {
		t.Fatalf("persisted language=%q, want en", loaded.Language)
	}
}

func TestDialogLanguageButtonFitsHeader(t *testing.T) {
	d := &joinDialog{scale: 1, lang: "en"}
	l := d.layout(880, 556)
	if l.language.W <= 0 || l.language.H <= 0 {
		t.Fatalf("language button has no size: %+v", l.language)
	}
	if l.language.X+l.language.W > l.close.X {
		t.Fatalf("language button overlaps close button: language=%+v close=%+v", l.language, l.close)
	}
	if l.title.X+l.title.W > l.language.X {
		t.Fatalf("title overlaps language button: title=%+v language=%+v", l.title, l.language)
	}
}

func TestDialogLanguageDropdownSelectPersists(t *testing.T) {
	old := currentJoinLanguage()
	t.Cleanup(func() { setJoinLanguage(old) })
	setJoinLanguage("zh")

	dir := t.TempDir()
	d := &joinDialog{
		path:   filepath.Join(dir, "join.json"),
		base:   config{Cert: "server.crt", Region: "CN", Language: "zh"},
		local:  config{Cert: "server.crt", Region: "CN", Language: "zh"},
		result: runtimeConfig{Config: config{Cert: "server.crt", Region: "CN", Language: "zh"}},
		lang:   "zh",
		scale:  1.0,
	}

	d.selectLanguage("ru")
	if d.lang != "ru" || currentJoinLanguage() != "ru" {
		t.Fatalf("after selectLanguage(ru): dialog=%q global=%q", d.lang, currentJoinLanguage())
	}
	loaded, _ := loadConfigAt(d.path, dir)
	if loaded.Language != "ru" {
		t.Fatalf("persisted language=%q, want ru", loaded.Language)
	}

	// 日语已取消支持：选择 ja 回退到默认中文。
	d.selectLanguage("ja")
	if d.lang != "zh" {
		t.Fatalf("日语已取消支持，selectLanguage(ja) 应回退 zh，实得 %q", d.lang)
	}

	d.selectLanguage("fr")
	if d.lang != "fr" || currentJoinLanguage() != "fr" {
		t.Fatalf("after selectLanguage(fr): dialog=%q global=%q", d.lang, currentJoinLanguage())
	}
	loaded, _ = loadConfigAt(d.path, dir)
	if loaded.Language != "fr" {
		t.Fatalf("persisted language=%q, want fr", loaded.Language)
	}

	// 验证展开下拉菜单后 layout 选项与非空区域无误
	l := d.layout(dialogWidth, dialogHeight)
	if l.langMenu.W <= 0 || l.langMenu.H <= 0 || len(l.langOptions) != 4 || len(l.langOptions) != len(joini18n.Supported()) {
		t.Fatalf("invalid language dropdown geometry: menu=%+v opts=%d", l.langMenu, len(l.langOptions))
	}

	// 验证启动台底部常驻提示文案在非中文语言下已正确翻译
	const noteSrc = "服务器地址可填本机、局域网或公网；密码只用于本次登录，不落盘。"
	for _, lang := range []string{"en", "fr", "ru"} {
		setJoinLanguage(lang)
		for _, src := range []string{noteSrc, lanUsageDisclaimer} {
			got := joinText(src)
			if got == "" || got == src {
				t.Fatalf("lang=%s 未翻译提示文案: %q", lang, got)
			}
		}
	}
}

func mockWindowsLanguageForTest(t *testing.T, preferred string, langID uint16, localeName string) {
	t.Helper()
	oldPref := detectWindowsPreferredUILangFn
	oldID := detectWindowsDefaultUILangIDFn
	oldLocale := detectWindowsDefaultLocaleNameFn
	t.Cleanup(func() {
		detectWindowsPreferredUILangFn = oldPref
		detectWindowsDefaultUILangIDFn = oldID
		detectWindowsDefaultLocaleNameFn = oldLocale
	})
	detectWindowsPreferredUILangFn = func() string { return preferred }
	detectWindowsDefaultUILangIDFn = func() uint16 { return langID }
	detectWindowsDefaultLocaleNameFn = func() string { return localeName }
}

func TestSystemJoinLanguageDetectsWindowsLanguageAndDefaultsToZH(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")

	// 1) 首选 Windows 显示语言（GetUserPreferredUILanguages）
	for _, tc := range []struct {
		tag  string
		want string
	}{
		{"en-US", "en"},
		{"ru-RU", "ru"},
		{"ja-JP", "zh"},
		{"fr-FR", "fr"},
		{"zh-CN", "zh"},
		{"zh-TW", "zh"},
		// 未匹配到的系统语言必须回退到中文，不能被 LANG 环境变量带偏。
		{"de-DE", "zh"},
		{"ko-KR", "zh"},
	} {
		mockWindowsLanguageForTest(t, tc.tag, 0, "")
		if got := systemJoinLanguage(); got != tc.want {
			t.Fatalf("preferred=%q -> systemJoinLanguage()=%q, want %q", tc.tag, got, tc.want)
		}
	}

	// 2) 回退 GetUserDefaultUILanguage LANGID
	for _, tc := range []struct {
		langID uint16
		want   string
	}{
		{0x0409, "en"},
		{0x0419, "ru"},
		{0x0411, "zh"},
		{0x040c, "fr"},
		{0x0804, "zh"},
		{0x0407, "zh"},
	} {
		mockWindowsLanguageForTest(t, "", tc.langID, "")
		if got := systemJoinLanguage(); got != tc.want {
			t.Fatalf("langID=0x%04x -> systemJoinLanguage()=%q, want %q", tc.langID, got, tc.want)
		}
	}

	// 3) 再回退 GetUserDefaultLocaleName
	mockWindowsLanguageForTest(t, "", 0, "ru-RU")
	if got := systemJoinLanguage(); got != "ru" {
		t.Fatalf("localeName=ru-RU -> systemJoinLanguage()=%q, want ru", got)
	}
	mockWindowsLanguageForTest(t, "", 0, "es-ES")
	if got := systemJoinLanguage(); got != "zh" {
		t.Fatalf("unmatched localeName=es-ES -> systemJoinLanguage()=%q, want zh", got)
	}
}

func TestSystemGameRegionMatchesWindowsLanguageAndDefaultsToCN(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")

	for _, tc := range []struct {
		tag  string
		want string
	}{
		{"zh-CN", "CN"},
		{"zh-TW", "CN"},
		{"en-US", "EN"},
		{"en-GB", "EN"},
		{"ru-RU", "RU"},
		{"fr-FR", "FR"},
		{"ja-JP", "CN"},
		{"de-DE", "DE"},
		{"pl-PL", "PL"},
		{"ko-KR", "KR"},
		{"es-ES", "ES"},
		{"pt-BR", "PT"},
		{"it-IT", "IT"},
		{"ar-SA", "CN"},
		{"sv-SE", "CN"},
	} {
		mockWindowsLanguageForTest(t, tc.tag, 0, "")
		if got := systemGameRegion(); got != tc.want {
			t.Fatalf("preferred=%q -> systemGameRegion()=%q, want %q", tc.tag, got, tc.want)
		}
	}

	// 空 Windows 语言与空环境变量时回退 CN。
	t.Setenv("LANG", "")
	mockWindowsLanguageForTest(t, "", 0, "")
	if got := systemGameRegion(); got != "CN" {
		t.Fatalf("empty system language -> systemGameRegion()=%q, want CN", got)
	}

	// LANGID 回退校验
	for _, tc := range []struct {
		langID uint16
		want   string
	}{
		{0x0409, "EN"},
		{0x0419, "RU"},
		{0x0411, "CN"},
		{0x0407, "DE"},
		{0x0401, "CN"},
	} {
		mockWindowsLanguageForTest(t, "", tc.langID, "")
		if got := systemGameRegion(); got != tc.want {
			t.Fatalf("langID=0x%04x -> systemGameRegion()=%q, want %q", tc.langID, got, tc.want)
		}
	}
}

func TestPackagedDefaultsAndSaveConfigFollowWindowsRegionWithoutFreezing(t *testing.T) {
	oldRegion := packagedRegion
	t.Cleanup(func() { packagedRegion = oldRegion })
	packagedRegion = ""

	mockWindowsLanguageForTest(t, "ru-RU", 0, "")
	if got := packagedDefaults().Region; got != "RU" {
		t.Fatalf("Windows ru-RU -> packagedDefaults().Region=%q, want RU", got)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	loaded, _ := loadConfigAt(path, dir)
	if loaded.Region != "RU" || loaded.regionFromLocal || loaded.localRegion != "" {
		t.Fatalf("首次加载区域来源异常: %+v", loaded)
	}
	loaded.GamePath = `D:\Games\RF4\rf4_x64.exe`
	if err := saveConfigAt(path, loaded, dir); err != nil {
		t.Fatal(err)
	}
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(rawBytes, &rawMap); err != nil {
		t.Fatal(err)
	}
	if _, hasRegion := rawMap["region"]; hasRegion {
		t.Fatalf("未显式设置 region 时不应固化进 join.json: %s", string(rawBytes))
	}
	if _, hasLang := rawMap["language"]; hasLang {
		t.Fatalf("未手动切换语言时不应固化进 join.json: %s", string(rawBytes))
	}

	// 系统语言切换为英文或未匹配语言后，再次加载应实时跟随。
	mockWindowsLanguageForTest(t, "en-US", 0, "")
	if reloaded, _ := loadConfigAt(path, dir); reloaded.Region != "EN" {
		t.Fatalf("切换 Windows 语言到 en-US 后未实时跟随: got=%q want=EN", reloaded.Region)
	}
	mockWindowsLanguageForTest(t, "sv-SE", 0, "")
	if reloaded, _ := loadConfigAt(path, dir); reloaded.Region != "CN" {
		t.Fatalf("未匹配语言 sv-SE 应默认 CN: got=%q want=CN", reloaded.Region)
	}

	// 显式写入 join.json 的 region 必须被保留，不被系统语言覆盖。
	explicitJSON := `{"cert":"server.crt","game_path":"D:\\Games\\RF4\\rf4_x64.exe","region":"EU"}`
	if err := os.WriteFile(path, []byte(explicitJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	mockWindowsLanguageForTest(t, "en-US", 0, "")
	explicitCfg, _ := loadConfigAt(path, dir)
	if explicitCfg.Region != "EU" || !explicitCfg.regionFromLocal {
		t.Fatalf("显式本地 region 未生效: %+v", explicitCfg)
	}
	if err := saveConfigAt(path, explicitCfg, dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"region": "EU"`) {
		t.Fatalf("显式本地 region 在保存后丢失: %s", string(b))
	}

	// 显式构建期 packagedRegion 优先于系统语言。
	packagedRegion = "US"
	if got := packagedDefaults().Region; got != "US" {
		t.Fatalf("显式 packagedRegion=US 应覆盖系统语言: got=%q", got)
	}
}

func TestSelectLanguageUpdatesLaunchRegionAndPersists(t *testing.T) {
	old := currentJoinLanguage()
	t.Cleanup(func() { setJoinLanguage(old) })
	setJoinLanguage("zh")
	clearRuntimeEnv(t)
	mockWindowsLanguageForTest(t, "zh-CN", 0, "")

	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	base := config{
		Host:            "127.0.0.1",
		Port:            443,
		Cert:            "server.crt",
		Region:          "CN",
		localRegion:     "CN",
		regionFromLocal: true,
	}
	d := &joinDialog{
		path:   path,
		base:   base,
		local:  base,
		result: runtimeConfig{Config: base},
		lang:   "zh",
	}

	// 1) 切换四种界面语言时，启动区域必须立即同步。
	cases := []struct {
		lang       string
		wantRegion string
	}{
		{"en", "EN"},
		{"fr", "FR"},
		{"ru", "RU"},
		{"zh", "CN"},
	}
	for _, tc := range cases {
		d.selectLanguage(tc.lang)
		if d.base.Region != tc.wantRegion || d.local.Region != tc.wantRegion || d.result.Config.Region != tc.wantRegion {
			t.Fatalf("selectLanguage(%q) region mismatch: base=%q local=%q result=%q want=%q",
				tc.lang, d.base.Region, d.local.Region, d.result.Config.Region, tc.wantRegion)
		}

		// 重新加载 join.json 并经过 runtimeResolver 解析，启动携带的 Region 仍应跟随所选语言。
		reloaded, _ := loadConfigAt(path, dir)
		if reloaded.Language != tc.lang {
			t.Fatalf("persisted language=%q, want %q", reloaded.Language, tc.lang)
		}
		resolver := runtimeResolver{exeDir: dir, cacheDir: t.TempDir()}
		resolved, err := resolver.resolveLocal(reloaded, runtimeOverrides{})
		if err != nil {
			t.Fatal(err)
		}
		if resolved.Config.Region != tc.wantRegion {
			t.Fatalf("resolved region for saved language %q = %q, want %q", tc.lang, resolved.Config.Region, tc.wantRegion)
		}
	}

	// 2) 后台 init 完成时（即使远程/本地默认是 CN），不能覆盖玩家已选择的语言对应区域。
	d.selectLanguage("ru")
	d.initResult = &initTaskResult{
		Resolved: runtimeConfig{Config: config{Host: "127.0.0.1", Port: 443, Region: "CN", Cert: "server.crt"}},
	}
	d.applyInitResult()
	if d.base.Region != "RU" || d.local.Region != "RU" || d.result.Config.Region != "RU" {
		t.Fatalf("applyInitResult 覆盖了已选语言区域: base=%q local=%q result=%q",
			d.base.Region, d.local.Region, d.result.Config.Region)
	}

	// 3) 显式 --region / RF4_JOIN_REGION 优先级高于界面语言选择。
	t.Setenv("RF4_JOIN_REGION", "EU")
	d.selectLanguage("fr")
	if d.result.Config.Region != "RU" {
		t.Fatalf("RF4_JOIN_REGION 锁定时 selectLanguage 不应改写当前区域: got=%q want=RU", d.result.Config.Region)
	}
	reloaded, _ := loadConfigAt(path, dir)
	resolver := runtimeResolver{exeDir: dir, cacheDir: t.TempDir()}
	resolvedEnv, err := resolver.resolveLocal(reloaded, runtimeOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if resolvedEnv.Config.Region != "EU" {
		t.Fatalf("RF4_JOIN_REGION 应优先于界面语言: got=%q want=EU", resolvedEnv.Config.Region)
	}
	resolvedCLI, err := resolver.resolveLocal(reloaded, runtimeOverrides{Region: "us"})
	if err != nil {
		t.Fatal(err)
	}
	if resolvedCLI.Config.Region != "US" {
		t.Fatalf("--region 应优先于环境变量与界面语言: got=%q want=US", resolvedCLI.Config.Region)
	}
}
