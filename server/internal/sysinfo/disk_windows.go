//go:build windows

package sysinfo

import "golang.org/x/sys/windows"

// DiskSpace 返回 path 所在卷的总容量和当前用户可用的空间（字节）。只在 Windows 上开发时使用。
func DiskSpace(path string) (total, free uint64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var avail, tot, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &tot, &totalFree); err != nil {
		return 0, 0, err
	}
	return tot, avail, nil
}
