package main

import (
	"errors"
	"runtime"
	"strings"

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
	Status() (application.AutostartStatus, error)
}

// AutostartState is whether Greenlight starts at login.
type AutostartState struct {
	// Supported is false where the platform has no start at login, such as a
	// server build.
	Supported bool `json:"supported"`
	Enabled   bool `json:"enabled"`
	// DisabledBySystem is set when Greenlight is registered but the user
	// turned it off in Windows' startup settings, which only they can undo.
	// Enabled is false then.
	DisabledBySystem bool `json:"disabledBySystem"`
	// StartsHidden is whether a start at login is known to stay in the tray.
	StartsHidden bool `json:"startsHidden"`
}

// GetAutostart reads from the operating system whether Greenlight starts at
// login. Nothing is stored, so a change made outside the app shows too.
func (s *ShellService) GetAutostart() (AutostartState, error) {
	st, err := s.autostart.Status()
	if errors.Is(err, application.ErrAutostartNotSupported) {
		return AutostartState{}, nil
	}
	if err != nil {
		return AutostartState{}, err
	}
	out := AutostartState{Supported: true, Enabled: st.Enabled, StartsHidden: startsHidden(runtime.GOOS, st.Strategy)}
	if st.Strategy == application.AutostartStrategyRegistryRun {
		// The path ends in the name of the Run key's value.
		disabled, err := s.startupDisabled(st.Path[strings.LastIndexByte(st.Path, '\\')+1:])
		if err != nil {
			return AutostartState{}, err
		}
		out.Enabled, out.DisabledBySystem = !disabled, disabled
	}
	return out, nil
}

// startsHidden is whether the start at login passes startHiddenArg. Apple's
// service for bundled apps passes no arguments, and before the registration
// Wails doesn't tell whether it will use that service.
func startsHidden(goos string, strategy application.AutostartStrategy) bool {
	return goos != "darwin" || strategy == application.AutostartStrategyLaunchAgent
}

// startupValueDisabled reads a value of Windows' StartupApproved key: an odd
// first byte means the user turned the startup app off.
func startupValueDisabled(data []byte) bool { return len(data) > 0 && data[0]%2 == 1 }

// SetAutostart turns the start at login on or off and returns the state read
// back.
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
