package runengine

import (
	"errors"
	"sync/atomic"

	"github.com/edynasty/codebridge/internal/agentport"
)

type recoveryProcesses struct {
	live  bool
	fail  bool
	stops atomic.Int32
}

func (p *recoveryProcesses) Inspect(agentport.ProcessIdentity) (bool, error) { return p.live, nil }
func (p *recoveryProcesses) Stop(agentport.ProcessIdentity) error {
	p.stops.Add(1)
	if p.fail {
		return errors.New("group remains live")
	}
	p.live = false
	return nil
}
