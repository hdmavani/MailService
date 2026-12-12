//go:build !(linux || darwin || freebsd)

package http

// diskSpace can't tell on this system
func diskSpace(string) (free, total uint64) { return 0, 0 }
