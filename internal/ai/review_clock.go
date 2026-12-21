/*
Purpose: Give diagnostic review its own bounded time allowance.
Used by: Live investigations that may request excerpts.
Responsibilities: Keep one active timer and preserve elapsed work across decisions.
Important: The conversation lock serializes transitions and Stop. Timer callbacks only cancel.
*/
package ai

import (
	"context"
	"errors"
	"time"
)

var excerptExpired = errors.New("Diagnostic review expired. No text from this pending request was shared.")

// Disconnection and Stop cancel both timers. Run references expire at the hard limit.
type reviewClock struct {
	timer        *time.Timer
	cancel       context.CancelCauseFunc
	deadline     time.Time
	work, review time.Duration
}

func newReviewClock(parent context.Context, work time.Duration) (context.Context, *reviewClock, context.CancelFunc) {
	const review = 5 * time.Minute
	hard, stop := context.WithTimeout(parent, work+review)
	ctx, cancel := context.WithCancelCause(hard)
	c := &reviewClock{cancel: cancel, review: review}
	c.arm(work, context.DeadlineExceeded)
	return ctx, c, func() {
		c.timer.Stop()
		cancel(context.Canceled)
		stop()
	}
}

func (c *reviewClock) arm(d time.Duration, cause error) {
	c.deadline = time.Now().Add(d)
	c.timer = time.AfterFunc(d, func() { c.cancel(cause) })
}
func (c *reviewClock) pause() bool {
	left := time.Until(c.deadline)
	if left <= 0 || !c.timer.Stop() {
		return false
	}
	c.work = left
	c.arm(c.review, excerptExpired)
	return true
}
func (c *reviewClock) resume() bool {
	left := time.Until(c.deadline)
	if left <= 0 || !c.timer.Stop() {
		return false
	}
	c.review = left
	c.arm(c.work, context.DeadlineExceeded)
	return true
}
