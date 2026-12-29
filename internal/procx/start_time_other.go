//go:build !linux && !darwin && !windows

package procx

import "time"

func processStartTime(_ int) (time.Time, error) {
	return time.Time{}, errStartTimeUnsupported
}
