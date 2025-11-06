package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"events-service/internal/domain"
	"events-service/internal/service"
	"events-service/internal/testutil"
	"events-service/internal/worker"
)

type mockRepository struct {
	listEventsFunc       func(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error)
	findActiveByTypeFunc func(ctx context.Context, eventType string) (*domain.Event, error)
	insertEventFunc      func(ctx context.Context, event *domain.Event) error
	finishEventFunc      func(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error)
	pingFunc             func(ctx context.Context) error
	closeFunc            func(ctx context.Context) error
}

func (m *mockRepository) ListEvents(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
	if m.listEventsFunc != nil {
		return m.listEventsFunc(ctx, filter)
	}
	return []domain.Event{}, nil
}

func (m *mockRepository) FindActiveByType(ctx context.Context, eventType string) (*domain.Event, error) {
	if m.findActiveByTypeFunc != nil {
		return m.findActiveByTypeFunc(ctx, eventType)
	}
	return nil, domain.ErrNotFound
}

func (m *mockRepository) InsertEvent(ctx context.Context, event *domain.Event) error {
	if m.insertEventFunc != nil {
		return m.insertEventFunc(ctx, event)
	}
	event.ID = "test-id"
	return nil
}

func (m *mockRepository) FinishEvent(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
	if m.finishEventFunc != nil {
		return m.finishEventFunc(ctx, eventType, finishedAt)
	}
	return &domain.Event{}, nil
}

func (m *mockRepository) Ping(ctx context.Context) error {
	if m.pingFunc != nil {
		return m.pingFunc(ctx)
	}
	return nil
}

func (m *mockRepository) Close(ctx context.Context) error {
	if m.closeFunc != nil {
		return m.closeFunc(ctx)
	}
	return nil
}

func TestService_StartEvent_ReturnsExisting(t *testing.T) {
	ctx := context.Background()
	existingEvent := &domain.Event{
		ID:        "existing-id",
		Type:      "deploy",
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}

	repo := &mockRepository{
		findActiveByTypeFunc: func(ctx context.Context, eventType string) (*domain.Event, error) {
			if eventType == "deploy" {
				return existingEvent, nil
			}
			return nil, domain.ErrNotFound
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	result, err := svc.StartEvent(ctx, "deploy")

	require.NoError(t, err)
	require.Equal(t, existingEvent.ID, result.ID)
	require.Equal(t, existingEvent.Type, result.Type)
}

func TestService_StartEvent_CreatesNew(t *testing.T) {
	ctx := context.Background()
	fixedTime := time.Now().UTC().Truncate(time.Second)

	repo := &mockRepository{
		findActiveByTypeFunc: func(ctx context.Context, eventType string) (*domain.Event, error) {
			return nil, domain.ErrNotFound
		},
		insertEventFunc: func(ctx context.Context, event *domain.Event) error {
			event.ID = "new-id"
			return nil
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	svc.WithNow(testutil.NewFixedClock(fixedTime))

	result, err := svc.StartEvent(ctx, "build")

	require.NoError(t, err)
	require.Equal(t, "new-id", result.ID)
	require.Equal(t, "build", result.Type)
	require.Equal(t, domain.EventStateStarted, result.State)
	require.Equal(t, fixedTime, result.StartedAt)
	require.Nil(t, result.FinishedAt)
}

func TestService_StartEvent_HandlesDuplicateActive(t *testing.T) {
	ctx := context.Background()
	expectedEvent := &domain.Event{
		ID:        "retrieved-id",
		Type:      "test",
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}

	callCount := 0
	repo := &mockRepository{
		findActiveByTypeFunc: func(ctx context.Context, eventType string) (*domain.Event, error) {
			callCount++
			if callCount == 1 {
				return nil, domain.ErrNotFound
			}
			return expectedEvent, nil
		},
		insertEventFunc: func(ctx context.Context, event *domain.Event) error {
			return domain.ErrDuplicateActive
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	result, err := svc.StartEvent(ctx, "test")

	require.NoError(t, err)
	require.Equal(t, expectedEvent.ID, result.ID)
	require.Equal(t, 2, callCount)
}

func TestService_StartEvent_PropagatesErrors(t *testing.T) {
	ctx := context.Background()
	expectedError := errors.New("database connection failed")

	repo := &mockRepository{
		findActiveByTypeFunc: func(ctx context.Context, eventType string) (*domain.Event, error) {
			return nil, expectedError
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	_, err := svc.StartEvent(ctx, "test")

	require.Error(t, err)
	require.Equal(t, expectedError, err)
}

func TestService_FinishEvent_Success(t *testing.T) {
	ctx := context.Background()
	fixedTime := time.Now().UTC().Truncate(time.Second)
	finishedEvent := &domain.Event{
		ID:         "finished-id",
		Type:       "deploy",
		State:      domain.EventStateFinished,
		StartedAt:  fixedTime.Add(-time.Hour),
		FinishedAt: &fixedTime,
	}

	repo := &mockRepository{
		finishEventFunc: func(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
			require.Equal(t, "deploy", eventType)
			require.Equal(t, fixedTime, finishedAt)
			return finishedEvent, nil
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	svc.WithNow(testutil.NewFixedClock(fixedTime))

	result, err := svc.FinishEvent(ctx, "deploy")

	require.NoError(t, err)
	require.Equal(t, finishedEvent.ID, result.ID)
	require.Equal(t, domain.EventStateFinished, result.State)
	require.NotNil(t, result.FinishedAt)
}

func TestService_FinishEvent_NotFound(t *testing.T) {
	ctx := context.Background()

	repo := &mockRepository{
		finishEventFunc: func(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
			return nil, domain.ErrNotFound
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	_, err := svc.FinishEvent(ctx, "nonexistent")

	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestService_ListEvents_Unit(t *testing.T) {
	ctx := context.Background()
	expectedEvents := []domain.Event{
		{ID: "1", Type: "deploy", State: domain.EventStateStarted},
		{ID: "2", Type: "build", State: domain.EventStateFinished},
	}

	repo := &mockRepository{
		listEventsFunc: func(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
			require.Equal(t, "deploy", filter.Type)
			require.Equal(t, int64(10), filter.Offset)
			require.Equal(t, int64(20), filter.Limit)
			return expectedEvents, nil
		},
	}

	svc := service.New(repo, worker.NewManager(8, 2), 100)
	result, err := svc.ListEvents(ctx, domain.ListFilter{
		Type:   "deploy",
		Offset: 10,
		Limit:  20,
	})

	require.NoError(t, err)
	require.Equal(t, expectedEvents, result)
}
