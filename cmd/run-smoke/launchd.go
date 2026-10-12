package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

var acceptanceWriter io.Writer = os.Stdout
var acceptanceConn net.Conn
var acceptanceReported bool

// launchdAcceptance removes inherited shell/App TCC responsibility without
// changing any permission or shared service. The temporary job has no KeepAlive.
func launchdAcceptance() error {
	base, err := os.MkdirTemp("", "cbl")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	socket := filepath.Join(base, "done.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	label := "com.codebridge.phase3.acceptance." + strconv.FormatInt(time.Now().UnixNano(), 10)
	args := []string{"submit", "-l", label, "-o", filepath.Join(base, "stdout.log"), "-e", filepath.Join(base, "stderr.log"), "--", executable}
	completionTimeout := 5 * time.Minute
	for _, arg := range os.Args[1:] {
		if arg != "-launchd" && arg != "--launchd" {
			args = append(args, arg)
			if arg == "-browser-matched-benchmark" || arg == "--browser-matched-benchmark" || arg == "-browser-matched-benchmark=true" || arg == "--browser-matched-benchmark=true" {
				completionTimeout = 26 * time.Minute
			}
		}
	}
	args = append(args, "-result-socket", socket)
	args = append(args, "-acceptance-home", os.Getenv("HOME"), "-acceptance-path", os.Getenv("PATH"))
	if output, err := exec.Command("/bin/launchctl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("isolated launchd submit: %w: %s", err, output)
	}
	defer exec.Command("/bin/launchctl", "remove", label).Run()
	listener.SetDeadline(time.Now().Add(completionTimeout))
	conn, err := listener.AcceptUnix()
	if err != nil {
		return fmt.Errorf("isolated launchd acceptance completion: %w", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(completionTimeout))
	output, err := io.ReadAll(io.LimitReader(conn, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(output) > 1<<20 {
		return errors.New("isolated acceptance report exceeds limit")
	}
	var report map[string]json.RawMessage
	if err := json.Unmarshal(output, &report); err != nil {
		return fmt.Errorf("invalid isolated acceptance report: %w", err)
	}
	if _, err := os.Stdout.Write(output); err != nil {
		return err
	}
	if raw, ok := report["error"]; ok {
		return fmt.Errorf("isolated launchd acceptance failed: %s", raw)
	}
	return nil
}
func connectAcceptanceReporter(socket string) error {
	if socket == "" {
		return nil
	}
	if !filepath.IsAbs(socket) {
		return errors.New("acceptance completion socket must be absolute")
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	acceptanceConn = conn
	acceptanceWriter = io.MultiWriter(os.Stdout, conn)
	return nil
}
