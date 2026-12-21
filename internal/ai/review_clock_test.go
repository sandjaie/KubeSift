/*
Purpose: Check time spent reading diagnostic text.
Used by: Sift investigation regression tests.
Responsibilities: Verify bounded review and active work on a virtual clock.
Important: No provider or real credentials are involved.
*/
package ai

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestSiftFindingReviewClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, c, stop := newReviewClock(t.Context(), 2*time.Minute)
		defer stop()
		time.Sleep(time.Minute)
		if !c.pause() {
			t.Fatal("review refused")
		}
		time.Sleep(2 * time.Minute)
		if ctx.Err() != nil || !c.resume() {
			t.Fatal("review consumed work time")
		}
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		if context.Cause(ctx) != context.DeadlineExceeded {
			t.Fatal("work budget reset")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, c, stop := newReviewClock(t.Context(), 2*time.Minute)
		defer stop()
		c.pause()
		time.Sleep(4 * time.Minute)
		if !c.resume() || !c.pause() {
			t.Fatal("second review refused")
		}
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		if context.Cause(ctx) != excerptExpired {
			t.Fatal("expected separate cumulative review limit")
		}
	})
}
