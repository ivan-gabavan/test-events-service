package repository_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"

	"events-service/internal/domain"
	"events-service/internal/repository"
	"events-service/internal/testutil"
)

// TestMongoOrdering_SequentialOperationsOrder tests if sequential operations maintain order
func TestMongoOrdering_SequentialOperationsOrder(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	repo := repository.NewMongoRepository(db.Collection)
	eventType := "order-test"

	// Operation 1: Insert event (should succeed)
	event1 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}
	err := repo.InsertEvent(ctx, event1)
	require.NoError(t, err)
	firstID := event1.ID

	// Operation 2: Try to insert duplicate (should fail)
	event2 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC().Add(time.Second),
	}
	err = repo.InsertEvent(ctx, event2)
	require.ErrorIs(t, err, domain.ErrDuplicateActive)

	// Operation 3: Finish first event (should succeed)
	finished, err := repo.FinishEvent(ctx, eventType, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, firstID, finished.ID)

	// Operation 4: Insert new event after finish (should succeed)
	event3 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC().Add(2 * time.Second),
	}
	err = repo.InsertEvent(ctx, event3)
	require.NoError(t, err)
	require.NotEqual(t, firstID, event3.ID)
}

// TestMongoOrdering_NetworkDelaySimulation simulates network delays between operations
func TestMongoOrdering_NetworkDelaySimulation(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	eventType := "delay-test"

	// Create multiple repository instances (simulating different connections)
	repo1 := repository.NewMongoRepository(db.Collection)
	repo2 := repository.NewMongoRepository(db.Collection)

	// Track operation order and results
	type result struct {
		op   string
		err  error
		time time.Time
	}
	results := make([]result, 0, 4)
	var mu sync.Mutex

	var wg sync.WaitGroup

	// Op1: Insert via repo1 (with delay)
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(50 * time.Millisecond) // Simulate network delay

		event := &domain.Event{
			Type:      eventType,
			State:     domain.EventStateStarted,
			StartedAt: time.Now().UTC(),
		}
		err := repo1.InsertEvent(ctx, event)

		mu.Lock()
		results = append(results, result{op: "insert1", err: err, time: time.Now()})
		mu.Unlock()
	}()

	// Op2: Insert via repo2 (faster, should arrive first but fail due to constraint)
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond) // Less delay

		event := &domain.Event{
			Type:      eventType,
			State:     domain.EventStateStarted,
			StartedAt: time.Now().UTC(),
		}
		err := repo2.InsertEvent(ctx, event)

		mu.Lock()
		results = append(results, result{op: "insert2", err: err, time: time.Now()})
		mu.Unlock()
	}()

	wg.Wait()

	// Analyze results
	require.Len(t, results, 2)

	successCount := 0
	for _, r := range results {
		if r.err == nil {
			successCount++
		}
	}

	// Exactly one should succeed regardless of arrival order
	require.Equal(t, 1, successCount, "Exactly one insert should succeed")

	// Verify database state
	events, err := repo1.ListEvents(ctx, domain.ListFilter{Type: eventType})
	require.NoError(t, err)
	require.Len(t, events, 1, "Should have exactly one event in database")
}

// TestMongoOrdering_RapidFireOperations tests rapid sequential operations
func TestMongoOrdering_RapidFireOperations(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	repo := repository.NewMongoRepository(db.Collection)
	eventType := "rapid-fire"

	// Rapid fire: Insert → Finish → Insert → Finish
	// All from same connection, should maintain order

	// Insert 1
	event1 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}
	err := repo.InsertEvent(ctx, event1)
	require.NoError(t, err)
	id1 := event1.ID

	// Immediately finish
	finished1, err := repo.FinishEvent(ctx, eventType, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, id1, finished1.ID)

	// Immediately insert new
	event2 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}
	err = repo.InsertEvent(ctx, event2)
	require.NoError(t, err)
	id2 := event2.ID
	require.NotEqual(t, id1, id2)

	// Immediately finish again
	finished2, err := repo.FinishEvent(ctx, eventType, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, id2, finished2.ID)

	// Verify final state
	events, err := repo.ListEvents(ctx, domain.ListFilter{Type: eventType})
	require.NoError(t, err)
	require.Len(t, events, 2)
	for _, e := range events {
		require.Equal(t, domain.EventStateFinished, e.State)
	}
}

// TestMongoOrdering_ConcurrentFinishWithDelay tests finish operations with varying delays
func TestMongoOrdering_ConcurrentFinishWithDelay(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	repo := repository.NewMongoRepository(db.Collection)
	eventType := "finish-delay"

	// Create an active event
	event := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}
	err := repo.InsertEvent(ctx, event)
	require.NoError(t, err)

	// Launch multiple finish operations with different delays
	const numFinishOps = 5
	var wg sync.WaitGroup
	successCount := int32(0)

	for i := 0; i < numFinishOps; i++ {
		wg.Add(1)
		delay := time.Duration(i*10) * time.Millisecond

		go func(d time.Duration) {
			defer wg.Done()
			time.Sleep(d)

			_, err := repo.FinishEvent(ctx, eventType, time.Now().UTC())
			if err == nil {
				atomic.AddInt32(&successCount, 1)
			}
		}(delay)
	}

	wg.Wait()

	// Only one finish should succeed
	require.Equal(t, int32(1), atomic.LoadInt32(&successCount))

	// Verify event is finished
	active, err := repo.FindActiveByType(ctx, eventType)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.Nil(t, active)
}

