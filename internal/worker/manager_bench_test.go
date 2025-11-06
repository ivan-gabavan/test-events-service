package worker_test

import (
	"context"
	"fmt"
	"testing"

	"events-service/internal/worker"
)

func BenchmarkManager_SingleKey(b *testing.B) {
	manager := worker.NewManager(128, 8)
	defer manager.Close()

	ctx := context.Background()
	key := "bench-key"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := manager.Do(ctx, key, func(ctx context.Context) (any, error) {
			return i, nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkManager_MultipleKeys(b *testing.B) {
	manager := worker.NewManager(128, 8)
	defer manager.Close()

	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("key-%d", i%10)
		_, err := manager.Do(ctx, key, func(ctx context.Context) (any, error) {
			return i, nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkManager_Parallel(b *testing.B) {
	manager := worker.NewManager(256, 16)
	defer manager.Close()

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			key := fmt.Sprintf("key-%d", i%100)
			manager.Do(ctx, key, func(ctx context.Context) (any, error) {
				return i, nil
			})
			i++
		}
	})
}

func BenchmarkManager_WorkerCountComparison(b *testing.B) {
	workerCounts := []int{1, 4, 8, 16, 32}

	for _, count := range workerCounts {
		b.Run(fmt.Sprintf("workers-%d", count), func(b *testing.B) {
			manager := worker.NewManager(128, count)
			defer manager.Close()

			ctx := context.Background()

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				key := fmt.Sprintf("key-%d", i%50)
				manager.Do(ctx, key, func(ctx context.Context) (any, error) {
					return i, nil
				})
			}
		})
	}
}
