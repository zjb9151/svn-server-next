//go:build linux

package service

import (
	"os"
)

func readNICCounters() (rx, tx uint64, err error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	return parseProcNetDev(f)
}
