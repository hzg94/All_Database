package worker

import (
	"context"
	"time"

	"jumai/internal/engine"
)

type Scheduler struct {
	svc *engine.Service
}

func NewScheduler(svc *engine.Service) *Scheduler {
	return &Scheduler{svc: svc}
}

// Start runs background automation loops until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	queueTicker := time.NewTicker(2500 * time.Millisecond)
	renameTicker := time.NewTicker(3 * time.Minute)
	refreshTicker := time.NewTicker(10 * time.Minute)
	aiScanTicker := time.NewTicker(15 * time.Minute)

	go func() {
		defer queueTicker.Stop()
		defer renameTicker.Stop()
		defer refreshTicker.Stop()
		defer aiScanTicker.Stop()

		_, _, _ = s.svc.SyncDownloadQueue()

		for {
			select {
			case <-ctx.Done():
				return
			case <-queueTicker.C:
				_, _, _ = s.svc.SyncDownloadQueue()
			case <-renameTicker.C:
				s.svc.RunAutoRenameScan()
			case <-refreshTicker.C:
				_, _ = s.svc.RefreshSeriesMetadata("")
			case <-aiScanTicker.C:
				s.svc.RunScheduledAIScanIfEnabled()
			}
		}
	}()
}
