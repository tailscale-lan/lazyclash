package app

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func delaySchedulerTarget(node string) ProxyDelayTarget {
	return ProxyDelayTarget{Name: node, key: ProxyDelayKey{Name: node}}
}

func startDelaySchedulerRun(t *testing.T, scheduler *ProxyDelayScheduler, interactive bool, targets ...ProxyDelayTarget) ProxyDelayRunID {
	t.Helper()
	id, err := scheduler.Start(targets, interactive)
	testutil.NoError(t, err)
	return id
}

type delaySchedulerRequest struct {
	ctx    context.Context
	target ProxyDelayTarget
	finish chan struct{}
}

func blockingDelayScheduler(t *testing.T, limit int) (*ProxyDelayScheduler, <-chan delaySchedulerRequest) {
	t.Helper()
	started := make(chan delaySchedulerRequest, limit)
	scheduler := newProxyDelayScheduler(t.Context(), limit, func(ctx context.Context, target ProxyDelayTarget) (controller.ProxyDelay, error) {
		request := delaySchedulerRequest{ctx: ctx, target: target, finish: make(chan struct{})}
		started <- request
		select {
		case <-request.finish:
			return controller.ProxyDelay{State: "success", Delay: 42}, nil
		case <-ctx.Done():
			return controller.ProxyDelay{}, ctx.Err()
		}
	})
	t.Cleanup(func() { scheduler.Close(); scheduler.Wait() })
	return scheduler, started
}

func nextDelaySchedulerRequest(t *testing.T, started <-chan delaySchedulerRequest, node string) delaySchedulerRequest {
	t.Helper()
	synctest.Wait()
	select {
	case request := <-started:
		if request.target.Name != node {
			t.Fatalf("started %q, want %q", request.target.Name, node)
		}
		return request
	default:
		t.Fatalf("expected %q to start", node)
		return delaySchedulerRequest{}
	}
}

func delaySchedulerUpdate(t *testing.T, updates []ProxyDelayRunUpdate, id ProxyDelayRunID) ProxyDelayRunUpdate {
	t.Helper()
	for _, update := range updates {
		if update.ID == id {
			return update
		}
	}
	t.Fatalf("no update for run %v in %+v", id, updates)
	return ProxyDelayRunUpdate{}
}

func TestProxyDelaySchedulerSharesJobsAndKeepsSubscriberCancellationIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		first := delaySchedulerTarget("first")
		batch := startDelaySchedulerRun(t, scheduler, false, first, first, delaySchedulerTarget("cancelled"))
		active := nextDelaySchedulerRequest(t, started, "first")
		other := first
		other.Group = "other group"
		single := startDelaySchedulerRun(t, scheduler, true, other)
		scheduler.Cancel(batch)
		updates := scheduler.Updates()
		cancelled := delaySchedulerUpdate(t, updates, batch)
		if !cancelled.Done || !cancelled.Cancelled || cancelled.Total != 2 || cancelled.Completed != 2 {
			t.Fatalf("cancelled batch: %+v", cancelled)
		}
		attached := delaySchedulerUpdate(t, updates, single)
		if len(attached.Targets) != 1 || attached.Targets[0].State != ProxyDelayRunning {
			t.Fatalf("shared job: %+v", attached)
		}
		close(active.finish)
		synctest.Wait()
		select {
		case request := <-started:
			t.Fatalf("unexpected request: %q", request.target.Name)
		default:
		}
		result := delaySchedulerUpdate(t, scheduler.Updates(), single)
		if !result.Done || result.Completed != 1 || len(result.Targets) != 1 || result.Targets[0].Target.Group != other.Group || result.Targets[0].Result.Delay != 42 {
			t.Fatalf("shared job result: %+v", result)
		}
	})
}

func TestProxyDelaySchedulerRetiredAttemptKeepsSlotAndDiscardsOldReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		target := delaySchedulerTarget("same")
		old := startDelaySchedulerRun(t, scheduler, false, target)
		first := nextDelaySchedulerRequest(t, started, "same")
		scheduler.Cancel(old)
		fresh := startDelaySchedulerRun(t, scheduler, true, target)
		synctest.Wait()
		if first.ctx.Err() != nil || len(started) != 0 {
			t.Fatal("retired request lost its slot before returning")
		}
		update := delaySchedulerUpdate(t, scheduler.Updates(), fresh)
		if len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayQueued {
			t.Fatalf("replacement was not queued: %+v", update)
		}
		scheduler.abortCurrent(first.ctx, errors.New("old request failed"))
		close(first.finish)
		second := nextDelaySchedulerRequest(t, started, "same")
		synctest.Wait()
		update = delaySchedulerUpdate(t, scheduler.Updates(), fresh)
		if update.Done || update.Completed != 0 || len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayRunning {
			t.Fatalf("late reply changed the replacement: %+v", update)
		}
		close(second.finish)
		synctest.Wait()
		if update = delaySchedulerUpdate(t, scheduler.Updates(), fresh); !update.Done || update.Targets[0].State != ProxyDelaySuccess {
			t.Fatalf("replacement did not succeed: %+v", update)
		}
	})
}

