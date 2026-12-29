package procx

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const linuxUserHZ = 100

// parseLinuxProcessStartTime computes a process's wall-clock start time from
// the contents of /proc/stat and /proc/<pid>/stat.
func parseLinuxProcessStartTime(procStat, pidStat string) (time.Time, error) {
	ticks, err := parseProcStatStartTicks(pidStat)
	if err != nil {
		return time.Time{}, err
	}
	btime, err := parseProcBootTime(procStat)
	if err != nil {
		return time.Time{}, err
	}
	secs := int64(ticks / linuxUserHZ)
	nanos := int64(ticks%linuxUserHZ) * (int64(time.Second) / linuxUserHZ)
	return time.Unix(btime+secs, nanos).UTC(), nil
}

// parseProcStatStartTicks extracts field 22 (starttime in clock ticks since
// system boot) from /proc/<pid>/stat. Field 2 (comm) is enclosed in parentheses
// and may itself contain spaces, parentheses, or newlines, so parsing anchors
// on the final ')'.
func parseProcStatStartTicks(pidStat string) (uint64, error) {
	openIdx := strings.IndexByte(pidStat, '(')
	closeIdx := strings.LastIndexByte(pidStat, ')')
	if openIdx < 0 || closeIdx <= openIdx {
		return 0, fmt.Errorf("malformed /proc/<pid>/stat: missing comm delimiters")
	}
	// Fields after ')' start at field 3 (state), so field 22 is index 19.
	fields := strings.Fields(pidStat[closeIdx+1:])
	if len(fields) <= 19 {
		return 0, fmt.Errorf("malformed /proc/<pid>/stat: got %d fields after comm", len(fields))
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse /proc/<pid>/stat starttime: %w", err)
	}
	return ticks, nil
}

// parseProcBootTime extracts the btime (Unix epoch seconds at boot) line from
// /proc/stat.
func parseProcBootTime(procStat string) (int64, error) {
	for _, line := range strings.Split(procStat, "\n") {
		if !strings.HasPrefix(line, "btime ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			break
		}
		btime, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse /proc/stat btime: %w", err)
		}
		if btime <= 0 {
			return 0, fmt.Errorf("invalid /proc/stat btime %d", btime)
		}
		return btime, nil
	}
	return 0, fmt.Errorf("btime not found in /proc/stat")
}
