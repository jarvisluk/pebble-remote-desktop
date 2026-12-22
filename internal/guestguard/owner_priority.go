package guestguard

import (
	"sync"
	"time"
)

// DefaultPreemptDuration is the default duration remote input is suspended
// after any local physical HID event.
const DefaultPreemptDuration = 1500 * time.Millisecond

// OwnerPriorityConfig configures an OwnerPriorityGuard.
type OwnerPriorityConfig struct {
	PreemptDuration    time.Duration
	Clock              func() time.Time
	OnReleaseModifiers func()
}

// OwnerPriorityGuard enforces physical owner input preemption, host pause/blackout
// toggles, emergency kill switch state, and immediate modifier-key release.
type OwnerPriorityGuard struct {
	mu                 sync.Mutex
	preemptDuration    time.Duration
	clock              func() time.Time
	onReleaseModifiers func()

	preemptUntil   time.Time
	pausedInput    bool
	screenBlackout bool
	killed         bool
}

// NewOwnerPriorityGuard constructs an OwnerPriorityGuard with sensible defaults.
func NewOwnerPriorityGuard(cfg OwnerPriorityConfig) *OwnerPriorityGuard {
	dur := cfg.PreemptDuration
	if dur <= 0 {
		dur = DefaultPreemptDuration
	}
	clk := cfg.Clock
	if clk == nil {
		clk = time.Now
	}
	return &OwnerPriorityGuard{
		preemptDuration:    dur,
		clock:              clk,
		onReleaseModifiers: cfg.OnReleaseModifiers,
	}
}

// OnLocalPhysicalInput suspends remote guest input for PreemptDuration and
// immediately invokes onReleaseModifiers to prevent stuck modifier keys.
func (o *OwnerPriorityGuard) OnLocalPhysicalInput() {
	o.mu.Lock()
	o.preemptUntil = o.clock().Add(o.preemptDuration)
	cb := o.onReleaseModifiers
	o.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// AllowRemoteInput reports whether remote guest input is currently permitted.
// Rejected events are dropped immediately and never buffered for replay.
func (o *OwnerPriorityGuard) AllowRemoteInput() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.killed || o.pausedInput {
		return false
	}
	if !o.preemptUntil.IsZero() && o.clock().Before(o.preemptUntil) {
		return false
	}
	return true
}

// IsPreempted reports whether remote input is currently suspended due to a
// recent local physical HID event.
func (o *OwnerPriorityGuard) IsPreempted() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return !o.preemptUntil.IsZero() && o.clock().Before(o.preemptUntil)
}

// RemainingPreempt returns the remaining local-owner preemption window.
func (o *OwnerPriorityGuard) RemainingPreempt() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.preemptUntil.IsZero() {
		return 0
	}
	rem := o.preemptUntil.Sub(o.clock())
	if rem < 0 {
		return 0
	}
	return rem
}

// SetPausedInput toggles manual host pausing of remote input.
// When transitioning to paused, onReleaseModifiers is triggered immediately.
func (o *OwnerPriorityGuard) SetPausedInput(paused bool) {
	o.mu.Lock()
	wasPaused := o.pausedInput
	o.pausedInput = paused
	cb := o.onReleaseModifiers
	o.mu.Unlock()

	if paused && !wasPaused && cb != nil {
		cb()
	}
}

// IsPausedInput reports whether remote input is manually paused by the host.
func (o *OwnerPriorityGuard) IsPausedInput() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.pausedInput
}

// SetScreenBlackout toggles host-initiated screen blackout for the guest stream.
func (o *OwnerPriorityGuard) SetScreenBlackout(blackout bool) {
	o.mu.Lock()
	o.screenBlackout = blackout
	o.mu.Unlock()
}

// IsScreenBlackout reports whether screen blackout is currently active.
func (o *OwnerPriorityGuard) IsScreenBlackout() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.screenBlackout
}

// TriggerKillSwitch permanently locks out remote input for the current session
// and immediately invokes onReleaseModifiers.
func (o *OwnerPriorityGuard) TriggerKillSwitch() {
	o.mu.Lock()
	o.killed = true
	o.pausedInput = true
	cb := o.onReleaseModifiers
	o.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// IsKilled reports whether the emergency kill switch has been triggered.
func (o *OwnerPriorityGuard) IsKilled() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.killed
}

// ResetKillSwitch clears the kill switch, pause, and preemption state for a new session.
func (o *OwnerPriorityGuard) ResetKillSwitch() {
	o.mu.Lock()
	o.killed = false
	o.pausedInput = false
	o.preemptUntil = time.Time{}
	o.mu.Unlock()
}