func TestProxyDelaySchedulerSeparatesTargetsWithDifferentKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		first := delaySchedulerTarget("same")
		second := first
		first.key.Provider = "first source"
		second.key.Provider = "second source"
		third := first
		third.key.URL = "https://example.test/probe"
		fourth := first
		fourth.key.Timeout = 7 * time.Second
		targets := []ProxyDelayTarget{first, second, third, fourth}
		run := startDelaySchedulerRun(t, scheduler, false, targets...)
		for _, target := range targets {
			request := nextDelaySchedulerRequest(t, started, "same")
			if request.target.Key() != target.Key() {
				t.Fatalf("started %v, want %v", request.target.Key(), target.Key())
			}
			close(request.finish)
		}
		synctest.Wait()
		update := delaySchedulerUpdate(t, scheduler.Updates(), run)
		if !update.Done || update.Total != len(targets) || update.Completed != len(targets) || len(update.Targets) != len(targets) {
			t.Fatalf("distinct sources or settings were merged: %+v", update)
		}
	})
}

func TestProxyDelaySchedulerPromotesInteractiveWorkAndGivesBatchATurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		startDelaySchedulerRun(t, scheduler, false, delaySchedulerTarget("first"), delaySchedulerTarget("bulk"), delaySchedulerTarget("promoted"))
		first := nextDelaySchedulerRequest(t, started, "first")
		startDelaySchedulerRun(t, scheduler, true, delaySchedulerTarget("promoted"))
		for _, name := range []string{"high2", "high3", "high4"} {
			startDelaySchedulerRun(t, scheduler, true, delaySchedulerTarget(name))
		}
		close(first.finish)
		for _, name := range []string{"promoted", "high2", "high3", "bulk", "high4"} {
			request := nextDelaySchedulerRequest(t, started, name)
			close(request.finish)
		}
	})
}

func TestProxyDelaySchedulerInvalidatesTargetsAndAbortsRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		old := delaySchedulerTarget("old")
		retired := startDelaySchedulerRun(t, scheduler, true, old)
		first := nextDelaySchedulerRequest(t, started, "old")
		work := startDelaySchedulerRun(t, scheduler, false, delaySchedulerTarget("other"))
		scheduler.Invalidate(func(target ProxyDelayTarget) bool { return target.Name == "old" })
		invalidated := delaySchedulerUpdate(t, scheduler.Updates(), retired)
		if !invalidated.Done || invalidated.Targets[0].State != ProxyDelayCancelled || first.ctx.Err() != nil {
			t.Fatalf("invalidated request: %+v, context: %v", invalidated, first.ctx.Err())
		}
		close(first.finish)
		second := nextDelaySchedulerRequest(t, started, "other")
		controllerErr := errors.New("controller unavailable")
		scheduler.abortCurrent(second.ctx, controllerErr)
		aborted := delaySchedulerUpdate(t, scheduler.Updates(), work)
		if !aborted.Done || aborted.Cancelled || !errors.Is(aborted.Err, controllerErr) || len(aborted.Targets) != 1 || aborted.Targets[0].State != ProxyDelayCancelled {
			t.Fatalf("controller error not delivered as a batch failure: %+v", aborted)
		}
		scheduler.Close()
		scheduler.Wait()
		if !errors.Is(second.ctx.Err(), context.Canceled) {
			t.Fatal("closing the session did not stop the outstanding request")
		}
	})
}

