package session

import (
	"testing"
	"time"
)

// Issue #3414: the last stored hook record is re-applied on every status pass.
// Once a probe has moved the binding to the live thread, that older record
// must not rebind it back, or the probe and the hook flip the binding (and
// rewrite tool_data and session_links) on every pass.
func TestCodexHookRebind_StaleRecordDoesNotUndoNewerBinding(t *testing.T) {
	inst, codexHome := newCodexGateInstance(t)

	oldSID := uniqueSID(t)  // the thread the last hook event reported
	liveSID := uniqueSID(t) // the thread the probe found afterwards
	seedCodexRolloutWithMeta(t, codexHome, oldSID, "user", "", false)
	seedCodexRolloutWithMeta(t, codexHome, liveSID, "user", "", false)

	hookAt := time.Now().Add(-35 * time.Minute)
	inst.CodexSessionID = liveSID
	inst.CodexDetectedAt = time.Now().Add(-10 * time.Second)

	for pass := 0; pass < 3; pass++ {
		inst.UpdateHookStatus(&HookStatus{
			Status:    "waiting",
			SessionID: oldSID,
			Event:     "agent-turn-complete",
			UpdatedAt: hookAt,
		})
		if inst.CodexSessionID != liveSID {
			t.Fatalf("pass %d: a hook record from before the binding rebound it: got %q, want %q (#3414 ping-pong)",
				pass, inst.CodexSessionID, liveSID)
		}
	}
	if got, _ := inst.GetHookStatus(); got != "waiting" {
		t.Fatalf("the stale record's status should still apply (it is the pane's latest hook): got %q", got)
	}
}

// A hook event newer than the binding is a real thread switch and must still
// rebind (the /new rotation path).
func TestCodexHookRebind_NewerHookStillRebinds(t *testing.T) {
	inst, codexHome := newCodexGateInstance(t)

	oldSID := uniqueSID(t)
	newSID := uniqueSID(t)
	seedCodexRolloutWithMeta(t, codexHome, oldSID, "user", "", false)
	seedCodexRolloutWithMeta(t, codexHome, newSID, "user", "", false)

	inst.CodexSessionID = oldSID
	inst.CodexDetectedAt = time.Now().Add(-10 * time.Minute)
	inst.UpdateHookStatus(&HookStatus{
		Status:    "waiting",
		SessionID: newSID,
		Event:     "agent-turn-complete",
		UpdatedAt: time.Now(),
	})

	if inst.CodexSessionID != newSID {
		t.Fatalf("a hook newer than the binding must rebind: got %q, want %q", inst.CodexSessionID, newSID)
	}
}

func TestCodexHookPredatesBinding(t *testing.T) {
	bound := time.Unix(1_796_274_000, 0)
	cases := []struct {
		name   string
		hookAt time.Time
		id     string
		at     time.Time
		want   bool
	}{
		{"older hook", bound.Add(-time.Minute), "x", bound, true},
		{"same second", bound, "x", bound, true},
		{"newer hook", bound.Add(time.Second), "x", bound, false},
		{"no binding", bound.Add(-time.Minute), "", bound, false},
		{"no detection time", bound.Add(-time.Minute), "x", time.Time{}, false},
		{"no hook time", time.Time{}, "x", bound, false},
	}
	for _, c := range cases {
		if got := codexHookPredatesBinding(c.hookAt, c.id, c.at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Re-confirming the same id must not move CodexDetectedAt on every pass: it is
// persisted, so each move was a SQLite write (#3414).
func TestNoteCodexSessionDetected_ThrottlesReconfirmation(t *testing.T) {
	inst := &Instance{}
	t0 := time.Unix(1_796_274_000, 0)

	inst.noteCodexSessionDetected("a", t0)
	if inst.CodexSessionID != "a" || !inst.CodexDetectedAt.Equal(t0) {
		t.Fatalf("first detection: id=%q at=%v", inst.CodexSessionID, inst.CodexDetectedAt)
	}
	inst.noteCodexSessionDetected("a", t0.Add(5*time.Second))
	if !inst.CodexDetectedAt.Equal(t0) {
		t.Fatalf("re-confirming the same id within the refresh window moved the stamp to %v", inst.CodexDetectedAt)
	}
	inst.noteCodexSessionDetected("a", t0.Add(codexDetectedAtRefresh))
	if !inst.CodexDetectedAt.Equal(t0.Add(codexDetectedAtRefresh)) {
		t.Fatalf("stamp not refreshed after the window: %v", inst.CodexDetectedAt)
	}
	tb := t0.Add(codexDetectedAtRefresh + time.Second)
	inst.noteCodexSessionDetected("b", tb)
	if inst.CodexSessionID != "b" || !inst.CodexDetectedAt.Equal(tb) {
		t.Fatalf("a new id must be stamped at once: id=%q at=%v", inst.CodexSessionID, inst.CodexDetectedAt)
	}
}
