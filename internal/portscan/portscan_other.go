//go:build !windows

package portscan

import "errors"

// 非 Windows 平台没有本包要处理的启动失败场景（控制中心只在 Windows 发布包里分发），
// 但 internal/portscan 必须能在这台 CI 的 Linux runner 上编译与跑单测：
// 「端口清单拼装 / 自我保护名单 / 地址解析」这些纯逻辑不依赖平台，
// 平台相关的三件事在这里明确地「做不到」，而不是编一个假结果。

var errUnsupported = errors.New("端口占用查询仅在 Windows 上可用")

// Listeners 在非 Windows 上不可用。
func Listeners() (map[int][]Occupant, error) { return nil, errUnsupported }

// Kill 在非 Windows 上不可用。
func Kill(pid int, _ bool) error { return errUnsupported }

// PortFree 在非 Windows 上不可用。
func PortFree(port int) bool { return false }
