//go:build linux

package procx

import (
	"fmt"
	"os"
	"time"
)

func processStartTime(pid int) (time.Time, error) {
	pidStat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}, err
	}
	procStat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, err
	}
	return parseLinuxProcessStartTime(string(procStat), string(pidStat))
}
