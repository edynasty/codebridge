//go:build !darwin || !p27qualification

package daemon

import "github.com/edynasty/codebridge/internal/hostipc"

// Normal products have no qualification method or qualification state.
func registerP27Qualification(_ *Daemon, _ *hostipc.Server) {}
