package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"events-service/internal/domain"
	"events-service/internal/service"
	"events-service/internal/worker"
)

type benchMockRepository struct{}

func (m *benchMockRepository) ListEvents(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
	events := make([]domain.Event, 0, filter.Limit)
	for i := int64(0); i < filter.Limit && i < 10; i++ {
		events = append(events, domain.Event{
			ID:        fmt.Sprintf("id-%d", i),
			Type:      filter.Type,
			State:     domain.EventStateStarted,
			StartedAt: time.Now(),
		})
	}
	return events, nil
}

func (m *benchMockRepository) FindActiveByType(ctx context.Context, eventType string) (*domain.Event, error) {
	if eventType == "existing" {
		return &domain.Event{
			ID:        "existing-id",
			Type:      eventType,
			State:     domain.EventStateStarted,
			StartedAt: time.Now(),
		}, nil
	}
	return nil, domain.ErrNotFound
}

func (m *benchMockRepository) InsertEvent(ctx context.Context, event *domain.Event) error {
	event.ID = "generated-id"
	return nil
}

func (m *benchMockRepository) FinishEvent(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
	if eventType == "existing" {
		now := finishedAt
		return &domain.Event{
			ID:         "existing-id",
			Type:       eventType,
			State:      domain.EventStateFinished,
			StartedAt:  time.Now().Add(-time.Hour),
			FinishedAt: &now,
		}, nil
	}
	return nil, domain.ErrNotFound
}

func (m *benchMockRepository) Ping(ctx context.Context) error {
	return nil
}

func (m *benchMockRepository) Close(ctx context.Context) error {
	return nil
}

func BenchmarkService_StartEvent_NewEvent(b *testing.B) {
	repo := &benchMockRepository{}
	workers := worker.NewManager(128, 32)
	defer workers.Close()
	svc := service.New(repo, workers, 100)

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			svc.StartEvent(ctx, fmt.Sprintf("type-%d", i))
			i++
		}
	})
}

func BenchmarkService_StartEvent_ExistingEvent(b *testing.B) {
	repo := &benchMockRepository{}
	workers := worker.NewManager(128, 32)
	defer workers.Close()
	svc := service.New(repo, workers, 100)

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			svc.StartEvent(ctx, "existing")
		}
	})
}

func BenchmarkService_ListEvents(b *testing.B) {
	repo := &benchMockRepository{}
	workers := worker.NewManager(128, 32)
	defer workers.Close()
	svc := service.New(repo, workers, 100)

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			svc.ListEvents(ctx, domain.ListFilter{Type: "bench-type", Offset: 0, Limit: 10})
		}
	})
}

func BenchmarkService_FinishEvent(b *testing.B) {
	repo := &benchMockRepository{}
	workers := worker.NewManager(128, 32)
	defer workers.Close()
	svc := service.New(repo, workers, 100)

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			svc.FinishEvent(ctx, "existing")
		}
	})
}

func BenchmarkWorkerPool_Throughput(b *testing.B) {
	workers := worker.NewManager(1024, 64)
	defer workers.Close()

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			key := fmt.Sprintf("key-%d", i%100)
			workers.Do(ctx, key, func(ctx context.Context) (any, error) {
				return i, nil
			})
			i++
		}
	})
}
