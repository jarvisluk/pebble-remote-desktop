//go:build !windows

package update

// ScheduleWindowsBinarySwap is only supported on Windows.
func ScheduleWindowsBinarySwap(_, _ string, _ int) (string, error) {
	return "", &CheckError{Code: ErrCodeUnsupported, Message: "windows swap helper is unavailable on this platform"}
}
