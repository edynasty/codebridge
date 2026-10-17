//go:build darwin && p27qualification

// This is a separate acceptance executable, never the product CLI.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/edynasty/codebridge/internal/daemon"
)

func main() {
	if len(os.Args) < 2 {
		fail()
	}
	if os.Args[1] == "identity-probe" {
		f := flag.NewFlagSet("identity-probe", flag.ContinueOnError)
		data := f.String("owned-data", "", "private owner data")
		ref := f.String("credential-id", "", "exact registered owner reference")
		action := f.String("action", "", "control, reject or cleanup")
		if f.Parse(os.Args[2:]) != nil || f.NArg() != 0 {
			fail()
		}
		os.Exit(daemon.P27IdentityProbe(*data, *ref, *action))
	}
	if os.Args[1] != "run" {
		fail()
	}
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	data := f.String("data-dir", "", "private data")
	run := f.String("run-dir", "", "private run")
	log := f.String("log", "", "private log (discarded)")
	tunnel := f.Bool("tunnel", false, "must remain false")
	team := f.String("app-team-id", "", "approved Team")
	bundle := f.String("app-bundle-id", "com.codebridge.app", "approved App identifier")
	if f.Parse(os.Args[2:]) != nil || f.NArg() != 0 || *tunnel || *bundle != "com.codebridge.app" {
		fail()
	}
	_ = log // Never persist unknown backend, transport or material diagnostics.
	d, err := daemon.NewP27Qualification(*data, *run, *team)
	if err != nil {
		fail()
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	defer d.Config().Store.Close()
	if d.Run(ctx) != nil {
		fail()
	}
}

func fail() {
	fmt.Fprintln(os.Stderr, "p27-external: refused")
	os.Exit(64)
}
