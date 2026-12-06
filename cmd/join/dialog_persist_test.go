package main

// 一键加入窗口的输入持久化：服务器/账号/游戏目录写回 join.json，密码不落盘。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func basePersistConfig() config {
	return config{
		Server:      "1.2.3.4:8443",
		Account:     "old_user",
		GamePath:    `D:\Games\RF4\rf4_x64.exe`,
		Cert:        "server.crt",
		localCert:   "server.crt",
		Region:      "CN",
		localRegion: "CN",
	}
}

func TestMergePersistableInputServerAndAccount(t *testing.T) {
	base := basePersistConfig()
	cfg, changed := mergePersistableInput(base, true, false, "5.6.7.8:9443", " new_user ", `E:\RF4\rf4_x64.exe`)
	if !changed {
		t.Fatal("服务器/账号/目录变化应判定为需要保存")
	}
	if cfg.Server != "5.6.7.8:9443" || cfg.Account != "new_user" || cfg.GamePath != `E:\RF4\rf4_x64.exe` {
		t.Fatalf("合并结果异常: %+v", cfg)
	}

	// 服务器由命令行/环境变量锁定时不得覆盖玩家配置，但账号仍要保存。
	locked, changed := mergePersistableInput(base, true, true, "9.9.9.9:443", "locked_user", "")
	if !changed || locked.Server != base.Server {
		t.Fatalf("锁定服务器不应写入: %+v changed=%v", locked, changed)
	}
	if locked.Account != "locked_user" {
		t.Fatalf("锁定时账号仍应保存: %+v", locked)
	}

	// 非法服务器文本保留旧值，账号/目录不受影响。
	cfg, changed = mergePersistableInput(base, true, false, "not a host", "u2", "")
	if !changed || cfg.Server != base.Server || cfg.Account != "u2" || cfg.GamePath != "" {
		t.Fatalf("非法服务器应保留旧值: %+v changed=%v", cfg, changed)
	}

	// 没有变化时不应触发写盘。
	if _, changed = mergePersistableInput(base, false, false, "1.2.3.4:8443", "old_user", base.GamePath); changed {
		t.Fatal("输入未变化时不应判定为需要保存")
	}

	// 窗口里填的是游戏根目录时，join.json 仍统一存 rf4_x64.exe。
	cfg, changed = mergePersistableInput(base, false, false, "1.2.3.4:8443", "old_user", `F:\Games\RF4`)
	if !changed || !strings.EqualFold(cfg.GamePath, `F:\Games\RF4\rf4_x64.exe`) {
		t.Fatalf("目录应补全为 rf4_x64.exe: %+v changed=%v", cfg, changed)
	}
}

func TestPersistUserInputRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	base := basePersistConfig()
	if err := saveConfigAt(path, base, dir); err != nil {
		t.Fatalf("初始化 join.json 失败: %v", err)
	}

	d := &joinDialog{
		base: base,
		path: path,
		fields: [4]inputField{
			newInputField("", 0),
			newInputField("", 0),
			newSecretInputField("", 0),
			newInputField("", 0),
		},
	}
	d.fields[targetServer] = newInputField("5.6.7.8:9443", 260)
	d.fields[targetAccount] = newInputField("player01", 128)
	d.fields[targetPassword] = newSecretInputField("super-secret", 256)
	d.fields[targetGame] = newInputField(`E:\RF4\rf4_x64.exe`, 260)
	d.serverDirty = true
	d.persistUserInput()
	if d.saveHint == "" {
		t.Fatal("保存成功后应给出提示")
	}
	if d.lastPersisted == "" {
		t.Fatal("保存成功后应记录快照，避免重复写盘")
	}

	got, _ := loadConfigAt(path, dir)
	if got.Server != "5.6.7.8:9443" || got.Account != "player01" || got.GamePath != `E:\RF4\rf4_x64.exe` {
		t.Fatalf("join.json 回读不一致: %+v", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == "" || strings.Contains(string(raw), "super-secret") || strings.Contains(string(raw), "password") {
		t.Fatalf("密码不得写入 join.json: %s", raw)
	}

	// 相同输入再次保存不应重复写盘。
	before := d.lastPersisted
	d.persistUserInput()
	if d.lastPersisted != before {
		t.Fatal("重复保存应保持同一快照")
	}

	// 清空账号/目录也要落盘，避免下次又冒出旧值。
	d.fields[targetAccount] = newInputField("", 128)
	d.fields[targetGame] = newInputField("", 260)
	d.persistUserInput()
	got, _ = loadConfigAt(path, dir)
	if got.Account != "" || got.GamePath != "" {
		t.Fatalf("清空后应持久化为空: %+v", got)
	}
}
