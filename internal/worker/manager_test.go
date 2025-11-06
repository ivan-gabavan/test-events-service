package worker_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"events-service/internal/worker"
)

func TestManager_FIFOGuarantee(t *testing.T) {
	manager := worker.NewManager(100, 4)
	defer manager.Close()

	ctx := context.Background()
	const key = "test-key"
	const taskCount = 20

	var results []int
	var mu sync.Mutex

	for i := 0; i < taskCount; i++ {
		taskID := i
		go func() {
			manager.Do(ctx, key, func(ctx context.Context) (any, error) {
				mu.Lock()
				results = append(results, taskID)
				mu.Unlock()
				time.Sleep(5 * time.Millisecond)
				return taskID, nil
			})
		}()
		time.Sleep(time.Millisecond)
	}

	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()

	require.Len(t, results, taskCount)
	for i := 0; i < taskCount; i++ {
		require.Equal(t, i, results[i], "FIFO order violated at position %d", i)
	}
}

func TestManager_ParallelProcessingDifferentKeys(t *testing.T) {
	manager := worker.NewManager(10, 4)
	defer manager.Close()

	ctx := context.Background()
	const keysCount = 5
	const tasksPerKey = 4

	var executionTimes sync.Map
	var wg sync.WaitGroup
	wg.Add(keysCount * tasksPerKey)

	startTime := time.Now()

	for i := 0; i < keysCount; i++ {
		key := fmt.Sprintf("key-%d", i)
		for j := 0; j < tasksPerKey; j++ {
			go func(k string) {
				defer wg.Done()
				_, err := manager.Do(ctx, k, func(ctx context.Context) (any, error) {
					time.Sleep(10 * time.Millisecond)
					executionTimes.Store(k, time.Since(startTime))
					return nil, nil
				})
				require.NoError(t, err)
			}(key)
		}
	}

	wg.Wait()

	var minTime, maxTime time.Duration
	first := true
	executionTimes.Range(func(key, value any) bool {
		duration := value.(time.Duration)
		if first {
			minTime = duration
			maxTime = duration
			first = false
		} else {
			if duration < minTime {
				minTime = duration
			}
			if duration > maxTime {
				maxTime = duration
			}
		}
		return true
	})

	timeDiff := maxTime - minTime
	require.Less(t, timeDiff, 100*time.Millisecond,
		"Keys should process in parallel, time difference too large: %v", timeDiff)
}

func TestManager_ContextCancellation(t *testing.T) {
	manager := worker.NewManager(1, 2)
	defer manager.Close()

	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{})
	done := make(chan struct{})

	go func() {
		_, err := manager.Do(ctx, "key", func(ctx context.Context) (any, error) {
			close(started)
			time.Sleep(100 * time.Millisecond)
			return nil, nil
		})
		require.Error(t, err)
		require.Equal(t, context.Canceled, err)
		close(done)
	}()

	<-started
	cancel()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Task did not complete after context cancellation")
	}
}

func TestManager_GracefulShutdown(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping graceful shutdown test in short mode")
	}

	manager := worker.NewManager(10, 2)
	ctx := context.Background()

	var wg sync.WaitGroup
	wg.Add(10)

	for i := 0; i < 10; i++ {
		go func(id int) {
			defer wg.Done()
			key := fmt.Sprintf("key-%d", id%2)
			manager.Do(ctx, key, func(ctx context.Context) (any, error) {
				time.Sleep(10 * time.Millisecond)
				return nil, nil
			})
		}(i)
	}

	time.Sleep(20 * time.Millisecond)

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	err := manager.Close()
	require.NoError(t, err)

	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
	}
}

func TestManager_PanicRecovery(t *testing.T) {
	manager := worker.NewManager(5, 2)
	defer manager.Close()

	ctx := context.Background()
	const key = "panic-key"

	_, err := manager.Do(ctx, key, func(ctx context.Context) (any, error) {
		panic("test panic")
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "panic")

	val, err := manager.Do(ctx, key, func(ctx context.Context) (any, error) {
		return "success", nil
	})
	require.NoError(t, err)
	require.Equal(t, "success", val)
}

func TestManager_ReturnValues(t *testing.T) {
	manager := worker.NewManager(5, 2)
	defer manager.Close()

	ctx := context.Background()

	type result struct {
		ID    int
		Value string
	}

	expected := result{ID: 42, Value: "test"}

	val, err := manager.Do(ctx, "key", func(ctx context.Context) (any, error) {
		return expected, nil
	})

	require.NoError(t, err)
	require.Equal(t, expected, val)
}

func TestManager_ErrorPropagation(t *testing.T) {
	manager := worker.NewManager(5, 2)
	defer manager.Close()

	ctx := context.Background()
	expectedErr := fmt.Errorf("task failed")

	_, err := manager.Do(ctx, "key", func(ctx context.Context) (any, error) {
		return nil, expectedErr
	})

	require.Error(t, err)
	require.Equal(t, expectedErr, err)
}
