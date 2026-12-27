package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/google/uuid"
)

const maxRenderQueueActive = 16

type renderJobStatus string

const (
	renderJobQueued   renderJobStatus = "queued"
	renderJobRunning  renderJobStatus = "running"
	renderJobDone     renderJobStatus = "done"
	renderJobFailed   renderJobStatus = "failed"
	renderJobCanceled renderJobStatus = "canceled"
)

// RenderQueueJob represents one frozen export snapshot in the batch render queue.
type RenderQueueJob struct {
	ID         string              `json:"id"`
	Label      string              `json:"label"`
	OutputPath string              `json:"outputPath"`
	Status     renderJobStatus     `json:"status"`
	Stage      string              `json:"stage,omitempty"`
	Fraction   float64             `json:"fraction"`
	Error      string              `json:"error,omitempty"`
	Report     *media.ComposeReport `json:"report,omitempty"`
	EnqueuedAt time.Time           `json:"enqueuedAt"`
	FinishedAt time.Time           `json:"finishedAt,omitempty"`

	run    func(ctx context.Context, onProgress func(media.ComposeProgress)) (media.ComposeReport, error)
	cancel context.CancelFunc
}

// renderQueue executes frozen export snapshots sequentially while protecting
// against duplicate active output paths and unbounded queue growth.
type renderQueue struct {
	mu       sync.Mutex
	jobs     []*RenderQueueJob
	working  bool
	onChange func()
}

func newRenderQueue(onChange func()) *renderQueue {
	return &renderQueue{onChange: onChange}
}

func normalizeOutputKey(path string) string {
	return strings.ToLower(filepath.Clean(strings.TrimSpace(path)))
}

// Enqueue appends a frozen export job and starts the background queue worker
// if idle. Duplicate active output paths or exceeding maxRenderQueueActive
// returns a clear error without mutating the queue.
func (q *renderQueue) Enqueue(label, outputPath string, run func(ctx context.Context, onProgress func(media.ComposeProgress)) (media.ComposeReport, error)) (RenderQueueJob, error) {
	if strings.TrimSpace(outputPath) == "" {
		return RenderQueueJob{}, errors.New("output path is required")
	}
	if run == nil {
		return RenderQueueJob{}, errors.New("render runner is required")
	}
	key := normalizeOutputKey(outputPath)
	q.mu.Lock()
	active := 0
	for _, j := range q.jobs {
		if j.Status == renderJobQueued || j.Status == renderJobRunning {
			active++
			if normalizeOutputKey(j.OutputPath) == key {
				q.mu.Unlock()
				return RenderQueueJob{}, fmt.Errorf("output path already queued: %s", filepath.Base(outputPath))
			}
		}
	}
	if active >= maxRenderQueueActive {
		q.mu.Unlock()
		return RenderQueueJob{}, fmt.Errorf("render queue is full (limit %d active jobs)", maxRenderQueueActive)
	}
	if strings.TrimSpace(label) == "" {
		label = filepath.Base(outputPath)
	}
	job := &RenderQueueJob{
		ID:         uuid.NewString()[:8],
		Label:      label,
		OutputPath: outputPath,
		Status:     renderJobQueued,
		EnqueuedAt: time.Now(),
		run:        run,
	}
	q.jobs = append(q.jobs, job)
	startWorker := !q.working
	if startWorker {
		q.working = true
	}
	snap := *job
	cb := q.onChange
	q.mu.Unlock()
	if cb != nil {
		cb()
	}
	if startWorker {
		go q.drain()
	}
	return snap, nil
}

func (q *renderQueue) drain() {
	for {
		q.mu.Lock()
		var next *RenderQueueJob
		for _, j := range q.jobs {
			if j.Status == renderJobQueued {
				next = j
				break
			}
		}
		if next == nil {
			q.working = false
			cb := q.onChange
			q.mu.Unlock()
			if cb != nil {
				cb()
			}
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		next.Status = renderJobRunning
		next.cancel = cancel
		runFn := next.run
		cb := q.onChange
		q.mu.Unlock()
		if cb != nil {
			cb()
		}

		report, err := runFn(ctx, func(p media.ComposeProgress) {
			q.mu.Lock()
			next.Stage = p.Stage
			if p.Fraction >= 0 {
				next.Fraction = p.Fraction
			}
			cb := q.onChange
			q.mu.Unlock()
			if cb != nil {
				cb()
			}
		})
		cancel()

		q.mu.Lock()
		next.cancel = nil
		next.FinishedAt = time.Now()
		switch {
		case errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled:
			next.Status = renderJobCanceled
			next.Error = ""
		case err != nil:
			next.Status = renderJobFailed
			next.Error = err.Error()
		default:
			next.Status = renderJobDone
			next.Fraction = 1.0
			cp := report
			next.Report = &cp
		}
		cb = q.onChange
		q.mu.Unlock()
		if cb != nil {
			cb()
		}
	}
}

// Cancel stops a queued or running job without stalling later queued jobs.
func (q *renderQueue) Cancel(id string) bool {
	q.mu.Lock()
	var cancel context.CancelFunc
	changed := false
	for _, j := range q.jobs {
		if j.ID != id {
			continue
		}
		switch j.Status {
		case renderJobQueued:
			j.Status = renderJobCanceled
			j.FinishedAt = time.Now()
			changed = true
		case renderJobRunning:
			cancel = j.cancel
			changed = true
		}
		break
	}
	cb := q.onChange
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if changed && cb != nil {
		cb()
	}
	return changed
}

// ClearFinished removes done, failed, and canceled jobs from the list.
func (q *renderQueue) ClearFinished() int {
	q.mu.Lock()
	kept := q.jobs[:0]
	removed := 0
	for _, j := range q.jobs {
		if j.Status == renderJobQueued || j.Status == renderJobRunning {
			kept = append(kept, j)
		} else {
			removed++
		}
	}
	q.jobs = kept
	cb := q.onChange
	q.mu.Unlock()
	if removed > 0 && cb != nil {
		cb()
	}
	return removed
}

// Snapshot returns a value copy of all jobs for UI / IPC inspection.
func (q *renderQueue) Snapshot() []RenderQueueJob {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]RenderQueueJob, len(q.jobs))
	for i, j := range q.jobs {
		cp := *j
		cp.run = nil
		cp.cancel = nil
		out[i] = cp
	}
	return out
}

func (q *renderQueue) ActiveCount() int {
	if q == nil {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, j := range q.jobs {
		if j.Status == renderJobQueued || j.Status == renderJobRunning {
			n++
		}
	}
	return n
}

func (q *renderQueue) CancelAll() {
	if q == nil {
		return
	}
	for _, j := range q.Snapshot() {
		if j.Status == renderJobQueued || j.Status == renderJobRunning {
			q.Cancel(j.ID)
		}
	}
}
