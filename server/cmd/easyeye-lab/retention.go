package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// retentionLoop 每分钟删除一次最后修改时间早于 keep 的录像文件。正在写入的文件一直在更新，不会被删。
// 这是实验台的简化做法，正式版按数据库中的录像索引清理（docs/03 §6）。
func (l *lab) retentionLoop(ctx context.Context, root string, keep time.Duration) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cutoff := time.Now().Add(-keep)
		var removed int
		var freed int64
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".mp4") {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.ModTime().After(cutoff) {
				return nil
			}
			if os.Remove(p) == nil {
				removed++
				freed += info.Size()
			}
			return nil
		})
		if removed > 0 {
			l.log.Info("retention", "removed", removed, "freed_mb", freed>>20)
		}
	}
}
