//go:build linux

package mem

import "syscall"

func PeakRSSBytes() (uint64, bool) {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0, false
	}
	return uint64(usage.Maxrss) * 1024, true
}
