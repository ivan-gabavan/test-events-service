package service_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"events-service/internal/domain"
	"events-service/internal/service"
	"events-service/internal/testutil"
	"events-service/internal/worker"
)

func TestCorrectness_UnderLoad_100ConcurrentRequests(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(128, 32), 100)

	const numGoroutines = 100
	const numTypes = 10

	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	successCount := int32(0)
	errorCount := int32(0)

	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()

			eventType := fmt.Sprintf("type-%d", id%numTypes)

			_, err := svc.StartEvent(ctx, eventType)
			if err != nil {
				atomic.AddInt32(&errorCount, 1)
			} else {
				atomic.AddInt32(&successCount, 1)
			}
		}(i)
	}

	wg.Wait()

	require.Equal(t, int32(0), errorCount)
	require.Equal(t, int32(numGoroutines), successCount)

	for i := 0; i < numTypes; i++ {
		eventType := fmt.Sprintf("type-%d", i)
		events, err := svc.ListEvents(ctx, domain.ListFilter{Type: eventType, Offset: 0, Limit: 100})
		require.NoError(t, err)
		require.Len(t, events, 1, "Expected exactly one event for type %s", eventType)
	}
}

func TestCorrectness_MixedOperations_UnderLoad(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(128, 32), 100)

	const numOperations = 200
	const numTypes = 5

	operations := make([]func(), 0, numOperations)

	var startCount, finishCount, listCount atomic.Int32
	var errors []error
	var mu sync.Mutex

	for i := 0; i < numOperations; i++ {
		eventType := fmt.Sprintf("load-type-%d", i%numTypes)

		switch i % 3 {
		case 0:
			operations = append(operations, func() {
				_, err := svc.StartEvent(ctx, eventType)
				if err != nil {
					mu.Lock()
					errors = append(errors, err)
					mu.Unlock()
				}
				startCount.Add(1)
			})
		case 1:
			operations = append(operations, func() {
				_, err := svc.FinishEvent(ctx, eventType)
				if err != nil && err != domain.ErrNotFound {
					mu.Lock()
					errors = append(errors, err)
					mu.Unlock()
				}
				finishCount.Add(1)
			})
		case 2:
			operations = append(operations, func() {
				_, err := svc.ListEvents(ctx, domain.ListFilter{Type: eventType, Offset: 0, Limit: 10})
				if err != nil {
					mu.Lock()
					errors = append(errors, err)
					mu.Unlock()
				}
				listCount.Add(1)
			})
		}
	}

	var wg sync.WaitGroup
	wg.Add(len(operations))

	for _, op := range operations {
		go func(operation func()) {
			defer wg.Done()
			operation()
		}(op)
	}

	wg.Wait()

	require.Empty(t, errors, "Unexpected errors during operations")
	require.Greater(t, startCount.Load(), int32(0))
	require.Greater(t, finishCount.Load(), int32(0))
	require.Greater(t, listCount.Load(), int32(0))

	allEvents, err := svc.ListEvents(ctx, domain.ListFilter{Type: "", Offset: 0, Limit: 1000})
	require.NoError(t, err)

	for _, event := range allEvents {
		if event.State == domain.EventStateFinished {
			require.NotNil(t, event.FinishedAt)
		}
	}
}

func TestCorrectness_NoDeadlocks(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(2, 2), 100)

	done := make(chan bool)
	timeout := time.After(5 * time.Second)

	go func() {
		var wg sync.WaitGroup
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()

				eventType := fmt.Sprintf("deadlock-test-%d", id%2)

				for j := 0; j < 5; j++ {
					svc.StartEvent(ctx, eventType)
					svc.FinishEvent(ctx, eventType)
				}
			}(i)
		}
		wg.Wait()
		done <- true
	}()

	select {
	case <-done:

	case <-timeout:
		t.Fatal("Test timed out - possible deadlock")
	}
}

func TestCorrectness_GracefulDegradation(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(1, 1), 100)

	shortCtx, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	canceledCount := int32(0)
	successCount := int32(0)

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			_, err := svc.StartEvent(shortCtx, fmt.Sprintf("timeout-%d", id))
			if err == context.DeadlineExceeded || err == context.Canceled {
				atomic.AddInt32(&canceledCount, 1)
			} else if err == nil {
				atomic.AddInt32(&successCount, 1)
			}
		}(i)
	}

	wg.Wait()

	require.Greater(t, canceledCount+successCount, int32(0))
}
