package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/dataguard"
	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
)

// 本文件回答一个问题：**现在能不能确认 data/rf4server.db 是独占的**。
//
// 为什么必须有这道关卡：seed.exe 迁移会改写主库，迁移失败后的回滚会拿快照**覆盖**
// 主库。这两件事的前提都是「没有第二个进程在用这个库」。服务端可能不是本 launcher
// 拉起的——join.exe 的「服务器管理」、一键启动服务端.cmd、上一次会话遗留的 launcher
// 都能让 gateway/gameserver/admin 一直在跑。那种情况下：
//
//   - 迁移：seed.exe 撞上活库的写锁，报错通常不是「库损坏」（是被占用），
//     于是走到回滚分支；
//   - 回滚：Restore() 会覆盖 data/，而另一个进程仍在往这个库里写，
//     等于把活库从底下抽掉。
//
// 所以判据放在**动手之前**：只要无法确认独占，就既不迁移也不回滚。
// 判据只看进程与端口，不打开数据库——仓库约定 launcher 只走 rf4ss 的二进制边界，
// 不 import 服务端实现、不读 SQLite。

// scanPortStates 取端口快照。测试通过 app.portStatesFn 注入假快照：
// 「有外部服务端在跑」在单测里没法真的拉起一组进程，没有这个接缝就只能测空气。
func (a *app) scanPortStates() []portscan.State {
	if a.portStatesFn != nil {
		return a.portStatesFn()
	}
	return a.portStates()
}

// runningExternalServers 返回本发布包里正在跑、但不归当前 supervisor 管的服务端进程。
//
// 归属判据复用 adoptExternalServers 的那一套（portscan.Classify：进程名 + 所在目录
// 落在本包 serverDir 之下），所以「接管」与「迁移保护」对同一个进程给出同一个答案，
// 不会出现「接管认为它是自己人、迁移认为它是外人」这种自相矛盾。
func (a *app) runningExternalServers() []portscan.Occupant {
	if a.sup == nil {
		return nil
	}
	self := a.selfPIDs()
	serverDir := a.serverDir()
	return adoptTargets(a.scanPortStates(), self, serverDir)
}

func (a *app) checkSaveMigrationSource(source string) error {
	var listeners map[int][]portscan.Occupant
	var err error
	if a.saveMigrationListenersFn != nil {
		listeners, err = a.saveMigrationListenersFn()
	} else {
		listeners, err = portscan.Listeners()
	}
	if err != nil {
		return fmt.Errorf("无法确认旧版本服务端是否停止，已取消迁移: %w", err)
	}
	seen := make(map[int]bool)
	var found []string
	for _, occupants := range listeners {
		for i := range occupants {
			occ := &occupants[i]
			if seen[occ.PID] || portscan.Classify(occ, nil, source) != portscan.OwnerServer {
				continue
			}
			seen[occ.PID] = true
			name := occ.Name
			if name == "" {
				name = "服务端进程"
			}
			found = append(found, fmt.Sprintf("%s（PID %d）", name, occ.PID))
		}
	}
	if len(found) != 0 {
		return fmt.Errorf("旧版本目录的服务端仍在运行（%s），请先停止它再迁移", strings.Join(found, "、"))
	}
	return nil
}

// supervisedRunning 返回当前由 supervisor 托管且确实在运行的服务端进程名。
func (a *app) supervisedRunning() []string {
	if a.sup == nil {
		return nil
	}
	var out []string
	for _, p := range a.sup.Status() {
		if p.State == supervisor.StateRunning || p.State == supervisor.StateStarting || p.State == supervisor.StateBackoff {
			out = append(out, p.Name)
		}
	}
	return out
}

// databaseExclusiveReason 判断「现在能否确认主库无人使用」。
// 空串表示可以；非空是一句可直出的原因，用来拼进日志与界面错误。
func (a *app) databaseExclusiveReason() string {
	if names := a.supervisedRunning(); len(names) > 0 {
		return "本控制器托管的服务端仍在运行（" + strings.Join(names, "、") + "）"
	}
	occ := a.runningExternalServers()
	if len(occ) == 0 {
		return ""
	}
	parts := make([]string, 0, len(occ))
	for _, o := range occ {
		name := o.Name
		if name == "" {
			name = "服务端进程"
		}
		parts = append(parts, fmt.Sprintf("%s（PID %d）", name, o.PID))
	}
	return "检测到本发布包的服务端进程仍在运行（" + strings.Join(parts, "、") + "）"
}

