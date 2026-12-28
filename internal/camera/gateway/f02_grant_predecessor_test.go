package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

// F02: Verify MemoryEventStore enforces the eligible-predecessor invariant on
// GetEventStatus replacement grant issuance (matching PostgresEventStore).
func TestF02MemoryStoreGrantPredecessorInvariant(t *testing.T) {
	fx := newPhase2bFixture(t, true)
	ctx := context.Background()
	jpg := makeSyntheticJPEG(128)
	sum := sha256.Sum256(jpg)
	shaHex := hex.EncodeToString(sum[:])

	issue := func(id string) ChildMotionEventAckPayload {
		t.Helper()
		ack, err := fx.events.IssueMotionEventGrant(ctx, fx.gwID, fx.fp, fx.sessionID, fx.authEpoch, ChildMotionEventPayload{
			EventID: id, ChildID: fx.childID, BindingRevision: 1, MaskPolicyVersion: 1,
			CapturedAt: FormatUTC(fx.now), MotionScore: 0.7, SnapshotBytes: len(jpg),
			SnapshotSHA256: shaHex, Width: 640, Height: 360,
		})
		if err != nil || ack.Status != EventStateGrantIssued {
			t.Fatalf("issue %s: ack=%+v err=%v", id, ack, err)
		}
		return ack
	}

	// 1. Valid unconsumed grant -> returns same GrantID, no replacement.
	ack := issue("evt-f02-mem")
	st, err := fx.events.GetEventStatus(ctx, fx.gwID, fx.fp, fx.sessionID, fx.authEpoch, EventStatusRequestPayload{
		EventID: "evt-f02-mem", ChildID: fx.childID, BindingRevision: 1, RequestReplacementGrant: true,
	})
	if err != nil || st.ReasonCode != "" || st.GrantID != ack.GrantID || st.UploadGrant != "" {
		t.Fatalf("valid unconsumed: expected reuse of %s, got %+v err=%v", ack.GrantID, st, err)
	}

	// 2. All grants revoked -> GRANT_REVOKED, never mint replacement.
	fx.events.mu.Lock()
	g := fx.events.grants[ack.GrantID]
	revTS := fx.now
	g.RevokedAt = &revTS
	g.RevokeReason = CodeGrantRevoked
	fx.events.grants[ack.GrantID] = g
	fx.events.mu.Unlock()
	for _, wantRep := range []bool{false, true} {
		st, err = fx.events.GetEventStatus(ctx, fx.gwID, fx.fp, fx.sessionID, fx.authEpoch, EventStatusRequestPayload{
			EventID: "evt-f02-mem", ChildID: fx.childID, BindingRevision: 1, RequestReplacementGrant: wantRep,
		})
		if err != nil || st.ReasonCode != CodeGrantRevoked || st.UploadGrant != "" {
			t.Fatalf("all-revoked (replace=%v): expected GRANT_REVOKED, got %+v err=%v", wantRep, st, err)
		}
	}

	// 3. Zero grant records -> GRANT_REVOKED, never mint replacement.
	fx.events.mu.Lock()
	delete(fx.events.grants, ack.GrantID)
	fx.events.mu.Unlock()
	for _, wantRep := range []bool{false, true} {
		st, err = fx.events.GetEventStatus(ctx, fx.gwID, fx.fp, fx.sessionID, fx.authEpoch, EventStatusRequestPayload{
			EventID: "evt-f02-mem", ChildID: fx.childID, BindingRevision: 1, RequestReplacementGrant: wantRep,
		})
		if err != nil || st.ReasonCode != CodeGrantRevoked || st.UploadGrant != "" {
			t.Fatalf("zero-grants (replace=%v): expected GRANT_REVOKED, got %+v err=%v", wantRep, st, err)
		}
	}

	// 4. Expired unconsumed grant -> GRANT_EXPIRED without replacement, fresh grant with replacement.
	ack2 := issue("evt-f02-exp")
	fx.events.mu.Lock()
	g2 := fx.events.grants[ack2.GrantID]
	g2.ExpiresAt = fx.now.Add(-time.Second)
	fx.events.grants[ack2.GrantID] = g2
	fx.events.mu.Unlock()
	st, err = fx.events.GetEventStatus(ctx, fx.gwID, fx.fp, fx.sessionID, fx.authEpoch, EventStatusRequestPayload{
		EventID: "evt-f02-exp", ChildID: fx.childID, BindingRevision: 1, RequestReplacementGrant: false,
	})
	if err != nil || st.ReasonCode != CodeGrantExpired || st.UploadGrant != "" {
		t.Fatalf("expired (replace=false): expected GRANT_EXPIRED, got %+v err=%v", st, err)
	}
	st, err = fx.events.GetEventStatus(ctx, fx.gwID, fx.fp, fx.sessionID, fx.authEpoch, EventStatusRequestPayload{
		EventID: "evt-f02-exp", ChildID: fx.childID, BindingRevision: 1, RequestReplacementGrant: true,
	})
	if err != nil || st.ReasonCode != "" || st.UploadGrant == "" || st.GrantID == ack2.GrantID {
		t.Fatalf("expired (replace=true): expected replacement grant, got %+v err=%v", st, err)
	}
}
