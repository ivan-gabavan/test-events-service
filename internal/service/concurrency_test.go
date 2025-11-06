package service_test

import (
	"context"
	"errors"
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

// TestConcurrency_StartStartFinishStart tests sequence: Start -> Start -> Finish -> Start for same type
func TestConcurrency_StartStartFinishStart(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)
	eventType := "test-seq-1"

	event1, err := svc.StartEvent(ctx, eventType)
	require.NoError(t, err)
	require.NotNil(t, event1)
	firstID := event1.ID

	event2, err := svc.StartEvent(ctx, eventType)
	require.NoError(t, err)
	require.Equal(t, firstID, event2.ID)

	finished, err := svc.FinishEvent(ctx, eventType)
	require.NoError(t, err)
	require.Equal(t, firstID, finished.ID)
	require.Equal(t, domain.EventStateFinished, finished.State)

	event3, err := svc.StartEvent(ctx, eventType)
	require.NoError(t, err)
	require.NotEqual(t, firstID, event3.ID, "Should create new event after previous finished")
	require.Equal(t, domain.EventStateStarted, event3.State)
}

// TestConcurrency_StartFinishFinishStart tests sequence: Start -> Finish -> Finish -> Start
func TestConcurrency_StartFinishFinishStart(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)
	eventType := "test-seq-2"

	event1, err := svc.StartEvent(ctx, eventType)
	require.NoError(t, err)
	firstID := event1.ID

	finished1, err := svc.FinishEvent(ctx, eventType)
	require.NoError(t, err)
	require.Equal(t, firstID, finished1.ID)

	_, err = svc.FinishEvent(ctx, eventType)
	require.ErrorIs(t, err, domain.ErrNotFound)

	event2, err := svc.StartEvent(ctx, eventType)
	require.NoError(t, err)
	require.NotEqual(t, firstID, event2.ID)
}

// TestConcurrency_ParallelStartsWithDelayedFinish tests multiple starts arriving while finish is processing
func TestConcurrency_ParallelStartsWithDelayedFinish(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)
	eventType := "test-delayed"

	_, err := svc.StartEvent(ctx, eventType)
	require.NoError(t, err)

	var wg sync.WaitGroup
	results := make(chan string, 10)

	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond) 
		_, err := svc.FinishEvent(ctx, eventType)
		if err == nil {
			results <- "finish-success"
		} else {
			results <- "finish-failed"
		}
	}()

	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(15 * time.Millisecond) 
			_, err := svc.StartEvent(ctx, eventType)
			if err == nil {
				results <- "start-success"
			}
		}()
	}

	wg.Wait()
	close(results)

	finishCount := 0
	startCount := 0
	for result := range results {
		switch result {
		case "finish-success":
			finishCount++
		case "start-success":
			startCount++
		}
	}

	require.Equal(t, 1, finishCount, "Exactly one finish should succeed")
	require.Equal(t, 5, startCount, "All starts should succeed after finish")

	events, err := db.Repository.ListEvents(ctx, domain.ListFilter{Type: eventType})
	require.NoError(t, err)
	require.Len(t, events, 2, "Should have 2 events: 1 finished, 1 started")
}

// TestConcurrency_RapidStartFinishCycles tests rapid alternation between start and finish
func TestConcurrency_RapidStartFinishCycles(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)
	eventType := "test-rapid"

	const cycles = 10
	for i := 0; i < cycles; i++ {
		event, err := svc.StartEvent(ctx, eventType)
		require.NoError(t, err, "Cycle %d: start failed", i)
		require.Equal(t, domain.EventStateStarted, event.State)

		finished, err := svc.FinishEvent(ctx, eventType)
		require.NoError(t, err, "Cycle %d: finish failed", i)
		require.Equal(t, event.ID, finished.ID)
		require.Equal(t, domain.EventStateFinished, finished.State)
	}

	events, err := db.Repository.ListEvents(ctx, domain.ListFilter{Type: eventType})
	require.NoError(t, err)
	require.Len(t, events, cycles)

	for _, e := range events {
		require.Equal(t, domain.EventStateFinished, e.State)
	}
}

