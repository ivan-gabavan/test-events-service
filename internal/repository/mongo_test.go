package repository_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"

	"events-service/internal/domain"
	"events-service/internal/repository"
	"events-service/internal/testutil"
)

func TestMongoRepository_InsertEvent(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	event := &domain.Event{
		Type:      "deployment",
		State:     domain.EventStateStarted,
		StartedAt: now,
	}

	err := db.Repository.InsertEvent(ctx, event)
	require.NoError(t, err)
	require.NotEmpty(t, event.ID)

	var doc bson.M
	err = db.Collection.FindOne(ctx, bson.M{"_id": bson.M{"$exists": true}}).Decode(&doc)
	require.NoError(t, err)
	require.Equal(t, "deployment", doc["type"])
	require.Equal(t, int32(0), doc["state"])
}

func TestMongoRepository_UniqueActiveConstraint(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	eventType := "meeting"

	event1 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}

	err := db.Repository.InsertEvent(ctx, event1)
	require.NoError(t, err)

	event2 := &domain.Event{
		Type:      eventType,
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}

	err = db.Repository.InsertEvent(ctx, event2)
	require.ErrorIs(t, err, domain.ErrDuplicateActive)

	testutil.AssertEventCount(t, db.Collection, 1)
}

func TestMongoRepository_ConcurrentInsertSameType(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	eventType := "build"
	const goroutines = 5

	var wg sync.WaitGroup
	wg.Add(goroutines)

	successCount := 0
	var mu sync.Mutex

	for range goroutines {
		go func() {
			defer wg.Done()
			event := &domain.Event{
				Type:      eventType,
				State:     domain.EventStateStarted,
				StartedAt: time.Now().UTC(),
			}
			err := db.Repository.InsertEvent(ctx, event)
			mu.Lock()
			if err == nil {
				successCount++
			}
			mu.Unlock()
		}()
	}

	wg.Wait()

	require.Equal(t, 1, successCount)
	testutil.AssertActiveEventCount(t, db.Collection, eventType, 1)
}

func TestMongoRepository_FindActiveByType(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	repo := repository.NewMongoRepository(db.Collection)

	_, err := repo.FindActiveByType(ctx, "nonexistent")
	require.ErrorIs(t, err, domain.ErrNotFound)

	activeEvent := &domain.Event{
		Type:      "testing",
		State:     domain.EventStateStarted,
		StartedAt: now,
	}
	err = repo.InsertEvent(ctx, activeEvent)
	require.NoError(t, err)

	finishedTime := now.Add(time.Hour)
	finishedEvent := &domain.Event{
		Type:       "testing",
		State:      domain.EventStateFinished,
		StartedAt:  now.Add(-time.Hour),
		FinishedAt: &finishedTime,
	}
	err = repo.InsertEvent(ctx, finishedEvent)
	require.NoError(t, err)

	found, err := repo.FindActiveByType(ctx, "testing")
	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, activeEvent.ID, found.ID)
	require.Equal(t, domain.EventStateStarted, found.State)
}

func TestMongoRepository_FinishEvent(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	startTime := time.Now().UTC().Truncate(time.Millisecond)
	finishTime := startTime.Add(time.Hour)

	repo := repository.NewMongoRepository(db.Collection)

	_, err := repo.FinishEvent(ctx, "nonexistent", finishTime)
	require.ErrorIs(t, err, domain.ErrNotFound)

	event := &domain.Event{
		Type:      "process",
		State:     domain.EventStateStarted,
		StartedAt: startTime,
	}
	err = repo.InsertEvent(ctx, event)
	require.NoError(t, err)

	finished, err := repo.FinishEvent(ctx, "process", finishTime)
	require.NoError(t, err)
	require.NotNil(t, finished)
	require.Equal(t, event.ID, finished.ID)
	require.Equal(t, domain.EventStateFinished, finished.State)
	require.NotNil(t, finished.FinishedAt)
	require.WithinDuration(t, finishTime, *finished.FinishedAt, time.Millisecond)

	active, err := repo.FindActiveByType(ctx, "process")
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.Nil(t, active)
}

func TestMongoRepository_ConcurrentFinishEvent(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	repo := repository.NewMongoRepository(db.Collection)

	event := &domain.Event{
		Type:      "task",
		State:     domain.EventStateStarted,
		StartedAt: time.Now().UTC(),
	}
	err := repo.InsertEvent(ctx, event)
	require.NoError(t, err)

	const goroutines = 3
	var wg sync.WaitGroup
	wg.Add(goroutines)

	successCount := 0
	var mu sync.Mutex

	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			_, err := repo.FinishEvent(ctx, "task", time.Now().UTC())
			mu.Lock()
			if err == nil {
				successCount++
			}
			mu.Unlock()
		}()
	}

	wg.Wait()

	require.Equal(t, 1, successCount)

	active, err := repo.FindActiveByType(ctx, "task")
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.Nil(t, active)
}

func TestMongoRepository_ListEvents(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	ctx := context.Background()
	repo := repository.NewMongoRepository(db.Collection)

	baseTime := time.Now().UTC().Truncate(time.Millisecond)
	finishedTime1 := baseTime.Add(-30 * time.Minute)
	finishedTime2 := baseTime.Add(-15 * time.Minute)

	events := []domain.Event{
		{Type: "deploy", State: domain.EventStateFinished, StartedAt: baseTime.Add(-3 * time.Hour), FinishedAt: &finishedTime1},
		{Type: "build", State: domain.EventStateStarted, StartedAt: baseTime.Add(-2 * time.Hour)},
		{Type: "deploy", State: domain.EventStateStarted, StartedAt: baseTime.Add(-1 * time.Hour)},
		{Type: "test", State: domain.EventStateFinished, StartedAt: baseTime, FinishedAt: &finishedTime2},
	}

	for _, e := range events {
		event := e
		err := repo.InsertEvent(ctx, &event)
		require.NoError(t, err)
	}

	t.Run("ListAll", func(t *testing.T) {
		result, err := repo.ListEvents(ctx, domain.ListFilter{})
		require.NoError(t, err)
		require.Len(t, result, 4)
		require.Equal(t, "test", result[0].Type)
		require.Equal(t, "deploy", result[1].Type)
		require.Equal(t, "build", result[2].Type)
		require.Equal(t, "deploy", result[3].Type)
	})

	t.Run("FilterByType", func(t *testing.T) {
		result, err := repo.ListEvents(ctx, domain.ListFilter{Type: "deploy"})
		require.NoError(t, err)
		require.Len(t, result, 2)
		for _, e := range result {
			require.Equal(t, "deploy", e.Type)
		}
	})

	t.Run("Pagination", func(t *testing.T) {
		result, err := repo.ListEvents(ctx, domain.ListFilter{Offset: 1, Limit: 2})
		require.NoError(t, err)
		require.Len(t, result, 2)
		require.Equal(t, "deploy", result[0].Type)
		require.Equal(t, "build", result[1].Type)
	})

	t.Run("EmptyResult", func(t *testing.T) {
		result, err := repo.ListEvents(ctx, domain.ListFilter{Type: "nonexistent"})
		require.NoError(t, err)
		require.Empty(t, result)
	})
}
