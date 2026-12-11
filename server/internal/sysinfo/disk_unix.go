//go:build unix

package sysinfo

import "golang.org/x/sys/unix"

// DiskSpace 返回 path 所在卷的总容量和非 root 用户可用的空间（字节）。
func DiskSpace(path string) (total, free uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize) //nolint:gosec // 块大小不会是负数
	return st.Blocks * bs, st.Bavail * bs, nil
}
