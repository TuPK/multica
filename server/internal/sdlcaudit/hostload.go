package sdlcaudit

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// errNoCPU says that this system does not tell how busy it is.
var errNoCPU = errors.New("the CPU load of this machine cannot be read")

// HostCPU is the share of the CPU in use during window, in percent.
func HostCPU(ctx context.Context, window time.Duration) (float64, error) {
	busy, all, err := cpuTicks()
	if err != nil {
		return 0, err
	}
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-time.After(window):
	}
	busy2, all2, err := cpuTicks()
	if err != nil || all2 <= all {
		return 0, err
	}
	return 100 * (busy2 - busy) / (all2 - all), nil
}

func cpuTicks() (busy, all float64, err error) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, errNoCPU
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	for i, f := range strings.Fields(line) {
		if i == 0 || i > 8 { // guest time is part of user time
			continue
		}
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return 0, 0, errNoCPU
		}
		all += v
		if i != 4 && i != 5 { // idle, iowait
			busy += v
		}
	}
	return busy, all, nil
}
