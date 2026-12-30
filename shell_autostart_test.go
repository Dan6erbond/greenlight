package main

import (
	"errors"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// fakeAutostart keeps the registration in memory; err, when set, is what
// every call returns.
type fakeAutostart struct {
	enabled bool
	args    []string
	err     error
}

func (f *fakeAutostart) EnableWithOptions(o application.AutostartOptions) error {
	if f.err == nil {
		f.enabled, f.args = true, o.Arguments
	}
	return f.err
}

func (f *fakeAutostart) Disable() error {
	if f.err == nil {
		f.enabled = false
	}
	return f.err
}

func (f *fakeAutostart) IsEnabled() (bool, error) { return f.enabled, f.err }

func TestAutostart(t *testing.T) {
	f := &fakeAutostart{}
	s := &ShellService{autostart: f}
	check := func(got AutostartState, err error, want AutostartState) {
		t.Helper()
		if err != nil || got != want {
			t.Fatalf("got %+v, %v; want %+v", got, err, want)
		}
	}
	got, err := s.GetAutostart()
	check(got, err, AutostartState{Supported: true})
	got, err = s.SetAutostart(true)
	check(got, err, AutostartState{Supported: true, Enabled: true})
	// The registered command makes the next start hidden.
	if !NewShellService(f.args).startHidden {
		t.Fatalf("started with %v, the window is not hidden", f.args)
	}
	got, err = s.SetAutostart(false)
	check(got, err, AutostartState{Supported: true})

	// Turned on outside the app: the state is read, not remembered.
	f.enabled = true
	got, err = s.GetAutostart()
	check(got, err, AutostartState{Supported: true, Enabled: true})

	f.err = application.ErrAutostartNotSupported
	got, err = s.GetAutostart()
	check(got, err, AutostartState{})

	f.err = errors.New("access denied")
	if _, err := s.SetAutostart(false); !errors.Is(err, f.err) {
		t.Fatalf("SetAutostart = %v, want the manager's error", err)
	}
}

func TestStartsVisibleByDefault(t *testing.T) {
	if NewShellService(nil).startHidden {
		t.Fatal("the window is hidden without " + startHiddenArg)
	}
}
