package service

import (
	"context"
	"errors"
	"time"

	"events-service/internal/domain"
	"events-service/internal/worker"
)

// Service provides business logic for event management
type Service struct {
	repo         domain.EventRepository // Repository for event persistence
	workers      *worker.Manager        // Worker pool for concurrent operations
	maxListLimit int64                  // Maximum limit for list operations

	now func() time.Time // Function to get current time (mockable for testing)
}

// New creates a new Service instance with the provided repository and worker manager
func New(repo domain.EventRepository, workers *worker.Manager, maxListLimit int64) *Service {
	return &Service{
		repo:         repo,
		workers:      workers,
		maxListLimit: maxListLimit,
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
}

// WithNow sets a custom time function (useful for testing)
func (s *Service) WithNow(now func() time.Time) {
	s.now = now
}

// StartEvent creates a new event or returns an existing active event of the same type
func (s *Service) StartEvent(ctx context.Context, eventType string) (*domain.Event, error) {
	val, err := s.workers.Do(ctx, eventType, func(ctx context.Context) (any, error) {
		active, err := s.repo.FindActiveByType(ctx, eventType)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		if active != nil {
			return active, nil
		}

		event := &domain.Event{
			Type:      eventType,
			State:     domain.EventStateStarted,
			StartedAt: s.now(),
		}

		if err := s.repo.InsertEvent(ctx, event); err != nil {
			if errors.Is(err, domain.ErrDuplicateActive) {
				return s.repo.FindActiveByType(ctx, eventType)
			}
			return nil, err
		}

		return event, nil
	})
	if err != nil {
		return nil, err
	}

	event, ok := val.(*domain.Event)
	if !ok {
		return nil, errors.New("unexpected type from worker")
	}
	return event, nil
}

func (s *Service) FinishEvent(ctx context.Context, eventType string) (*domain.Event, error) {
	val, err := s.workers.Do(ctx, eventType, func(ctx context.Context) (any, error) {
		return s.repo.FinishEvent(ctx, eventType, s.now())
	})
	if err != nil {
		return nil, err
	}

	event, ok := val.(*domain.Event)
	if !ok {
		return nil, errors.New("unexpected type from worker")
	}
	return event, nil
}

func (s *Service) ListEvents(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
	if filter.Limit == 0 || filter.Limit > s.maxListLimit {
		filter.Limit = s.maxListLimit
	}

	return s.repo.ListEvents(ctx, filter)
}
