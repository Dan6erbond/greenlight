//go:build windows

package main

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// startupApprovedKey is where Windows records, per value of the Run key,
// whether the user turned that startup app off in Task Manager or in the
// Settings app. Greenlight only reads it.
const startupApprovedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`

// startupDisabled reports whether the user turned off the startup app that
// the Run key lists as name.
func startupDisabled(name string) (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, startupApprovedKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	data, _, err := key.GetBinaryValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return startupValueDisabled(data), err
}
