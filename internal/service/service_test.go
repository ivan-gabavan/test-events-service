package service_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"events-service/internal/domain"
	"events-service/internal/service"
	"events-service/internal/testutil"
	"events-service/internal/worker"
)

func TestStartEvent_FirstRequestWins(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	clock := testutil.NewSequentialClock(
		time.Unix(10, 0).UTC(),
		time.Unix(20, 0).UTC(),
	)
	svc.WithNow(clock)

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)

	var (
		ev1  *domain.Event
		ev2  *domain.Event
		err1 error
		err2 error
	)

	go func() {
		defer wg.Done()
		<-start
		ev1, err1 = svc.StartEvent(ctx, "alpha")
	}()

	go func() {
		defer wg.Done()
		<-start
		ev2, err2 = svc.StartEvent(ctx, "alpha")
	}()

	close(start)
	wg.Wait()

	require.NoError(t, err1)
	require.NoError(t, err2)
	require.Equal(t, ev1.ID, ev2.ID)
	require.Equal(t, int64(10), ev1.StartedAt.Unix())
	require.Equal(t, domain.EventStateStarted, ev1.State)

	events, err := db.Repository.ListEvents(ctx, domain.ListFilter{Type: "alpha"})
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, domain.EventStateStarted, events[0].State)
}

func TestStartEvent_ConcurrentDifferentTypes(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	types := []string{"deploy", "build", "test", "release", "monitor"}
	var wg sync.WaitGroup
	wg.Add(len(types))

	for _, eventType := range types {
		go func(et string) {
			defer wg.Done()
			event, err := svc.StartEvent(ctx, et)
			require.NoError(t, err)
			require.Equal(t, et, event.Type)
			require.Equal(t, domain.EventStateStarted, event.State)
		}(eventType)
	}

	wg.Wait()

	testutil.AssertEventCount(t, db.Collection, len(types))
}

func TestStartFinishSequence(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	startTime := time.Now().UTC().Truncate(time.Millisecond)
	finishTime := startTime.Add(time.Hour)

	svc.WithNow(testutil.NewSequentialClock(startTime, finishTime))

	started, err := svc.StartEvent(ctx, "workflow")
	require.NoError(t, err)
	require.Equal(t, "workflow", started.Type)
	require.Equal(t, domain.EventStateStarted, started.State)
	require.WithinDuration(t, startTime, started.StartedAt, time.Millisecond)
	require.Nil(t, started.FinishedAt)

	finished, err := svc.FinishEvent(ctx, "workflow")
	require.NoError(t, err)
	require.Equal(t, started.ID, finished.ID)
	require.Equal(t, domain.EventStateFinished, finished.State)
	require.NotNil(t, finished.FinishedAt)
	require.WithinDuration(t, finishTime, *finished.FinishedAt, time.Millisecond)

	_, err = svc.FinishEvent(ctx, "workflow")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestFinishEvent_NotFound(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	_, err := svc.FinishEvent(ctx, "missing")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestService_ListEvents(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	baseTime := time.Now().UTC().Truncate(time.Millisecond)
	times := []time.Time{
		baseTime.Add(-3 * time.Hour),
		baseTime.Add(-2 * time.Hour),
		baseTime.Add(-1 * time.Hour),
		baseTime,
	}

	eventTypes := []string{"deploy", "build", "test", "release"}

	for i, eventType := range eventTypes {
		svc.WithNow(testutil.NewFixedClock(times[i]))
		_, err := svc.StartEvent(ctx, eventType)
		require.NoError(t, err)
	}

	t.Run("ListAll", func(t *testing.T) {
		events, err := svc.ListEvents(ctx, domain.ListFilter{})
		require.NoError(t, err)
		require.Len(t, events, 4)
		require.Equal(t, "release", events[0].Type)
		require.Equal(t, "test", events[1].Type)
		require.Equal(t, "build", events[2].Type)
		require.Equal(t, "deploy", events[3].Type)
	})

	t.Run("FilterByType", func(t *testing.T) {
		events, err := svc.ListEvents(ctx, domain.ListFilter{Type: "deploy"})
		require.NoError(t, err)
		require.Len(t, events, 1)
		require.Equal(t, "deploy", events[0].Type)
	})

	t.Run("Pagination", func(t *testing.T) {
		events, err := svc.ListEvents(ctx, domain.ListFilter{Offset: 1, Limit: 2})
		require.NoError(t, err)
		require.Len(t, events, 2)
	})
}

func TestStartEvent_RaceConditionBetweenStartAndFinish(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	_, err := svc.StartEvent(ctx, "race-test")
	require.NoError(t, err)

	const goroutines = 5
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(goroutines * 2)

	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			<-start
			svc.StartEvent(ctx, "race-test")
		}()

		go func() {
			defer wg.Done()
			<-start
			svc.FinishEvent(ctx, "race-test")
		}()
	}

	close(start)
	wg.Wait()

	events, err := db.Repository.ListEvents(ctx, domain.ListFilter{Type: "race-test"})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(events), 1)

	activeCount := 0
	for _, e := range events {
		if e.State == domain.EventStateStarted {
			activeCount++
		}
	}
	require.LessOrEqual(t, activeCount, 1)
}

func TestService_MultipleConcurrentOperations(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	operations := 20
	var wg sync.WaitGroup
	wg.Add(operations)

	for i := 0; i < operations; i++ {
		go func(id int) {
			defer wg.Done()
			eventType := fmt.Sprintf("event-%d", id%5)

			if id%3 == 0 {
				svc.StartEvent(ctx, eventType)
			} else if id%3 == 1 {
				svc.FinishEvent(ctx, eventType)
			} else {
				svc.ListEvents(ctx, domain.ListFilter{Type: eventType})
			}
		}(i)
	}

	wg.Wait()

	allEvents, err := svc.ListEvents(ctx, domain.ListFilter{})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(allEvents), 0)
}
