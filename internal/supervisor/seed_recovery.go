package supervisor

import (
	"fmt"
	"strings"

	"github.com/OpenFisherCommunity/OFCL/internal/dataguard"
)

// PrepareSeedRetry 只在迁移前已有旁路文件且 seed 明确报告库损坏时修复。
// 首次打开可能已把混入的 WAL 写回主库，甚至自行删除 WAL，不能直接沿用现场。
func PrepareSeedRetry(g *dataguard.Guard, snap *dataguard.Snapshot, output []byte, busy func() string) (bool, error) {
	if snap == nil || !snap.HadSidecar {
		return false, nil
	}
	msg := strings.ToLower(string(output))
	// 不把 malformed JSON、配置损坏等无关错误当成丢弃 WAL 的依据。
	if !strings.Contains(msg, "database disk image is malformed") &&
		!strings.Contains(msg, "malformed database schema") &&
		!strings.Contains(msg, "sqlite_corrupt") &&
		!strings.Contains(msg, "file is not a database") {
		return false, nil
	}
	if reason := busy(); reason != "" {
		return false, fmt.Errorf("%s，已跳过存档修复", reason)
	}
	if err := g.Restore(snap); err != nil {
		return false, fmt.Errorf("修复前恢复原始存档失败: %w", err)
	}
	return g.RepairSidecars()
}
