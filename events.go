package main

import (
	"time"

	"github.com/Dan6erbond/greenlight/internal/fetch"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The events Go sends to the frontend. They are registered with their data
// types, so the binding generator emits TypeScript types for them
// (frontend/bindings/github.com/wailsapp/wails/v3/internal/eventdata.d.ts)
// and Emit checks the data. The frontend subscribes through
// frontend/src/lib/api.ts.
const (
	// EventSyncStatus carries a SyncStatusEvent whenever a dashboard's sync
	// starts, succeeds or fails.
	EventSyncStatus = "greenlight:sync-status"
	// EventRateLimit carries a fetch.RateLimitStatus when Greenlight starts
	// or extends holding back requests to a host, and on the first response
	// after the hold has ended. It is not sent for every response: the
	// latest budgets in between come from SyncService.RateLimits.
	EventRateLimit = "greenlight:rate-limit"
)

func init() {
	application.RegisterEvent[SyncStatusEvent]("greenlight:sync-status")
	application.RegisterEvent[fetch.RateLimitStatus]("greenlight:rate-limit")
}

// SyncState is where a dashboard's sync stands.
type SyncState string

const (
	SyncStarted   SyncState = "started"
	SyncSucceeded SyncState = "succeeded"
	SyncFailed    SyncState = "failed"
)

// SyncStatusEvent reports a change in a dashboard's sync.
type SyncStatusEvent struct {
	DashboardID int64     `json:"dashboardId"`
	State       SyncState `json:"state"`
	// At is when the sync started, succeeded or failed.
	At time.Time `json:"at"`
	// Message is the plain-language reason when State is "failed"; empty
	// otherwise.
	Message string `json:"message"`
}

// emit sends an event to every window; it does nothing while no app runs
// (in tests).
func emit(name string, data any) {
	if app := application.Get(); app != nil && app.Event != nil {
		app.Event.Emit(name, data)
	}
}

// SyncEvents publishes the sync status of dashboards. The dashboard service
// calls it around every refresh.
type SyncEvents struct {
	// now is the clock; tests replace it.
	now func() time.Time
	// send emits an event; tests replace it.
	send func(name string, data any)
}

// NewSyncEvents publishes through the running app.
func NewSyncEvents(now func() time.Time) *SyncEvents {
	return &SyncEvents{now: now, send: emit}
}

// Started reports that a dashboard's sync began.
func (e *SyncEvents) Started(dashboardID int64) {
	e.send(EventSyncStatus, SyncStatusEvent{DashboardID: dashboardID, State: SyncStarted, At: e.now()})
}

// Succeeded reports that a dashboard's sync finished without errors.
func (e *SyncEvents) Succeeded(dashboardID int64) {
	e.send(EventSyncStatus, SyncStatusEvent{DashboardID: dashboardID, State: SyncSucceeded, At: e.now()})
}

// Failed reports that a dashboard's sync failed; message is shown to the
// user as it is, so it must be a plain sentence without tokens.
func (e *SyncEvents) Failed(dashboardID int64, message string) {
	e.send(EventSyncStatus, SyncStatusEvent{DashboardID: dashboardID, State: SyncFailed, At: e.now(), Message: message})
}

// emitRateLimit forwards the tracker's changes to the frontend.
func emitRateLimit(st fetch.RateLimitStatus) { emit(EventRateLimit, st) }
