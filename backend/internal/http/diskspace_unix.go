//go:build linux || darwin || freebsd

package http

import "syscall"

// diskSpace reports the free and total bytes of the file system holding path
func diskSpace(path string) (free, total uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	bsize := uint64(st.Bsize)
	return st.Bavail * bsize, st.Blocks * bsize
}
