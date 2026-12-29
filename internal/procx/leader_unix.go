//go:build !windows

package procx

import "syscall"

// isSessionProcessLeader checks that pid is its own process-group leader.
// Noodle spawns session processes with Setpgid: true, so a genuine session PID
// always has getpgid(pid) == pid. Non-leader children and secondary Linux
// thread TIDs do not satisfy this invariant.
func isSessionProcessLeader(pid int) bool {
	if pid <= 0 {
		return false
	}
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		return false
	}
	return pgid == pid
}
