//go:build !linux

package sysinfo

func cpuTimes() (busy, total uint64, ok bool) { return 0, 0, false }

// Memory 只在 Linux 上实现。
func Memory() (total, available uint64, ok bool) { return 0, 0, false }
