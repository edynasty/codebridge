//go:build linux

package runengine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

func inspectNative(pid int) (agentport.ProcessIdentity, bool, error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if errors.Is(err, os.ErrNotExist) {
		return agentport.ProcessIdentity{}, false, nil
	}
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	end := strings.LastIndexByte(string(stat), ')')
	if end < 0 {
		return agentport.ProcessIdentity{}, false, errors.New("runengine: malformed proc stat")
	}
	fields := strings.Fields(string(stat)[end+1:])
	if len(fields) < 20 {
		return agentport.ProcessIdentity{}, false, errors.New("runengine: incomplete proc stat")
	}
	group, err := strconv.Atoi(fields[2])
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	bootData, err := os.ReadFile("/proc/stat")
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	var boot int64
	for _, line := range strings.Split(string(bootData), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "btime" {
			boot, err = strconv.ParseInt(f[1], 10, 64)
			if err != nil {
				return agentport.ProcessIdentity{}, false, err
			}
			break
		}
	}
	if boot == 0 {
		return agentport.ProcessIdentity{}, false, errors.New("runengine: missing boot identity")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "getconf", "CLK_TCK").Output()
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	hz, err := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64)
	if err != nil || hz <= 0 {
		return agentport.ProcessIdentity{}, false, errors.New("runengine: invalid kernel clock frequency")
	}
	start := time.Unix(boot+ticks/hz, (ticks%hz)*int64(time.Second)/hz).UTC()
	return agentport.ProcessIdentity{PID: pid, StartedAt: start, GroupID: group}, true, nil
}
