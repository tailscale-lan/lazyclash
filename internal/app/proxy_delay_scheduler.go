package app

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

const ProxyDelayConcurrency = 10

const (
	maxProxyDelayTargets     = 8192
	maxProxyDelayRuns        = 128
	proxyDelayInteractiveRun = 16
	proxyDelayHighBurst      = 3
)

type ProxyDelayRunID uint64

type ProxyDelayState string

const (
	ProxyDelayQueued    ProxyDelayState = "queued"
	ProxyDelayRunning   ProxyDelayState = "running"
	ProxyDelaySuccess   ProxyDelayState = "success"
	ProxyDelayTimeout   ProxyDelayState = "timeout"
	ProxyDelayFailed    ProxyDelayState = "failed"
	ProxyDelayError     ProxyDelayState = "error"
	ProxyDelayCancelled ProxyDelayState = "cancelled"
)

type ProxyDelayTargetUpdate struct {
	Target ProxyDelayTarget
	State  ProxyDelayState
	Result controller.ProxyDelay
	Err    error
}

type ProxyDelayRunUpdate struct {
	ID        ProxyDelayRunID
	Total     int
	Completed int
	Done      bool
	Cancelled bool
	Err       error
	Targets   []ProxyDelayTargetUpdate
}

type proxyDelayRun struct {
	update      ProxyDelayRunUpdate
	source      ProxyDelaySource
	pending     map[ProxyDelayKey]ProxyDelayTarget
	positions   map[ProxyDelayKey]int
	interactive bool
}

type proxyDelayJob struct {
	scheduler   *ProxyDelayScheduler
	key         ProxyDelayKey
	target      ProxyDelayTarget
	waiters     map[ProxyDelayRunID]struct{}
	interactive int
	position    *list.Element
}

type proxyDelayJobContextKey struct{}

// ProxyDelayScheduler limits outbound test requests for one application
// session. Every field except the immutable context, executor and channels is
// owned by mu. Workers do not wait for the UI to receive their results.
type ProxyDelayScheduler struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	execute func(context.Context, ProxyDelayTarget) (controller.ProxyDelay, error)
	done    chan struct{}
	wake    chan struct{}
	limit   int
	closed  bool

	next       ProxyDelayRunID
	retained   int
	runs       map[ProxyDelayRunID]*proxyDelayRun
	changed    []*proxyDelayRun
	jobs       map[ProxyDelayKey]*proxyDelayJob
	running    map[ProxyDelayKey]*proxyDelayJob
	high       list.List
	normal     list.List
	highStreak int
}

func NewProxyDelayScheduler(ctx context.Context, execute func(context.Context, ProxyDelayTarget) (controller.ProxyDelay, error)) *ProxyDelayScheduler {
	return newProxyDelayScheduler(ctx, ProxyDelayConcurrency, execute)
}

func newProxyDelayScheduler(ctx context.Context, limit int, execute func(context.Context, ProxyDelayTarget) (controller.ProxyDelay, error)) *ProxyDelayScheduler {
	ctx, cancel := context.WithCancel(ctx)
	s := &ProxyDelayScheduler{
		ctx: ctx, cancel: cancel, execute: execute, limit: limit,
		done: make(chan struct{}), wake: make(chan struct{}, 1),
		runs: make(map[ProxyDelayRunID]*proxyDelayRun), jobs: make(map[ProxyDelayKey]*proxyDelayJob),
		running: make(map[ProxyDelayKey]*proxyDelayJob),
	}
	context.AfterFunc(ctx, s.Close)
	return s
}

