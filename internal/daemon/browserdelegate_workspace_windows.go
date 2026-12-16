//go:build windows

package daemon

import "errors"

func (d *Daemon) createBrowserDelegateWorkspace(_ string) (string, func() error, error) {
	return "", nil, errors.New("browser delegation workspace is unsupported on Windows")
}

func (d *Daemon) recoverBrowserDelegateWorkspaces() error {
	return nil
}

func (d *Daemon) validateBrowserDelegateWorkspace(_, _ string) error {
	return errors.New("browser delegation workspace is unsupported on Windows")
}
