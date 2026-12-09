//go:build !windows

package launcher

// DefaultPauseOnFatal returns false on Unix-like systems where terminal invocations stay open
// and headless/CI runs should exit immediately.
func DefaultPauseOnFatal() bool {
	return false
}