// Start admits a batch atomically. A run counts each target key once, and a
// target already queued or running can be shared by several runs.
func (s *ProxyDelayScheduler) Start(targets []ProxyDelayTarget, interactive bool) (ProxyDelayRunID, error) {
	if len(targets) == 0 {
		return 0, diag.New("diagnostic.proxyDelay.empty", "There are no testable proxies.")
	}
	targetLimit, runLimit := maxProxyDelayTargets, maxProxyDelayRuns
	if !interactive {
		// Keep room for explicit single-node requests even when bulk fills up.
		targetLimit -= proxyDelayInteractiveRun
		runLimit -= proxyDelayInteractiveRun
	}
	capacity := min(len(targets), targetLimit)
	keys := make([]ProxyDelayKey, 0, capacity)
	pending := make(map[ProxyDelayKey]ProxyDelayTarget, capacity)
	source := targets[0].Key().Source
	for _, target := range targets {
		key := target.Key()
		if key.Source != source {
			return 0, proxyDelayCoreChanged()
		}
		if _, exists := pending[key]; !exists {
			if len(keys) == targetLimit {
				return 0, diag.New("diagnostic.proxyDelay.oversized", "This group has too many proxies for one latency test.")
			}
			keys = append(keys, key)
			pending[key] = target
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return 0, diag.New("diagnostic.proxyDelay.closed", "The latency test session has ended.")
	}
	if len(s.runs) >= runLimit || s.retained+len(keys) > targetLimit {
		return 0, diag.New("diagnostic.proxyDelay.capacity", "Too many proxy tests are queued. Wait or cancel a test.")
	}
	s.next++
	id := s.next
	submittedAt := time.Now()
	run := &proxyDelayRun{update: ProxyDelayRunUpdate{ID: id, Total: len(keys)}, source: source, pending: pending, interactive: interactive}
	s.runs[id] = run
	s.retained += len(keys)
	for _, key := range keys {
		target := pending[key]
		target.submittedAt = submittedAt
		pending[key] = target
		job := s.jobs[key]
		isNew := job == nil
		if isNew {
			job = &proxyDelayJob{scheduler: s, key: key, target: target, waiters: make(map[ProxyDelayRunID]struct{})}
			s.jobs[key] = job
		}
		job.waiters[id] = struct{}{}
		if interactive {
			s.adjustPriority(job, 1)
		}
		if isNew && s.running[key] == nil {
			job.position = s.queue(job.interactive > 0).PushBack(job)
		}
		state := ProxyDelayQueued
		if s.running[key] == job {
			state = ProxyDelayRunning
		}
		s.record(run, key, state, controller.ProxyDelay{}, nil)
	}
	s.dispatch()
	return id, nil
}

func (s *ProxyDelayScheduler) queue(interactive bool) *list.List {
	if interactive {
		return &s.high
	}
	return &s.normal
}

func (s *ProxyDelayScheduler) adjustPriority(job *proxyDelayJob, delta int) {
	previous := job.interactive > 0
	job.interactive += delta
	interactive := job.interactive > 0
	if job.position != nil && interactive != previous {
		s.queue(previous).Remove(job.position)
		job.position = s.queue(interactive).PushBack(job)
	}
}

func (s *ProxyDelayScheduler) remove(job *proxyDelayJob) {
	delete(s.jobs, job.key)
	if job.position != nil {
		s.queue(job.interactive > 0).Remove(job.position)
		job.position = nil
	}
}

// Cancel detaches this run alone. An issued request keeps its execution slot
// until it returns, since aborting the HTTP response can leave the core probing.
func (s *ProxyDelayScheduler) Cancel(id ProxyDelayRunID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[id]
	if run == nil || run.update.Done {
		return
	}
	run.update.Cancelled = true
	for key := range run.pending {
		job := s.jobs[key]
		delete(job.waiters, id)
		if run.interactive {
			s.adjustPriority(job, -1)
		}
		if len(job.waiters) == 0 {
			s.remove(job)
		}
		s.record(run, key, ProxyDelayCancelled, controller.ProxyDelay{}, nil)
	}
}

// Invalidate detaches targets from obsolete topology. The match function must
// return promptly and may not call back into this scheduler.
func (s *ProxyDelayScheduler) Invalidate(match func(ProxyDelayTarget) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if match(job.target) {
			s.invalidate(job)
		}
	}
}

// A late failure from a retired attempt cannot cancel its replacement.
func (s *ProxyDelayScheduler) abortCurrent(ctx context.Context, err error) {
	failed, _ := ctx.Value(proxyDelayJobContextKey{}).(*proxyDelayJob)
	if failed == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[failed.key] != failed || s.jobs[failed.key] != failed {
		return
	}
	if s.ctx.Err() != nil {
		s.closeLocked()
		return
	}
	for _, run := range s.runs {
		if !run.update.Done && run.source == failed.key.Source {
			run.update.Err = err
		}
	}
	for _, job := range s.jobs {
		if job.key.Source == failed.key.Source {
			s.invalidate(job)
		}
	}
}

func (s *ProxyDelayScheduler) invalidate(job *proxyDelayJob) {
	s.remove(job)
	for id := range job.waiters {
		s.record(s.runs[id], job.key, ProxyDelayCancelled, controller.ProxyDelay{}, nil)
	}
	job.waiters = nil
}

func (s *ProxyDelayScheduler) dispatch() {
	for !s.closed && s.ctx.Err() == nil && len(s.running) < s.limit {
		queue := &s.normal
		if s.high.Len() > 0 && (s.highStreak < proxyDelayHighBurst || queue.Len() == 0) {
			queue = &s.high
		}
		position := queue.Front()
		if position == nil {
			s.highStreak = 0
			return
		}
		if queue == &s.high {
			s.highStreak = min(s.highStreak+1, proxyDelayHighBurst)
		} else {
			s.highStreak = 0
		}
		job := queue.Remove(position).(*proxyDelayJob)
		job.position = nil
		s.running[job.key] = job
		for id := range job.waiters {
			s.record(s.runs[id], job.key, ProxyDelayRunning, controller.ProxyDelay{}, nil)
		}
		go s.run(job)
	}
}