// TestMongoOrdering_TransactionBoundary tests operations across transaction boundaries
func TestMongoOrdering_TransactionBoundary(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	eventType := "tx-boundary"

	coll := db.Collection

	_, err := coll.InsertOne(ctx, bson.M{
		"type":       eventType,
		"state":      0,
		"started_at": time.Now().UTC(),
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	var insertSucceeded atomic.Bool
	var updateSucceeded atomic.Bool

	wg.Add(1)
	go func() {
		defer wg.Done()

		filter := bson.M{
			"type":  eventType,
			"state": 0,
		}
		update := bson.M{
			"$set": bson.M{
				"state":       1,
				"finished_at": time.Now().UTC(),
			},
		}

		var result bson.M
		err := coll.FindOneAndUpdate(ctx, filter, update).Decode(&result)
		if err == nil {
			updateSucceeded.Store(true)
			t.Log("Update succeeded")
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()

		_, err := coll.InsertOne(ctx, bson.M{
			"type":       eventType,
			"state":      0,
			"started_at": time.Now().UTC(),
		})
		if err == nil {
			insertSucceeded.Store(true)
			t.Log("Insert succeeded")
		} else {
			t.Log("Insert failed (expected):", err)
		}
	}()

	wg.Wait()

	count, err := coll.CountDocuments(ctx, bson.M{"type": eventType})
	require.NoError(t, err)

	if updateSucceeded.Load() && insertSucceeded.Load() {
		require.Equal(t, int64(2), count, "Both operations succeeded, should have 2 documents")
	} else if updateSucceeded.Load() && !insertSucceeded.Load() {
		require.Equal(t, int64(1), count, "Only update succeeded, should have 1 document")
	} else if !updateSucceeded.Load() && insertSucceeded.Load() {
		t.Fatal("Unexpected: insert succeeded but update failed")
	} else {
		t.Fatal("Unexpected: both operations failed")
	}
}

// TestMongoOrdering_ConnectionPoolEffect tests effect of connection pooling
func TestMongoOrdering_ConnectionPoolEffect(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping connection pool test in short mode")
	}

	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()

	// Create multiple repository instances to simulate different goroutines
	// Each might use different connections from the pool
	const numRepos = 10
	repos := make([]*repository.MongoRepository, numRepos)
	for i := 0; i < numRepos; i++ {
		repos[i] = repository.NewMongoRepository(db.Collection)
	}

	// Test pattern: Each repo tries to create events for different types
	// This tests if connection pooling affects operation ordering

	var wg sync.WaitGroup
	errors := make(chan error, numRepos*3)

	for i, repo := range repos {
		wg.Add(1)
		eventType := fmt.Sprintf("pool-test-%d", i)
		r := repo

		go func(et string) {
			defer wg.Done()

			// Operation sequence for each type
			// 1. Insert
			event := &domain.Event{
				Type:      et,
				State:     domain.EventStateStarted,
				StartedAt: time.Now().UTC(),
			}
			if err := r.InsertEvent(ctx, event); err != nil {
				errors <- fmt.Errorf("insert %s: %w", et, err)
				return
			}

			// 2. Immediate finish
			if _, err := r.FinishEvent(ctx, et, time.Now().UTC()); err != nil {
				errors <- fmt.Errorf("finish %s: %w", et, err)
				return
			}

			// 3. Insert new
			event2 := &domain.Event{
				Type:      et,
				State:     domain.EventStateStarted,
				StartedAt: time.Now().UTC(),
			}
			if err := r.InsertEvent(ctx, event2); err != nil {
				errors <- fmt.Errorf("insert2 %s: %w", et, err)
			}
		}(eventType)
	}

	wg.Wait()
	close(errors)

	// Check for errors
	for err := range errors {
		t.Errorf("Operation failed: %v", err)
	}

	// Verify each type has exactly 2 events (1 finished, 1 active)
	for i := 0; i < numRepos; i++ {
		eventType := fmt.Sprintf("pool-test-%d", i)

		events, err := repos[0].ListEvents(ctx, domain.ListFilter{Type: eventType})
		require.NoError(t, err)
		require.Len(t, events, 2, "Type %s should have 2 events", eventType)

		activeCount := 0
		for _, e := range events {
			if e.State == domain.EventStateStarted {
				activeCount++
			}
		}
		require.Equal(t, 1, activeCount, "Type %s should have exactly 1 active event", eventType)
	}
}
