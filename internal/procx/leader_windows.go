//go:build windows

package procx

func isSessionProcessLeader(pid int) bool {
	return pid > 0
}
