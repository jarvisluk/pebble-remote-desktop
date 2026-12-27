package guestguard

import (
	"sync/atomic"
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
	preemptDuration    time.Duration
	clock              func() time.Time
	onReleaseModifiers func()

	preemptUntil   atomic.Pointer[time.Time]
	pausedInput    atomic.Bool
	screenBlackout atomic.Bool
	killed         atomic.Bool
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
	until := o.clock().Add(o.preemptDuration)
	o.preemptUntil.Store(&until)

	if o.onReleaseModifiers != nil {
		o.onReleaseModifiers()
	}
}

// AllowRemoteInput reports whether remote guest input is currently permitted.
// Rejected events are dropped immediately and never buffered for replay.
func (o *OwnerPriorityGuard) AllowRemoteInput() bool {
	if o.killed.Load() || o.pausedInput.Load() {
		return false
	}
	if until := o.preemptUntil.Load(); until != nil && o.clock().Before(*until) {
		return false
	}
	return true
}

// IsPreempted reports whether remote input is currently suspended due to a
// recent local physical HID event.
func (o *OwnerPriorityGuard) IsPreempted() bool {
	until := o.preemptUntil.Load()
	return until != nil && o.clock().Before(*until)
}

// RemainingPreempt returns the remaining local-owner preemption window.
func (o *OwnerPriorityGuard) RemainingPreempt() time.Duration {
	until := o.preemptUntil.Load()
	if until == nil {
		return 0
	}
	rem := until.Sub(o.clock())
	if rem < 0 {
		return 0
	}
	return rem
}

// SetPausedInput toggles manual host pausing of remote input.
// When transitioning to paused, onReleaseModifiers is triggered immediately.
func (o *OwnerPriorityGuard) SetPausedInput(paused bool) {
	wasPaused := o.pausedInput.Swap(paused)
	if paused && !wasPaused && o.onReleaseModifiers != nil {
		o.onReleaseModifiers()
	}
}

// IsPausedInput reports whether remote input is manually paused by the host.
func (o *OwnerPriorityGuard) IsPausedInput() bool {
	return o.pausedInput.Load()
}

// SetScreenBlackout toggles host-initiated screen blackout for the guest stream.
func (o *OwnerPriorityGuard) SetScreenBlackout(blackout bool) {
	o.screenBlackout.Store(blackout)
}

// IsScreenBlackout reports whether screen blackout is currently active.
func (o *OwnerPriorityGuard) IsScreenBlackout() bool {
	return o.screenBlackout.Load()
}

// TriggerKillSwitch permanently locks out remote input for the current session
// and immediately invokes onReleaseModifiers.
func (o *OwnerPriorityGuard) TriggerKillSwitch() {
	o.killed.Store(true)
	o.pausedInput.Store(true)
	if o.onReleaseModifiers != nil {
		o.onReleaseModifiers()
	}
}

// IsKilled reports whether the emergency kill switch has been triggered.
func (o *OwnerPriorityGuard) IsKilled() bool {
	return o.killed.Load()
}

// ResetKillSwitch clears the kill switch, pause, and preemption state for a new session.
func (o *OwnerPriorityGuard) ResetKillSwitch() {
	o.killed.Store(false)
	o.pausedInput.Store(false)
	o.preemptUntil.Store(nil)
}
