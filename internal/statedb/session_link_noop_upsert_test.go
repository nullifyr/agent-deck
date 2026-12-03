package statedb

import (
	"testing"
	"time"
)

// Issue #3414: re-confirming an unchanged session link must not rewrite the
// row (each write was an fsynced WAL commit), while real changes still land.
func TestUpsertSessionLink_UnchangedReconfirmationDoesNotWrite(t *testing.T) {
	db := openTestDB(t)
	t0 := time.Unix(1_796_274_000, 0)

	lastSeen := func() (int64, bool) {
		t.Helper()
		var seen, auth int64
		if err := db.DB().QueryRow(`SELECT last_seen, authoritative FROM session_links
			WHERE session_id = 'inst' AND harness = 'codex' AND native_id = 'n1'`).Scan(&seen, &auth); err != nil {
			t.Fatal(err)
		}
		return seen, auth != 0
	}
	upsert := func(auth bool, at time.Time) {
		t.Helper()
		if err := upsertSessionLink(db.DB(), "inst", "codex", "n1", "", auth, at); err != nil {
			t.Fatal(err)
		}
	}

	upsert(true, t0)
	if seen, _ := lastSeen(); seen != t0.Unix() {
		t.Fatalf("insert: last_seen = %d, want %d", seen, t0.Unix())
	}

	upsert(true, t0.Add(5*time.Second))
	if seen, _ := lastSeen(); seen != t0.Unix() {
		t.Fatalf("unchanged re-confirmation within %ds rewrote last_seen to %d", sessionLinkRefreshSecs, seen)
	}

	upsert(false, t0.Add(6*time.Second))
	if _, auth := lastSeen(); auth {
		t.Fatal("an authority change must still be written")
	}

	at := t0.Add(6*time.Second + sessionLinkRefreshSecs*time.Second)
	upsert(false, at)
	if seen, _ := lastSeen(); seen != at.Unix() {
		t.Fatalf("stale last_seen not refreshed after the window: got %d, want %d", seen, at.Unix())
	}
}
