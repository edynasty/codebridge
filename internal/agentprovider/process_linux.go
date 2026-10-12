//go:build linux

package agentprovider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func processStartedAt(pid int) (time.Time, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}, err
	}
	// comm may contain spaces and parentheses; fields following its last ')' start at #3.
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return time.Time{}, errors.New("invalid proc stat")
	}
	fields := strings.Fields(string(data)[end+1:])
	if len(fields) <= 19 {
		return time.Time{}, errors.New("short proc stat")
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, err
	}
	var boot int64
	for _, line := range strings.Split(string(stat), "\n") {
		if strings.HasPrefix(line, "btime ") {
			boot, err = strconv.ParseInt(strings.TrimPrefix(line, "btime "), 10, 64)
			if err != nil {
				return time.Time{}, err
			}
		}
	}
	if boot == 0 {
		return time.Time{}, errors.New("missing kernel boot time")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "getconf", "CLK_TCK").Output()
	if err != nil {
		return time.Time{}, err
	}
	hz, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || hz <= 0 {
		return time.Time{}, errors.New("invalid clock tick frequency")
	}
	return time.Unix(boot+ticks/hz, (ticks%hz)*int64(time.Second)/hz).UTC(), nil
}
