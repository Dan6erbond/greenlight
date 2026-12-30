//go:build !windows

package main

// startupDisabled is always false: only Windows keeps a second switch for
// startup apps beside the registration.
func startupDisabled(string) (bool, error) { return false, nil }