// TestConcurrency_InterleavedTypes tests that different event types don't interfere
func TestConcurrency_InterleavedTypes(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(32, 16), 100)

	types := []string{"type-a", "type-b", "type-c"}
	var wg sync.WaitGroup

	eventIDs := make(map[string]string)
	var mu sync.Mutex

	for _, eventType := range types {
		wg.Add(1)
		go func(et string) {
			defer wg.Done()
			event, err := svc.StartEvent(ctx, et)
			require.NoError(t, err)
			mu.Lock()
			eventIDs[et] = event.ID
			mu.Unlock()
		}(eventType)
	}
	wg.Wait()

	finished, err := svc.FinishEvent(ctx, "type-b")
	require.NoError(t, err)
	require.Equal(t, eventIDs["type-b"], finished.ID)

	newB, err := svc.StartEvent(ctx, "type-b")
	require.NoError(t, err)
	require.NotEqual(t, eventIDs["type-b"], newB.ID)

	activeA, err := db.Repository.FindActiveByType(ctx, "type-a")
	require.NoError(t, err)
	require.Equal(t, eventIDs["type-a"], activeA.ID)

	activeC, err := db.Repository.FindActiveByType(ctx, "type-c")
	require.NoError(t, err)
	require.Equal(t, eventIDs["type-c"], activeC.ID)
}

// TestConcurrency_WorkerPoolOrderGuarantee verifies FIFO processing within same event type
func TestConcurrency_WorkerPoolOrderGuarantee(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(1, 1), 100)
	eventType := "test-order"

	var operations []string
	var mu sync.Mutex

	svc.StartEvent(ctx, eventType)

	var wg sync.WaitGroup
	wg.Add(3)

	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
		_, err := svc.FinishEvent(ctx, eventType)
		mu.Lock()
		if err == nil {
			operations = append(operations, "finish1-success")
		} else {
			operations = append(operations, "finish1-failed")
		}
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		time.Sleep(20 * time.Millisecond)
		_, err := svc.StartEvent(ctx, eventType)
		mu.Lock()
		if err == nil {
			operations = append(operations, "start2-success")
		}
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		time.Sleep(30 * time.Millisecond)
		_, err := svc.FinishEvent(ctx, eventType)
		mu.Lock()
		if err == nil {
			operations = append(operations, "finish3-success")
		} else {
			operations = append(operations, "finish3-failed")
		}
		mu.Unlock()
	}()

	wg.Wait()

	require.Len(t, operations, 3)
	require.Equal(t, "finish1-success", operations[0])
	require.Equal(t, "start2-success", operations[1])
	require.Equal(t, "finish3-success", operations[2])
}

// TestConcurrency_BurstLoad tests system under burst of mixed operations
func TestConcurrency_BurstLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping burst load test in short mode")
	}

	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	svc := service.New(db.Repository, worker.NewManager(128, 32), 100)

	const numTypes = 20
	const opsPerType = 50

	var wg sync.WaitGroup
	errorsChan := make(chan error, numTypes*opsPerType)

	for i := 0; i < numTypes; i++ {
		eventType := fmt.Sprintf("type%d", i)

		for j := 0; j < opsPerType; j++ {
			wg.Add(1)
			operation := j % 3

			go func(et string, op int) {
				defer wg.Done()

				switch op {
				case 0:
					_, err := svc.StartEvent(ctx, et)
					if err != nil {
						errorsChan <- err
					}
				case 1:
					_, err := svc.FinishEvent(ctx, et)
					if err != nil && !errors.Is(err, domain.ErrNotFound) {
						errorsChan <- err
					}
				case 2:
					_, err := svc.ListEvents(ctx, domain.ListFilter{Type: et})
					if err != nil {
						errorsChan <- err
					}
				}
			}(eventType, operation)
		}
	}

	wg.Wait()
	close(errorsChan)

	for err := range errorsChan {
		t.Errorf("Unexpected error during burst load: %v", err)
	}

	allEvents, err := svc.ListEvents(ctx, domain.ListFilter{})
	require.NoError(t, err)

	activePerType := make(map[string]int)
	for _, event := range allEvents {
		if event.State == domain.EventStateStarted {
			activePerType[event.Type]++
		}
	}

	for eventType, count := range activePerType {
		require.LessOrEqual(t, count, 1, "Type %s has %d active events", eventType, count)
	}
}
