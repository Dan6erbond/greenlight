package main

import (
	"errors"
	"runtime"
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

func (f *fakeAutostart) Status() (application.AutostartStatus, error) {
	if !f.enabled || f.err != nil {
		return application.AutostartStatus{}, f.err
	}
	return application.AutostartStatus{
		Enabled: true, Path: `HKCU\Software\Fake\Run\greenlight-test`, Strategy: application.AutostartStrategyRegistryRun,
	}, nil
}

func TestAutostart(t *testing.T) {
	f := &fakeAutostart{}
	off := map[string]bool{}
	s := &ShellService{autostart: f, startupDisabled: func(name string) (bool, error) { return off[name], nil }}
	check := func(got AutostartState, err error, want AutostartState) {
		t.Helper()
		want.StartsHidden = want.Supported && runtime.GOOS != "darwin"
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

	// Turned off in Windows' startup settings: off, and turning it on here
	// does not claim otherwise.
	off["greenlight-test"] = true
	got, err = s.GetAutostart()
	check(got, err, AutostartState{Supported: true, DisabledBySystem: true})
	got, err = s.SetAutostart(true)
	check(got, err, AutostartState{Supported: true, DisabledBySystem: true})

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

func TestStartupValueDisabled(t *testing.T) {
	for first, want := range map[byte]bool{2: false, 3: true, 6: false, 7: true} {
		if got := startupValueDisabled([]byte{first, 0, 0, 0}); got != want {
			t.Errorf("first byte %d: disabled = %v, want %v", first, got, want)
		}
	}
	if startupValueDisabled(nil) {
		t.Error("no value counts as disabled")
	}
}

func TestStartsHidden(t *testing.T) {
	for _, c := range []struct {
		goos     string
		strategy application.AutostartStrategy
		want     bool
	}{
		{"windows", application.AutostartStrategyNone, true},
		{"linux", application.AutostartStrategyXDGAutostart, true},
		{"darwin", application.AutostartStrategyLaunchAgent, true},
		{"darwin", application.AutostartStrategySMAppService, false},
		{"darwin", application.AutostartStrategyNone, false},
	} {
		if got := startsHidden(c.goos, c.strategy); got != c.want {
			t.Errorf("startsHidden(%q, %q) = %v, want %v", c.goos, c.strategy, got, c.want)
		}
	}
}
