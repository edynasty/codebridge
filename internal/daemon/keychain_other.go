//go:build !darwin || !cgo

package daemon

// Non-darwin (or cgo-less) platforms have no supported secret backend. The
// port fails closed: every operation answers ErrSecretUnavailable, so
// credential IPC and secure_fill report unavailable/keychain_unavailable
// instead of faking a vault (design §7: the production backend is the
// macOS Keychain of the production-signed daemon).

// keychainSecretStore is the fail-closed stub backend.
type keychainSecretStore struct {
	service string
}

func keychainServiceName(installID string) string {
	return "com.codebridge.codebridged.credentials.v1." + installID
}

func newKeychainSecretStore(installID string) *keychainSecretStore {
	return &keychainSecretStore{service: keychainServiceName(installID)}
}

func (s *keychainSecretStore) Write(string, SecretMaterial) error { return ErrSecretUnavailable }
func (s *keychainSecretStore) Read(string) (SecretMaterial, error) {
	return SecretMaterial{}, ErrSecretUnavailable
}
func (s *keychainSecretStore) Delete(string) error { return ErrSecretUnavailable }
func (s *keychainSecretStore) List() ([]string, error) {
	return nil, ErrSecretUnavailable
}
func (s *keychainSecretStore) PurgeForeignNamespaces() error { return ErrSecretUnavailable }