func (s *ProxyDelayScheduler) run(job *proxyDelayJob) {
	var result controller.ProxyDelay
	err := context.Canceled
	s.mu.Lock()
	current := s.jobs[job.key] == job && s.ctx.Err() == nil
	s.mu.Unlock()
	if current {
		ctx := context.WithValue(s.ctx, proxyDelayJobContextKey{}, job)
		result, err = s.execute(ctx, job.target)
	}
	state := ProxyDelayState(result.State)
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, errProxyDelayTargetChanged):
		state = ProxyDelayCancelled
	case err != nil:
		state = ProxyDelayError
	case state != ProxyDelaySuccess && state != ProxyDelayTimeout && state != ProxyDelayFailed:
		state = ProxyDelayError
		err = diag.New("diagnostic.proxyDelay.result", "The latency test returned an invalid result.")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// The parent can cancel the context before the asynchronous Close runs.
	// Detach runs before publishing any result in that interval.
	if s.ctx.Err() != nil {
		s.closeLocked()
	}
	delete(s.running, job.key)
	if current := s.jobs[job.key]; current == job {
		delete(s.jobs, job.key)
		for id := range job.waiters {
			s.record(s.runs[id], job.key, state, result, err)
		}
	} else if current != nil {
		// A replacement for a retired job only becomes runnable after the old
		// request for the same key exits.
		current.position = s.queue(current.interactive > 0).PushBack(current)
	}
	s.dispatch()
	if s.closed && len(s.running) == 0 {
		close(s.done)
	}
}

// Recheck interest after preparation, just before issuing a probe. Once sent,
// the probe keeps its slot even if all of its subscribers cancel.
func proxyDelayRequestAllowed(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	job, _ := ctx.Value(proxyDelayJobContextKey{}).(*proxyDelayJob)
	if job == nil {
		return nil
	}
	s := job.scheduler
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs[job.key] != job {
		return context.Canceled
	}
	return nil
}

func (s *ProxyDelayScheduler) record(run *proxyDelayRun, key ProxyDelayKey, state ProxyDelayState, result controller.ProxyDelay, err error) {
	target := run.pending[key]
	if run.positions == nil {
		run.positions = make(map[ProxyDelayKey]int)
		s.changed = append(s.changed, run)
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	update := ProxyDelayTargetUpdate{Target: target, State: state, Result: result, Err: err}
	if position, exists := run.positions[key]; exists {
		run.update.Targets[position] = update
	} else {
		run.positions[key] = len(run.update.Targets)
		run.update.Targets = append(run.update.Targets, update)
	}
	if state != ProxyDelayQueued && state != ProxyDelayRunning {
		delete(run.pending, key)
		run.update.Completed++
		run.update.Done = len(run.pending) == 0
	}
}

// Wake signals that Updates can be drained by one consumer.
func (s *ProxyDelayScheduler) Wake() <-chan struct{} { return s.wake }

// Updates drains changes, keeping only the latest target state per run since
// the last drain. Run counters are cumulative. Returned slices belong to the
// caller and may be read without holding the scheduler lock.
func (s *ProxyDelayScheduler) Updates() []ProxyDelayRunUpdate {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.wake:
	default:
	}
	updates := make([]ProxyDelayRunUpdate, 0, len(s.changed))
	for _, run := range s.changed {
		updates = append(updates, run.update)
		if run.update.Done {
			delete(s.runs, run.update.ID)
			s.retained -= run.update.Total
		}
		run.positions, run.update.Targets = nil, nil
	}
	clear(s.changed)
	s.changed = s.changed[:0]
	return updates
}

// Close stops admission, detaches every run and cancels its HTTP requests.
func (s *ProxyDelayScheduler) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
}

func (s *ProxyDelayScheduler) closeLocked() {
	if s.closed {
		return
	}
	s.closed = true
	s.cancel()
	for _, run := range s.runs {
		if !run.update.Done {
			run.update.Cancelled = true
		}
	}
	for _, job := range s.jobs {
		s.invalidate(job)
	}
	close(s.wake)
	if len(s.running) == 0 {
		close(s.done)
	}
}

// Wait joins all issued requests. Call it after Close or session cancellation.
func (s *ProxyDelayScheduler) Wait() { <-s.done }
