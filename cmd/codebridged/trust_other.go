//go:build !linux

package main

import (
	"fmt"
	"os"
)

func runTrust(_ []string) int {
	fmt.Fprintln(os.Stderr, "codebridged trust is only available on headless Linux; manage grants in CodeBridge.app")
	return 2
}
