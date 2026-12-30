package state

import (
	"testing"
	"time"
)

func TestFuserPriorityAndHold(t *testing.T) {
	t0 := time.Unix(1000, 0)
	f := NewFuser(2 * time.Second)

	if _, ch := f.Observe(Report{Status: Running, Source: SrcScreen, At: t0}); !ch {
		t.Fatal("first report should change state")
	}
	// Hook beats screen immediately.
	if r, ch := f.Observe(Report{Status: WaitingApproval, Source: SrcHook, At: t0.Add(100 * time.Millisecond)}); !ch || r.Status != WaitingApproval {
		t.Fatalf("hook should win, got %v %v", r.Status, ch)
	}
	// Stale screen frame inside hold window is ignored.
	if r, ch := f.Observe(Report{Status: Running, Source: SrcScreen, At: t0.Add(time.Second)}); ch || r.Status != WaitingApproval {
		t.Fatalf("screen inside hold must not override, got %v", r.Status)
	}
	// After the hold window the screen may report the locally answered prompt.
	if r, ch := f.Observe(Report{Status: Running, Source: SrcScreen, At: t0.Add(3 * time.Second)}); !ch || r.Status != Running {
		t.Fatalf("screen after hold should override, got %v", r.Status)
	}
	_, rev := f.Current()
	if rev != 3 {
		t.Fatalf("rev = %d, want 3", rev)
	}
	// Unknown never replaces a known state.
	if _, ch := f.Observe(Report{Status: Unknown, Source: SrcHook, At: t0.Add(4 * time.Second)}); ch {
		t.Fatal("unknown must not override")
	}
	// Stopped is terminal.
	f.Observe(Report{Status: Stopped, Source: SrcProcess, At: t0.Add(5 * time.Second)})
	if _, ch := f.Observe(Report{Status: Running, Source: SrcHook, At: t0.Add(6 * time.Second)}); ch {
		t.Fatal("stopped must be terminal")
	}
}

func TestFuserDeferredReport(t *testing.T) {
	t0 := time.Unix(1000, 0)
	f := NewFuser(2 * time.Second)
	f.Observe(Report{Status: WaitingApproval, Source: SrcScreen, At: t0})
	f.Observe(Report{Status: Running, Source: SrcAPI, At: t0.Add(time.Second), Reason: "approve"})
	// The screen reports the edge once, inside the hold window.
	if _, ch := f.Observe(Report{Status: IdleDone, Source: SrcScreen, At: t0.Add(1500 * time.Millisecond)}); ch {
		t.Fatal("must be deferred")
	}
	if _, ch := f.Tick(t0.Add(2 * time.Second)); ch {
		t.Fatal("hold not yet over")
	}
	if r, ch := f.Tick(t0.Add(3100 * time.Millisecond)); !ch || r.Status != IdleDone {
		t.Fatalf("deferred report should apply after hold, got %v %v", r.Status, ch)
	}
	// A newer higher-priority report supersedes a pending one.
	f.Observe(Report{Status: Running, Source: SrcHook, At: t0.Add(4 * time.Second)})
	f.Observe(Report{Status: Error, Source: SrcScreen, At: t0.Add(4500 * time.Millisecond)})
	f.Observe(Report{Status: WaitingApproval, Source: SrcHook, At: t0.Add(5 * time.Second)})
	if _, ch := f.Tick(t0.Add(10 * time.Second)); ch {
		t.Fatal("pending report must be cleared by a newer accepted report")
	}
}

func TestDebouncer(t *testing.T) {
	t0 := time.Unix(0, 0)
	d := NewDebouncer(800*time.Millisecond, 0)
	if _, ch := d.Observe(Running, t0); ch {
		t.Fatal("must not accept immediately")
	}
	if _, ch := d.Observe(Running, t0.Add(500*time.Millisecond)); ch {
		t.Fatal("must not accept before window")
	}
	if s, ch := d.Observe(Running, t0.Add(900*time.Millisecond)); !ch || s != Running {
		t.Fatal("should accept after window")
	}
	// A flicker resets the candidate.
	d.Observe(WaitingApproval, t0.Add(1000*time.Millisecond))
	d.Observe(Running, t0.Add(1100*time.Millisecond))
	if _, ch := d.Observe(WaitingApproval, t0.Add(1900*time.Millisecond)); ch {
		t.Fatal("flicker should reset candidate")
	}
	if s, ch := d.Observe(WaitingApproval, t0.Add(2800*time.Millisecond)); !ch || s != WaitingApproval {
		t.Fatal("should accept stable candidate")
	}
}

func TestUrgencyOrder(t *testing.T) {
	if !(WaitingApproval.Urgency() < Running.Urgency() && Running.Urgency() < IdleDone.Urgency()) {
		t.Fatal("needs-me statuses must sort first")
	}
	if s, ok := Parse("waiting_input"); !ok || s != WaitingInput {
		t.Fatal("parse failed")
	}
}
