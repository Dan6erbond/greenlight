package main

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// startHiddenArg starts Greenlight with its window hidden in the tray. The
// start at login passes it.
const startHiddenArg = "--hidden"

// autostarter is the part of Wails' AutostartManager the shell uses, so
// tests never touch the real registration.
type autostarter interface {
	EnableWithOptions(application.AutostartOptions) error
	Disable() error
	IsEnabled() (bool, error)
}

// AutostartState is whether Greenlight starts at login.
type AutostartState struct {
	// Supported is false where the platform has no start at login, such as a
	// server build.
	Supported bool `json:"supported"`
	Enabled   bool `json:"enabled"`
}

// GetAutostart reads from the operating system whether Greenlight starts at
// login. Nothing is stored, so a change made outside the app shows too.
func (s *ShellService) GetAutostart() (AutostartState, error) {
	enabled, err := s.autostart.IsEnabled()
	if errors.Is(err, application.ErrAutostartNotSupported) {
		return AutostartState{}, nil
	}
	if err != nil {
		return AutostartState{}, err
	}
	return AutostartState{Supported: true, Enabled: enabled}, nil
}

// SetAutostart turns the start at login on or off and returns the state read
// back. Started at login, Greenlight stays hidden in the tray.
func (s *ShellService) SetAutostart(enabled bool) (AutostartState, error) {
	var err error
	if enabled {
		err = s.autostart.EnableWithOptions(application.AutostartOptions{Arguments: []string{startHiddenArg}})
	} else {
		err = s.autostart.Disable()
	}
	if err != nil {
		return AutostartState{}, err
	}
	return s.GetAutostart()
}
