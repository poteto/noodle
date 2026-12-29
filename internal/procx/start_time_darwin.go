//go:build darwin

package procx

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

func processStartTime(pid int) (time.Time, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return time.Time{}, err
	}
	if kp == nil || int(kp.Proc.P_pid) != pid {
		return time.Time{}, fmt.Errorf("process %d not found", pid)
	}
	sec := int64(kp.Proc.P_starttime.Sec)
	nsec := int64(kp.Proc.P_starttime.Usec) * 1000
	if sec <= 0 && nsec <= 0 {
		return time.Time{}, fmt.Errorf("process %d missing start time", pid)
	}
	return time.Unix(sec, nsec).UTC(), nil
}
