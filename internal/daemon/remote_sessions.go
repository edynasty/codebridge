package daemon

// This file adapts the runtime store's remote-session read model onto the
// optional RemoteSessionStore port declared at the end of store.go.

// RemoteSessionsOpen counts open sessions created by the remote_ai caller
// class. It satisfies RemoteSessionStore.
func (a *runtimeStoreAdapter) RemoteSessionsOpen() (int, error) {
	return a.store.RemoteSessionsOpen()
}
