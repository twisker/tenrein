// Package state defines the unified instance state machine (PRD §9) and the
// multi-source signal fusion rules (FR-STATE-04).
package state

import (
	"strings"
)

// Status is the unified state of a harness instance.
type Status string

const (
	Running         Status = "RUNNING"
	WaitingApproval Status = "WAITING_APPROVAL"
	WaitingInput    Status = "WAITING_INPUT"
	IdleDone        Status = "IDLE_DONE"
	Stalled         Status = "STALLED"
	BlockedQuota    Status = "BLOCKED_QUOTA"
	Error           Status = "ERROR"
	Stopped         Status = "STOPPED"
	Unknown         Status = "UNKNOWN"
	NodeOffline     Status = "NODE_OFFLINE"
)

// All lists every status in display order.
var All = []Status{Running, WaitingApproval, WaitingInput, IdleDone, Stalled, BlockedQuota, Error, Stopped, Unknown, NodeOffline}

// Parse converts a string (case-insensitive) into a Status.
func Parse(s string) (Status, bool) {
	up := Status(strings.ToUpper(strings.TrimSpace(s)))
	for _, st := range All {
		if st == up {
			return st, true
		}
	}
	return Unknown, false
}

// Light is the traffic-light colour shown for a status.
type Light string

const (
	Green  Light = "green"
	Yellow Light = "yellow"
	Blue   Light = "blue"
	Orange Light = "orange"
	Red    Light = "red"
	Black  Light = "black"
	White  Light = "white"
)

// Light returns the traffic-light colour for s.
func (s Status) Light() Light {
	switch s {
	case Running:
		return Green
	case WaitingApproval, WaitingInput:
		return Yellow
	case IdleDone:
		return Blue
	case Stalled:
		return Orange
	case BlockedQuota, Error:
		return Red
	case Stopped:
		return Black
	default:
		return White
	}
}

// Emoji returns a compact glyph for terminals that render emoji.
func (s Status) Emoji() string {
	switch s.Light() {
	case Green:
		return "🟢"
	case Yellow:
		return "🟡"
	case Blue:
		return "🔵"
	case Orange:
		return "🟠"
	case Red:
		return "🔴"
	case Black:
		return "⚫"
	default:
		return "⚪"
	}
}

// NeedsMe reports whether the status requires human attention.
func (s Status) NeedsMe() bool {
	switch s {
	case WaitingApproval, WaitingInput, BlockedQuota, Error, Stalled:
		return true
	}
	return false
}

// Urgency orders statuses for the "needs me first" sort (FR-TUI-02).
// Lower values sort first.
func (s Status) Urgency() int {
	switch s {
	case WaitingApproval:
		return 0
	case WaitingInput:
		return 1
	case BlockedQuota:
		return 2
	case Error:
		return 3
	case Stalled:
		return 4
	case Running:
		return 5
	case IdleDone:
		return 6
	case Unknown:
		return 7
	case NodeOffline:
		return 8
	case Stopped:
		return 9
	}
	return 10
}

// NotifyByDefault reports whether entering s triggers a push by default
// (FR-NOTIFY-03). abnormal is only consulted for Stopped.
func (s Status) NotifyByDefault(abnormal bool) bool {
	switch s {
	case WaitingApproval, WaitingInput, BlockedQuota, Error:
		return true
	case Stopped:
		return abnormal
	}
	return false
}

// Terminal reports whether no further transitions are expected.
func (s Status) Terminal() bool { return s == Stopped }