// setMigrationPending 记录/清除「本次进程内仍有未完成的迁移」。
//
// 广义覆盖所有"迁移没成功"的原因：外部服务端独占、备份失败、seed.exe 最终失败。
// 只在 prepareServer() 完全成功返回时清除；任何错误路径都置 true，这样后续
// start/restart 入口能看到"schema 可能还没升级"，不会绕过迁移直接带着旧库启动。
func (a *app) setMigrationPending(v bool) {
	state := ""
	if !v {
		state = dataDirectoryState(a.dataGuard())
	}
	a.migrationMu.Lock()
	a.migrationSkipped = v
	if !v {
		a.migrationState = state
	}
	a.migrationMu.Unlock()
}

func (a *app) recordMigrationStateIfExclusive() {
	if a.databaseExclusiveReason() != "" {
		return
	}
	state := dataDirectoryState(a.dataGuard())
	a.migrationMu.Lock()
	a.migrationState = state
	a.migrationMu.Unlock()
}

// migrationIsPending 读取「迁移未完成」标记（只读，不清除）。
// 所有 start/restart 路径在调 StartAll/StartOne/RestartOne 之前都先看它：
// 为 true → 必须 ensureMigrationReady；为 false → schema 已是最新，直接启动。
func (a *app) migrationIsPending() bool {
	a.migrationMu.Lock()
	defer a.migrationMu.Unlock()
	return a.migrationSkipped
}

// dataDirectoryState detects data files replaced while the panel remains open.
func dataDirectoryState(guard *dataguard.Guard) string {
	if guard == nil {
		return ""
	}
	var state strings.Builder
	for _, path := range append([]string{guard.DBPath()}, guard.Sidecars()...) {
		info, err := os.Stat(path)
		if err != nil {
			state.WriteString(filepath.Base(path) + ":missing;")
			continue
		}
		fmt.Fprintf(&state, "%s:%d:%d;", filepath.Base(path), info.Size(), info.ModTime().UnixNano())
	}
	return state.String()
}

// ensureMigrationReady 在启动任何服务端进程前确认迁移已完成。
//
// 机制：先用 TryLock 尝试拿 migrateMu——如果另一个 goroutine 正在跑
// prepareServerLocked（备份→seed→回滚），这里拿不到锁，直接返回
// "迁移正在进行中，请稍候"，HTTP handler 不阻塞用户。
// 拿到锁后，migrationIsPending=false 直接放行；true 则在锁内执行
// prepareServerLocked（不会再死锁，因为两个函数都假定调用方持锁）。
//
// 所有 StartAll / StartOne / RestartOne / RestartOne("admin") 入口必须走这道门。
func (a *app) ensureMigrationReady() error {
	if !a.migrateMu.TryLock() {
		return errors.New("迁移正在进行中，请稍候")
	}
	defer a.migrateMu.Unlock()

	if !a.migrationIsPending() {
		a.migrationMu.Lock()
		previous := a.migrationState
		a.migrationMu.Unlock()
		if previous == "" || previous == dataDirectoryState(a.dataGuard()) {
			return nil
		}
		a.setMigrationPending(true)
	}
	return a.prepareServerLocked()
}

// waitDataExclusive 在刚结束外部服务端之后等一小会儿再判定独占。
//
// 需要它的原因：Kill 返回只代表「结束指令已下达」，进程退出与 TCP 监听条目消失
// 之间还有一小段窗口。刚接管完就立刻扫描，很容易把「正在退出」误判成「仍在运行」，
// 于是迁移又被自己挡住一次——用户点了「接管并重启」却还是失败，比不提示更糟。
func (a *app) waitDataExclusive(timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	for {
		reason := a.databaseExclusiveReason()
		if reason == "" || time.Now().After(deadline) {
			return reason
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// migrationBlockedMessage 把「不能迁移」说成用户能照做的一句话。
//
// 为什么不自动接管（像面板「接管并重启」那样先结束外部服务端）：
// 冷启动时用户很可能正是「服务端正跑着、玩家还在线」才打开控制中心。自动结束
// 会让在线玩家直接掉线，这个决定不该由一次后台迁移替用户做；面板首页已经把
// 「接管并重启」摆在显眼位置，让用户自己选。
func migrationBlockedMessage(reason string) string {
	return reason + "；已跳过数据库迁移，以免改写正在使用的 data/rf4server.db。" +
		"请先在面板点「接管并重启」，或退出旧服务端后重新启动控制中心。"
}