func TestProxyDelaySchedulerDoesNotAbortAnotherConfiguration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 2)
		old := delaySchedulerTarget("previous")
		old.key.Source.Generation = "old"
		newTarget := delaySchedulerTarget("fresh")
		newTarget.key.Source.Generation = "new"
		previous := startDelaySchedulerRun(t, scheduler, false, old)
		first := nextDelaySchedulerRequest(t, started, "previous")
		fresh := startDelaySchedulerRun(t, scheduler, false, newTarget)
		second := nextDelaySchedulerRequest(t, started, "fresh")
		controllerErr := errors.New("previous controller unavailable")
		scheduler.abortCurrent(first.ctx, controllerErr)
		updates := scheduler.Updates()
		if update := delaySchedulerUpdate(t, updates, previous); !update.Done || !errors.Is(update.Err, controllerErr) {
			t.Fatalf("previous generation did not abort: %+v", update)
		}
		if update := delaySchedulerUpdate(t, updates, fresh); update.Done || update.Err != nil {
			t.Fatalf("fresh generation aborted: %+v", update)
		}
		close(second.finish)
		synctest.Wait()
		if update := delaySchedulerUpdate(t, scheduler.Updates(), fresh); !update.Done || update.Targets[0].State != ProxyDelaySuccess {
			t.Fatalf("fresh generation did not finish: %+v", update)
		}
	})
}

func TestProxyDelaySchedulerTreatsChangedTargetAsCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := NewProxyDelayScheduler(t.Context(), func(ctx context.Context, target ProxyDelayTarget) (controller.ProxyDelay, error) {
			if target.Name == "changed" {
				return controller.ProxyDelay{}, errProxyDelayTargetChanged
			}
			return controller.ProxyDelay{State: "success", Delay: 40}, nil
		})
		defer func() { scheduler.Close(); scheduler.Wait() }()
		run := startDelaySchedulerRun(t, scheduler, false, delaySchedulerTarget("changed"), delaySchedulerTarget("usable"))
		synctest.Wait()
		update := delaySchedulerUpdate(t, scheduler.Updates(), run)
		if !update.Done || update.Err != nil || update.Completed != 2 || update.Targets[0].State != ProxyDelayCancelled || update.Targets[1].State != ProxyDelaySuccess {
			t.Fatalf("changed target affected the group: %+v", update)
		}
	})
}

func TestProxyDelaySchedulerBoundAndLargeOverlappingRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var running, peak, calls atomic.Int32
		scheduler := NewProxyDelayScheduler(t.Context(), func(ctx context.Context, target ProxyDelayTarget) (controller.ProxyDelay, error) {
			calls.Add(1)
			n := running.Add(1)
			for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
			}
			defer running.Add(-1)
			time.Sleep(time.Second)
			return controller.ProxyDelay{State: "success", Delay: 25}, ctx.Err()
		})
		defer func() { scheduler.Close(); scheduler.Wait() }()
		var all []ProxyDelayTarget
		for i := range 500 {
			all = append(all, delaySchedulerTarget(fmt.Sprint(i)))
		}
		first := startDelaySchedulerRun(t, scheduler, false, all[:400]...)
		second := startDelaySchedulerRun(t, scheduler, false, all[100:]...)
		waiting := map[ProxyDelayRunID]bool{first: true, second: true}
		for len(waiting) > 0 {
			<-scheduler.Wake()
			for _, update := range scheduler.Updates() {
				if update.Done {
					if update.Completed != 400 || update.Total != 400 {
						t.Fatalf("unexpected progress: %+v", update)
					}
					delete(waiting, update.ID)
				}
			}
		}
		if peak.Load() != ProxyDelayConcurrency || calls.Load() != 500 || running.Load() != 0 {
			t.Fatalf("peak=%d calls=%d active=%d", peak.Load(), calls.Load(), running.Load())
		}
	})
}

func TestProxyDelaySchedulerQueueDoesNotSpendExecutionTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		deadlines := make(chan time.Duration, 1)
		scheduler := newProxyDelayScheduler(t.Context(), 1, func(ctx context.Context, target ProxyDelayTarget) (controller.ProxyDelay, error) {
			if target.Name == "hold" {
				select {
				case <-hold:
					return controller.ProxyDelay{State: "success"}, nil
				case <-ctx.Done():
					return controller.ProxyDelay{}, ctx.Err()
				}
			}
			probe, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			deadline, _ := probe.Deadline()
			deadlines <- time.Until(deadline)
			<-probe.Done()
			return controller.ProxyDelay{State: "timeout"}, nil
		})
		defer func() { scheduler.Close(); scheduler.Wait() }()
		startDelaySchedulerRun(t, scheduler, false, delaySchedulerTarget("hold"))
		run := startDelaySchedulerRun(t, scheduler, true, delaySchedulerTarget("late"))
		time.Sleep(12 * time.Second)
		update := delaySchedulerUpdate(t, scheduler.Updates(), run)
		if update.Done || len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayQueued {
			t.Fatalf("long queue wait ended execution: %+v", update)
		}
		close(hold)
		if remaining := <-deadlines; remaining != 5*time.Second {
			t.Fatalf("execution received %v, want 5s", remaining)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		update = delaySchedulerUpdate(t, scheduler.Updates(), run)
		if !update.Done || len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayTimeout {
			t.Fatalf("execution timeout: %+v", update)
		}
	})
}

