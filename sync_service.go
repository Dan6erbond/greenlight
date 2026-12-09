package main

import (
	"github.com/Dan6erbond/greenlight/internal/fetch"
)

// SyncService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/syncservice.ts.
// It exposes the state of the sync layer that the events only report as it
// changes, so a window that opens later starts from the current state.
type SyncService struct {
	tracker *fetch.Tracker
}

// NewSyncService exposes the shared HTTP client's rate-limit tracker.
func NewSyncService(tracker *fetch.Tracker) *SyncService {
	return &SyncService{tracker: tracker}
}

// RateLimits returns the latest rate-limit status of every host Greenlight
// has talked to since it started, by host.
func (s *SyncService) RateLimits() []fetch.RateLimitStatus {
	return s.tracker.Status()
}
