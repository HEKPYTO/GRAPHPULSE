//go:build !linux && !darwin

package mem

func PeakRSSBytes() (uint64, bool) {
	return 0, false
}
