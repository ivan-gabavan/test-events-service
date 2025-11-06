package domain

import (
	"context"
	"errors"
	"time"
)

// EventState represents the current state of an event
type EventState int

const (
	// EventStateStarted indicates that an event has been started but not yet finished
	EventStateStarted EventState = iota
	// EventStateFinished indicates that an event has been completed
	EventStateFinished
)

// Event represents a tracked event in the system with its lifecycle information
type Event struct {
	ID         string     // Unique identifier for the event
	Type       string     // Type/category of the event
	State      EventState // Current state of the event (Started or Finished)
	StartedAt  time.Time  // Timestamp when the event was started
	FinishedAt *time.Time // Timestamp when the event was finished (nil if still active)
}

// ListFilter contains filtering and pagination options for listing events
type ListFilter struct {
	Type   string // Filter by event type (empty for all types)
	Offset int64  // Number of events to skip for pagination
	Limit  int64  // Maximum number of events to return
}

var (
	// ErrNotFound is returned when an event cannot be found
	ErrNotFound = errors.New("event not found")
	// ErrDuplicateActive is returned when attempting to create a duplicate active event
	ErrDuplicateActive = errors.New("duplicate active event")
)

// EventRepository defines the interface for event persistence operations
type EventRepository interface {
	// ListEvents returns a list of events based on the provided filter
	ListEvents(ctx context.Context, filter ListFilter) ([]Event, error)
	// FindActiveByType finds an active (started but not finished) event by its type
	FindActiveByType(ctx context.Context, eventType string) (*Event, error)
	// InsertEvent creates a new event in the repository
	InsertEvent(ctx context.Context, event *Event) error
	// FinishEvent marks an active event as finished with the provided timestamp
	FinishEvent(ctx context.Context, eventType string, finishedAt time.Time) (*Event, error)
	// Ping checks the connection to the underlying storage
	Ping(ctx context.Context) error
	// Close closes the connection to the underlying storage
	Close(ctx context.Context) error
}
