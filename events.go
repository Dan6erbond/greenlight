package main

import (
	"encoding/json"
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
	// EventSyncStatus carries a SyncStatusEvent whenever the sync of a
	// dashboard or a repo page starts, succeeds or fails.
	EventSyncStatus = "greenlight:sync-status"
	// EventRateLimit carries a fetch.RateLimitStatus when Greenlight starts
	// or extends holding back requests to a host, and on the first response
	// after the hold has ended. It is not sent for every response: the
	// latest budgets in between come from SyncService.RateLimits.
	EventRateLimit = "greenlight:rate-limit"
	// EventMarkViewed carries a MarkViewedProgress after each request that
	// marks files as viewed on a forge.
	EventMarkViewed = "greenlight:mark-viewed"
	// EventViewedRefreshed carries a ViewedRefreshedEvent when the files'
	// "Viewed" states of a dashboard or repo page were fetched outside a
	// sync, so every window rebuilds its views.
	EventViewedRefreshed = "greenlight:viewed-refreshed"
	// EventMutation carries a MutationEvent from one window to the others
	// when it changed something, such as a setting. The frontend sends and
	// receives it; Go only passes it on.
	EventMutation = "greenlight:mutation"
)

func init() {
	application.RegisterEvent[SyncStatusEvent]("greenlight:sync-status")
	application.RegisterEvent[fetch.RateLimitStatus]("greenlight:rate-limit")
	application.RegisterEvent[MarkViewedProgress]("greenlight:mark-viewed")
	application.RegisterEvent[ViewedRefreshedEvent]("greenlight:viewed-refreshed")
	application.RegisterEvent[MutationEvent]("greenlight:mutation")
}

// ViewedRefreshedEvent names the dashboard or the repo page whose "Viewed"
// states were fetched, as in SyncStatusEvent, and its repos' keys.
type ViewedRefreshedEvent struct {
	DashboardID int64    `json:"dashboardId"`
	RepoKey     string   `json:"repoKey"`
	RepoKeys    []string `json:"repoKeys"`
}

// MutationEvent is a change one window made through a mutation of the
// frontend's data layer, which the other windows apply to their own cache.
type MutationEvent struct {
	// Source is a random id of the sending window, which gets the event too.
	Source string `json:"source"`
	// Key is the mutation's key; Variables and Data are what it was called
	// with and what it returned.
	Key       []string        `json:"key"`
	Variables json.RawMessage `json:"variables"`
	Data      json.RawMessage `json:"data"`
}

// SyncState is where the sync of a dashboard or a repo page stands.
type SyncState string

const (
	SyncStarted   SyncState = "started"
	SyncSucceeded SyncState = "succeeded"
	SyncFailed    SyncState = "failed"
)

// SyncStatusEvent reports a change in the sync of a dashboard or of a repo
// page. Exactly one of DashboardID and RepoKey is set.
type SyncStatusEvent struct {
	// DashboardID is the dashboard that syncs; 0 for a repo page.
	DashboardID int64 `json:"dashboardId"`
	// RepoKey is the repo page's repo key (domain.RepoRef.Key); empty for a
	// dashboard.
	RepoKey string    `json:"repoKey"`
	State   SyncState `json:"state"`
	// At is when the sync started, succeeded or failed.
	At time.Time `json:"at"`
	// Message is the plain-language reason when State is "failed"; empty
	// otherwise.
	Message string `json:"message"`
	// RepoKeys are the keys of the repos the sync went through, when it
	// ended; empty when it could not read the dashboard or repo page.
	RepoKeys []string `json:"repoKeys"`
}

// emit sends an event to every window; it does nothing while no app runs
// (in tests).
func emit(name string, data any) {
	if app := application.Get(); app != nil && app.Event != nil {
		app.Event.Emit(name, data)
	}
}

// SyncEvents publishes the sync status of dashboards and repo pages. The
// dashboard service calls it around every refresh.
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

// Started reports that the target's sync began.
func (e *SyncEvents) Started(t syncTarget) {
	e.send(EventSyncStatus, SyncStatusEvent{DashboardID: t.dashboardID, RepoKey: t.repoKey(), State: SyncStarted, At: e.now()})
}

// Succeeded reports that the target's sync finished without errors.
func (e *SyncEvents) Succeeded(t syncTarget, repoKeys []string) {
	e.send(EventSyncStatus, SyncStatusEvent{DashboardID: t.dashboardID, RepoKey: t.repoKey(), State: SyncSucceeded, At: e.now(), RepoKeys: repoKeys})
}

// Failed reports that the target's sync failed; message is shown to the
// user as it is, so it must be a plain sentence without tokens.
func (e *SyncEvents) Failed(t syncTarget, message string, repoKeys []string) {
	e.send(EventSyncStatus, SyncStatusEvent{DashboardID: t.dashboardID, RepoKey: t.repoKey(), State: SyncFailed, At: e.now(), Message: message, RepoKeys: repoKeys})
}

// ViewedRefreshed reports that the target's "Viewed" states were fetched.
func (e *SyncEvents) ViewedRefreshed(t syncTarget, repoKeys []string) {
	e.send(EventViewedRefreshed, ViewedRefreshedEvent{DashboardID: t.dashboardID, RepoKey: t.repoKey(), RepoKeys: repoKeys})
}

// Marking reports how far marking files as viewed has come.
func (e *SyncEvents) Marking(p MarkViewedProgress) { e.send(EventMarkViewed, p) }

// emitRateLimit forwards the tracker's changes to the frontend.
func emitRateLimit(st fetch.RateLimitStatus) { emit(EventRateLimit, st) }