func TestProxyDelaySchedulerClosesOnSessionCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		started := make(chan struct{})
		scheduler := NewProxyDelayScheduler(ctx, func(ctx context.Context, _ ProxyDelayTarget) (controller.ProxyDelay, error) {
			close(started)
			<-ctx.Done()
			return controller.ProxyDelay{}, ctx.Err()
		})
		run := startDelaySchedulerRun(t, scheduler, true, delaySchedulerTarget("pending"))
		<-started
		cancel()
		scheduler.Wait()
		update := delaySchedulerUpdate(t, scheduler.Updates(), run)
		if !update.Done || len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayCancelled {
			t.Fatalf("final state after closing: %+v", update)
		}
		if _, ok := <-scheduler.Wake(); ok {
			t.Fatal("wakeup channel remains open")
		}
		if _, err := scheduler.Start([]ProxyDelayTarget{delaySchedulerTarget("late")}, true); err == nil {
			t.Fatal("session admitted work after cancellation")
		}
	})
}

func TestProxyDelaySchedulerDoesNotPublishAfterSessionCancellation(t *testing.T) {
	for _, outcome := range []string{"success", "shared error"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				started := make(chan struct{})
				var scheduler *ProxyDelayScheduler
				scheduler = NewProxyDelayScheduler(t.Context(), func(ctx context.Context, _ ProxyDelayTarget) (controller.ProxyDelay, error) {
					close(started)
					<-ctx.Done()
					if outcome == "shared error" {
						err := fmt.Errorf("prepare controller: %w", ctx.Err())
						scheduler.abortCurrent(ctx, err)
						return controller.ProxyDelay{}, err
					}
					return controller.ProxyDelay{State: "success", Delay: 42}, nil
				})
				// Deliver cancellation to the worker before the asynchronous Close runs.
				scheduler.ctx = ctx
				run := startDelaySchedulerRun(t, scheduler, true, delaySchedulerTarget("pending"))
				<-started
				cancel()
				synctest.Wait()
				scheduler.Close()
				scheduler.Wait()
				update := delaySchedulerUpdate(t, scheduler.Updates(), run)
				if !update.Cancelled || !update.Done || update.Err != nil || len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayCancelled {
					t.Fatalf("late %s escaped cancellation: %+v", outcome, update)
				}
			})
		})
	}
}

func TestProxyDelaySchedulerRejectsOversizedBatchBeforeAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		var oversized []ProxyDelayTarget
		for i := range maxProxyDelayTargets + 1 {
			oversized = append(oversized, delaySchedulerTarget(fmt.Sprint(i)))
		}
		if id, err := scheduler.Start(oversized, false); id != 0 || err == nil {
			t.Fatalf("oversized admission returned ID %d, err %v", id, err)
		}
		synctest.Wait()
		if len(started) != 0 || len(scheduler.Updates()) != 0 {
			t.Fatal("oversized admission accepted partial work")
		}
	})
}

func TestProxyDelaySchedulerKeepsAdmissionRoomForAnInteractiveNode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler, started := blockingDelayScheduler(t, 1)
		batch := make([]ProxyDelayTarget, maxProxyDelayTargets-proxyDelayInteractiveRun)
		for i := range batch {
			batch[i] = delaySchedulerTarget(fmt.Sprint(i))
		}
		if _, err := scheduler.Start(batch, false); err != nil {
			t.Fatal(err)
		}
		first := <-started
		if _, err := scheduler.Start([]ProxyDelayTarget{delaySchedulerTarget("extra batch")}, false); err == nil {
			t.Fatal("bulk submission took the reserved admission capacity")
		}
		if _, err := scheduler.Start([]ProxyDelayTarget{batch[len(batch)-1]}, true); err != nil {
			t.Fatalf("full bulk queue prevented promotion: %v", err)
		}
		close(first.finish)
		if promoted := <-started; promoted.target.Key() != batch[len(batch)-1].Key() {
			t.Fatalf("dispatched %q in place of promoted target", promoted.target.Name)
		}
	})
}
