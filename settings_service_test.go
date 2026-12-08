package main

import (
	"errors"
	"testing"
)

func TestDialogOutcome(t *testing.T) {
	failure := errors.New("the dialog could not be shown")
	cases := []struct {
		name          string
		path          string
		err           error
		wantCancelled bool
		wantErr       error
	}{
		{"chosen file", `C:\settings.yaml`, nil, false, nil},
		{"closed on macOS or Linux", "", nil, true, nil},
		{"closed on Windows", "", errors.New(dialogCancelledText), true, nil},
		{"failed", "", failure, false, failure},
	}
	for _, c := range cases {
		cancelled, err := dialogOutcome(c.path, c.err)
		if cancelled != c.wantCancelled || !errors.Is(err, c.wantErr) || (c.wantErr == nil && err != nil) {
			t.Errorf("%s: dialogOutcome() = %v, %v; want %v, %v", c.name, cancelled, err, c.wantCancelled, c.wantErr)
		}
	}
}

func TestCallsAfterShutdownSaySo(t *testing.T) {
	s := NewSettingsService(nil)
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetStorageInfo(); err == nil || err.Error() != "Greenlight is shutting down." {
		t.Fatalf("GetStorageInfo() after shutdown: %v", err)
	}
}
