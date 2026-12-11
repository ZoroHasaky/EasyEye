package sysinfo

import "sync"

// CPU 计算两次调用之间的整机 CPU 使用率。只在 Linux 上有数据。
type CPU struct {
	mu          sync.Mutex
	busy, total uint64
}

// Percent 返回自上次调用以来的 CPU 使用率（0～100）。第一次调用或不支持时返回 false。
func (c *CPU) Percent() (float64, bool) {
	busy, total, ok := cpuTimes()
	if !ok {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	prevBusy, prevTotal := c.busy, c.total
	c.busy, c.total = busy, total
	if prevTotal == 0 || total <= prevTotal || busy < prevBusy {
		return 0, false
	}
	return float64(busy-prevBusy) * 100 / float64(total-prevTotal), true
}
