package runtime

import "fmt"

// This file holds session read models that are not part of the entity
// putter/getter set in entities_ops.go.

// RemoteSessionsOpen counts open sessions whose caller class is remote_ai. It
// is the read model behind the daemon's runtime.health `remote` marker: an
// open remote conversation means the tunnel has driven work.
func (s *Store) RemoteSessionsOpen() (int, error) {
	if s == nil || s.db == nil {
		return 0, errNoStore
	}
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sessions WHERE status = ? AND caller_class = ?`,
		string(SessionOpen), string(CallerRemoteAI),
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("runtime: count open remote sessions: %w", err)
	}
	return n, nil
}
