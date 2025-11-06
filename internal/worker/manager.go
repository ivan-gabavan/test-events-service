package worker

import (
	"context"
	"fmt"
	"hash/fnv"
	"sync"
)

// Manager manages a pool of workers for concurrent task execution
type Manager struct {
	bufferSize  int
	workerCount uint64

	mu      sync.Mutex
	workers map[uint64]*typeWorker
}

// NewManager creates a new Manager with specified buffer size and worker count
func NewManager(bufferSize, workerCount int) *Manager {
	if bufferSize <= 0 {
		bufferSize = 1
	}
	if workerCount <= 0 {
		workerCount = 1
	}
	return &Manager{
		bufferSize:  bufferSize,
		workerCount: uint64(workerCount),
		workers:     make(map[uint64]*typeWorker, workerCount),
	}
}

// Do executes a function using a worker selected based on the provided key
func (m *Manager) Do(ctx context.Context, key string, fn func(context.Context) (any, error)) (any, error) {
	worker := m.getOrCreateWorker(key)
	return worker.do(ctx, fn)
}

// Close shuts down all workers in the manager
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var firstErr error
	for key, worker := range m.workers {
		if err := worker.close(); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("worker %d: %w", key, err)
		}
		delete(m.workers, key)
	}

	return firstErr
}

func (m *Manager) getOrCreateWorker(key string) *typeWorker {
	bucket := m.bucketFor(key)

	m.mu.Lock()
	defer m.mu.Unlock()

	if w, ok := m.workers[bucket]; ok {
		return w
	}

	w := newTypeWorker(m.bufferSize)
	m.workers[bucket] = w
	return w
}

func (m *Manager) bucketFor(key string) uint64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte(key))
	return hasher.Sum64() % m.workerCount
}

type typeWorker struct {
	jobs     chan job
	once     sync.Once
	wg       sync.WaitGroup
	closed   chan struct{}
	mu       sync.RWMutex
	isClosed bool
}

type job struct {
	ctx    context.Context
	fn     func(context.Context) (any, error)
	result chan jobResult
}

type jobResult struct {
	value any
	err   error
}

func newTypeWorker(bufferSize int) *typeWorker {
	w := &typeWorker{
		jobs:   make(chan job, bufferSize),
		closed: make(chan struct{}),
	}

	w.wg.Add(1)
	go w.loop()

	return w
}

func (w *typeWorker) do(ctx context.Context, fn func(context.Context) (any, error)) (any, error) {
	w.mu.RLock()
	if w.isClosed {
		w.mu.RUnlock()
		return nil, fmt.Errorf("worker stopped")
	}
	w.mu.RUnlock()

	resultCh := make(chan jobResult, 1)
	j := job{
		ctx:    ctx,
		fn:     fn,
		result: resultCh,
	}

	select {
	case w.jobs <- j:
	case <-w.closed:
		return nil, fmt.Errorf("worker stopped")
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	select {
	case res := <-resultCh:
		return res.value, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-w.closed:
		return nil, fmt.Errorf("worker stopped")
	}
}

func (w *typeWorker) loop() {
	defer w.wg.Done()

	for {
		select {
		case j, ok := <-w.jobs:
			if !ok {
				return
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						j.result <- jobResult{err: fmt.Errorf("worker panic: %v", r)}
					}
				}()
				val, err := j.fn(j.ctx)
				j.result <- jobResult{value: val, err: err}
			}()
		case <-w.closed:
			return
		}
	}
}

func (w *typeWorker) close() error {
	var err error
	w.once.Do(func() {
		w.mu.Lock()
		w.isClosed = true
		w.mu.Unlock()

		close(w.closed)
		w.wg.Wait()
	})
	return err
}
