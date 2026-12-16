//go:build windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "unified-smoke is a macOS/Unix launchd smoke harness and is not supported on Windows")
	os.Exit(2)
}
