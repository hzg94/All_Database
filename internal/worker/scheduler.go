package worker

import (
	"context"
	"sync"
	"time"

	"jumai/internal/engine"
)

// Options configures the polling cadence and interval scaling of the background Scheduler.
type Options struct {
	QueueInterval time.Duration
	CheckInterval time.Duration
	MinuteUnit    time.Duration
	StartupDelay  time.Duration
}

// Scheduler drives real-time download client RPC queue synchronization and dynamically triggers
// all configured scheduled tasks (RSS incremental subscription sync, live component health checks,
// media auto-renaming, series air-date/disk refresh, scheduled AI path scan, and notification digests)
// strictly according to Workspace.ScheduledTasks / Workspace.Automation intervals.
type Scheduler struct {
	svc  *engine.Service
	opts Options

	mu       sync.Mutex
	inFlight map[string]bool
	wg       sync.WaitGroup
}

func NewScheduler(svc *engine.Service) *Scheduler {
	return NewSchedulerWithOptions(svc, Options{})
}

func NewSchedulerWithOptions(svc *engine.Service, opts Options) *Scheduler {
	if opts.QueueInterval <= 0 {
		opts.QueueInterval = 2500 * time.Millisecond
	}
	if opts.CheckInterval <= 0 {
		opts.CheckInterval = 5 * time.Second
	}
	if opts.MinuteUnit <= 0 {
		opts.MinuteUnit = time.Minute
	}
	return &Scheduler{
		svc:      svc,
		opts:     opts,
		inFlight: make(map[string]bool),
	}
}

// Start runs background download queue synchronization and dynamic scheduled task evaluation until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		queueTicker := time.NewTicker(s.opts.QueueInterval)
		checkTicker := time.NewTicker(s.opts.CheckInterval)
		defer queueTicker.Stop()
		defer checkTicker.Stop()

		s.dispatchQueueSync(ctx)

		if s.opts.StartupDelay > 0 {
			timer := time.NewTimer(s.opts.StartupDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}

		s.dispatchDueTasks(ctx)

		notifyCh := s.svc.SchedulerNotify()
		for {
			select {
			case <-ctx.Done():
				return
			case <-queueTicker.C:
				s.dispatchQueueSync(ctx)
			case <-checkTicker.C:
				s.dispatchDueTasks(ctx)
			case <-notifyCh:
				s.dispatchDueTasks(ctx)
			}
		}
	}()
}

// Wait blocks until the scheduler supervisor and all dispatched in-flight background tasks finish after ctx cancellation.
func (s *Scheduler) Wait() {
	s.wg.Wait()
}

const queueSyncTaskKey = "__queue_sync__"

func (s *Scheduler) dispatchQueueSync(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	if s.inFlight[queueSyncTaskKey] {
		s.mu.Unlock()
		return
	}
	s.inFlight[queueSyncTaskKey] = true
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.inFlight, queueSyncTaskKey)
			s.mu.Unlock()
			s.wg.Done()
		}()
		_, _, _ = s.svc.SyncDownloadQueue()
	}()
}

func (s *Scheduler) dispatchDueTasks(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	dueIDs := s.svc.DueScheduledTasks(time.Now(), s.opts.MinuteUnit)
	for _, id := range dueIDs {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		if s.inFlight[id] {
			s.mu.Unlock()
			continue
		}
		s.inFlight[id] = true
		s.wg.Add(1)
		s.mu.Unlock()

		go func(taskID string) {
			defer func() {
				s.mu.Lock()
				delete(s.inFlight, taskID)
				s.mu.Unlock()
				s.wg.Done()
			}()
			s.svc.RunScheduledTaskAuto(ctx, taskID)
		}(id)
	}
}
