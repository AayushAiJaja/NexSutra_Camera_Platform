package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestPhase3SyntheticEndToEndInferencePipeline exercises the full Phase 3 synthetic
// pipeline: event grant -> mTLS JPEG upload -> outbox -> InferenceWorker ->
// SyntheticInferenceBackend -> subscriber event read with normalized detections
// inheriting parent expires_at.
func TestPhase3SyntheticEndToEndInferencePipeline(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(512, 640, 360)
	ack := f.issueEventGrant(t, "evt-p3-e2e", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", rr.Code, rr.Body.String())
	}
	var upResp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}

	worker, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:     f.events,
		Snapshots: f.snapshots,
		Backend:   &SyntheticInferenceBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := worker.ProcessOnce(context.Background())
	if err != nil || res.Claimed != 1 || res.Completed != 1 {
		t.Fatalf("ProcessOnce: res=%+v err=%v", res, err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "COMPLETED" {
		t.Fatalf("expected outbox COMPLETED, got %s", st)
	}

	// Subscriber reads event metadata with normalized detections inheriting exact expires_at.
	getRR := httptest.NewRecorder()
	f.handler.ServeHTTP(getRR, httptest.NewRequest(http.MethodGet, "/api/v1/cameras/"+f.childID+"/events/evt-p3-e2e", nil))
	if getRR.Code != http.StatusOK {
		t.Fatalf("subscriber event GET failed: %d %s", getRR.Code, getRR.Body.String())
	}
	var view SubscriberEventView
	if err := json.Unmarshal(getRR.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Detections) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(view.Detections))
	}
	d := view.Detections[0]
	if d.Label != "person" || d.CoordinateSpace != CoordinateSpaceRedactedSnapshot || d.ReferenceWidth != 640 || d.ReferenceHeight != 360 {
		t.Fatalf("unexpected detection contract: %+v", d)
	}
	if !d.ExpiresAt.Equal(view.ExpiresAt) {
		t.Fatalf("detection expires_at (%v) must equal parent event expires_at (%v)", d.ExpiresAt, view.ExpiresAt)
	}
}

// TestPhase3InferenceDiscardsResultOnMidFlightRevocation proves that if a mandatory
// privacy policy updates or analytics is disabled mid-inference, detections are
// discarded, outbox is CANCELLED_REVOKED, and analytics.inference_cancelled is audited.
func TestPhase3InferenceDiscardsResultOnMidFlightRevocation(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
	ack := f.issueEventGrant(t, "evt-p3-revoke", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rr.Code)
	}
	var upResp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}

	backend := &SyntheticInferenceBackend{
		OnDetect: func(ctx context.Context, _ []byte, w, h int) ([]Detection, error) {
			// Simulate concurrent mandatory mask policy bump while AI inference is in-flight.
			pol, err := f.events.UpdateAnalyticsPolicy(ctx, AnalyticsPolicyRecord{
				BindingID:        f.bindingID,
				AnalyticsEnabled: true,
				CooldownSeconds:  10,
				MaskRegions:      []NormalizedRect{{X: 0, Y: 0, W: 0.5, H: 0.5}},
			}, "admin-1")
			if err != nil || pol.MaskPolicyVersion <= 1 {
				t.Errorf("expected policy version bump > 1, got pol=%+v err=%v", pol, err)
			}
			return []Detection{{
				Label:           "person",
				Confidence:      0.95,
				BBox:            NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2},
				ReferenceWidth:  w,
				ReferenceHeight: h,
				CoordinateSpace: CoordinateSpaceRedactedSnapshot,
			}}, nil
		},
	}
	worker, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:     f.events,
		Snapshots: f.snapshots,
		Backend:   backend,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := worker.ProcessOnce(context.Background())
	if err != nil || res.Cancelled != 1 || res.Completed != 0 {
		t.Fatalf("expected cancelled=1 completed=0, got res=%+v err=%v", res, err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "CANCELLED_REVOKED" {
		t.Fatalf("expected CANCELLED_REVOKED, got %s", st)
	}
	ev, err := f.events.GetSubscriberEvent(context.Background(), f.tenantID, "sub-owner", f.childID, "evt-p3-revoke")
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Detections) != 0 {
		t.Fatalf("revoked mid-flight detections leaked: %+v", ev.Detections)
	}
	foundCancelAudit := false
	for _, a := range f.events.Audits() {
		if a.EventType == AuditAnalyticsInferenceCancelled && a.EventPK == upResp.EventPK {
			foundCancelAudit = true
		}
	}
	if !foundCancelAudit {
		t.Fatal("expected analytics.inference_cancelled audit record")
	}
}

// TestPhase3InferenceSkipsExpiredAndRetriesFailures verifies pre-inference expiry
// cancellation and bounded retry -> FAILED transitions on backend errors.
func TestPhase3InferenceSkipsExpiredAndRetriesFailures(t *testing.T) {
	// 1. Expired before inference starts: backend is never invoked.
	fExp := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
	ackExp := fExp.issueEventGrant(t, "evt-p3-exp", jpeg)
	rr := fExp.postSnapshot(ackExp.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rr.Code)
	}
	var upExp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upExp); err != nil {
		t.Fatal(err)
	}
	fExp.now = fExp.now.Add(25 * time.Hour)
	invoked := false
	wExp, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:     fExp.events,
		Snapshots: fExp.snapshots,
		Backend: &SyntheticInferenceBackend{
			OnDetect: func(context.Context, []byte, int, int) ([]Detection, error) {
				invoked = true
				return nil, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := wExp.ProcessOnce(context.Background())
	if err != nil || res.Cancelled != 1 || invoked {
		t.Fatalf("expected expired cancel without invoke: res=%+v invoked=%v err=%v", res, invoked, err)
	}
	if st, _ := fExp.events.OutboxState(upExp.EventPK); st != "EXPIRED" {
		t.Fatalf("expected EXPIRED outbox state, got %s", st)
	}

	// 2. Backend failure retries up to MaxAttempts=2 then marks FAILED.
	fFail := newPhase2bFixture(t, true)
	ackFail := fFail.issueEventGrant(t, "evt-p3-fail", jpeg)
	rrFail := fFail.postSnapshot(ackFail.UploadGrant, jpeg, nil)
	if rrFail.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rrFail.Code)
	}
	var upFail struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rrFail.Body.Bytes(), &upFail); err != nil {
		t.Fatal(err)
	}
	wFail, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:       fFail.events,
		Snapshots:   fFail.snapshots,
		BatchSize:   1,
		MaxAttempts: 2,
		Backend: &SyntheticInferenceBackend{
			OnDetect: func(context.Context, []byte, int, int) ([]Detection, error) {
				return nil, errors.New("synthetic backend timeout")
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wFail.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("attempt 1 error: %v", err)
	}
	if st, _ := fFail.events.OutboxState(upFail.EventPK); st != "PENDING" {
		t.Fatalf("expected PENDING after attempt 1, got %s", st)
	}
	if _, err := wFail.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("attempt 2 error: %v", err)
	}
	if st, _ := fFail.events.OutboxState(upFail.EventPK); st != "FAILED" {
		t.Fatalf("expected FAILED after attempt 2, got %s", st)
	}
}

// TestPhase3StaleClaimRecovery proves that a DISPATCHED outbox row left behind by
// a crashed worker is reclaimed after its lease expires (F-01).
func TestPhase3StaleClaimRecovery(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
	ack := f.issueEventGrant(t, "evt-p3-stale", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rr.Code)
	}
	var upResp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}

	// Simulate worker claiming the job and crashing before completion.
	jobs, err := f.events.ClaimPendingInference(context.Background(), 1, 3)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("expected 1 claimed job, got %d err=%v", len(jobs), err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "DISPATCHED" {
		t.Fatalf("expected DISPATCHED, got %s", st)
	}

	// Before lease expiry, job must NOT be reclaimed.
	if jobs2, err := f.events.ClaimPendingInference(context.Background(), 1, 3); err != nil || len(jobs2) != 0 {
		t.Fatalf("expected 0 jobs before lease expiry, got %d err=%v", len(jobs2), err)
	}

	// After lease expiry, a healthy worker reclaims and completes the job.
	f.now = f.now.Add(defaultInferenceClaimLease + time.Second)
	worker, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:     f.events,
		Snapshots: f.snapshots,
		Backend:   &SyntheticInferenceBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := worker.ProcessOnce(context.Background())
	if err != nil || res.Claimed != 1 || res.Completed != 1 {
		t.Fatalf("expected reclaim + complete, got res=%+v err=%v", res, err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "COMPLETED" {
		t.Fatalf("expected COMPLETED after reclaim, got %s", st)
	}

	// F-01: The superseded worker (old ClaimGen) MUST be fenced from completing, failing, or cancelling.
	staleGen := jobs[0].ClaimGen
	if err := f.events.CompleteInferenceJob(context.Background(), upResp.EventPK, staleGen, nil); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("stale CompleteInferenceJob: expected ErrStaleClaim, got %v", err)
	}
	if err := f.events.FailInferenceJob(context.Background(), upResp.EventPK, staleGen, 3); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("stale FailInferenceJob: expected ErrStaleClaim, got %v", err)
	}
	if err := f.events.CancelInferenceJob(context.Background(), upResp.EventPK, staleGen, CodeAnalyticsDisabled); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("stale CancelInferenceJob: expected ErrStaleClaim, got %v", err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "COMPLETED" {
		t.Fatalf("stale worker mutated COMPLETED state to %s", st)
	}
}

// Round 3 R-01: NaN and Inf confidence/bbox detections must be rejected so subscriber JSON stays valid.
func TestPhase3RejectsNonFiniteDetections(t *testing.T) {
	cases := []Detection{
		{Label: "person", Confidence: math.NaN(), BBox: NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}, ReferenceWidth: 640, ReferenceHeight: 360, CoordinateSpace: CoordinateSpaceRedactedSnapshot},
		{Label: "person", Confidence: math.Inf(1), BBox: NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}, ReferenceWidth: 640, ReferenceHeight: 360, CoordinateSpace: CoordinateSpaceRedactedSnapshot},
		{Label: "person", Confidence: 0.8, BBox: NormalizedRect{X: math.NaN(), Y: 0.1, W: 0.2, H: 0.2}, ReferenceWidth: 640, ReferenceHeight: 360, CoordinateSpace: CoordinateSpaceRedactedSnapshot},
		{Label: "person", Confidence: 0.8, BBox: NormalizedRect{X: 0.1, Y: math.Inf(-1), W: 0.2, H: 0.2}, ReferenceWidth: 640, ReferenceHeight: 360, CoordinateSpace: CoordinateSpaceRedactedSnapshot},
	}
	for i, d := range cases {
		if d.Valid() {
			t.Fatalf("case %d: non-finite detection unexpectedly accepted: %+v", i, d)
		}
	}
}

type failingCompleteStore struct {
	*MemoryEventStore
	completeErr error
}

func (s *failingCompleteStore) CompleteInferenceJob(ctx context.Context, eventPK, claimGen int64, detections []Detection) error {
	if s.completeErr != nil {
		return s.completeErr
	}
	return s.MemoryEventStore.CompleteInferenceJob(ctx, eventPK, claimGen, detections)
}

// F-001: Generic transient CompleteInferenceJob errors retry via FailInferenceJob
// instead of terminally cancelling an authorized job as CANCELLED_REVOKED.
func TestPhase3TransientCompleteErrorRetriesInsteadOfCancelling(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
	ack := f.issueEventGrant(t, "evt-p3-transient", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rr.Code)
	}
	var upResp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}
	w, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:       &failingCompleteStore{MemoryEventStore: f.events, completeErr: errors.New("transient commit error")},
		Snapshots:   f.snapshots,
		BatchSize:   1,
		MaxAttempts: 3,
		Backend:     &SyntheticInferenceBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.ProcessOnce(context.Background())
	if err != nil || res.Failed != 1 || res.Cancelled != 0 {
		t.Fatalf("expected failed=1 cancelled=0, got res=%+v err=%v", res, err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "PENDING" {
		t.Fatalf("expected PENDING retry state after transient error, got %s", st)
	}
}

// F05: Out-of-range (>1920x1080) and mismatched reference dimensions must fail the job
// consistently across memory and PostgreSQL paths rather than silently completing.
func TestPhase3RejectsOutOfRangeAndMismatchedDetectionDimensions(t *testing.T) {
	// Upper-bound validation in Detection.Valid().
	tooWide := Detection{Label: "person", Confidence: 0.9, BBox: NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}, ReferenceWidth: 2000, ReferenceHeight: 1080, CoordinateSpace: CoordinateSpaceRedactedSnapshot}
	tooTall := Detection{Label: "person", Confidence: 0.9, BBox: NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2}, ReferenceWidth: 1920, ReferenceHeight: 1200, CoordinateSpace: CoordinateSpaceRedactedSnapshot}
	if tooWide.Valid() || tooTall.Valid() {
		t.Fatal("out-of-range reference dimensions unexpectedly accepted")
	}

	// Mismatched dimensions vs parent snapshot (320x240 vs 640x360) must fail, not complete.
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
	ack := f.issueEventGrant(t, "evt-p3-mismatch", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rr.Code)
	}
	var upResp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}
	w, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:       f.events,
		Snapshots:   f.snapshots,
		BatchSize:   1,
		MaxAttempts: 3,
		Backend: &SyntheticInferenceBackend{
			OnDetect: func(context.Context, []byte, int, int) ([]Detection, error) {
				return []Detection{{
					Label: "person", Confidence: 0.9,
					BBox:           NormalizedRect{X: 0.1, Y: 0.1, W: 0.2, H: 0.2},
					ReferenceWidth: 320, ReferenceHeight: 240, CoordinateSpace: CoordinateSpaceRedactedSnapshot,
				}}, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.ProcessOnce(context.Background())
	if err != nil || res.Failed != 1 || res.Completed != 0 {
		t.Fatalf("expected failed=1 completed=0 on mismatched dims, got res=%+v err=%v", res, err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "PENDING" {
		t.Fatalf("expected PENDING after invalid detection output, got %s", st)
	}
}

type failingVerifyStore struct {
	*MemoryEventStore
	verifyErr error
}

func (s *failingVerifyStore) VerifyInferenceAllowed(ctx context.Context, eventPK int64) (InferenceJobContext, error) {
	if s.verifyErr != nil {
		return InferenceJobContext{}, s.verifyErr
	}
	return s.MemoryEventStore.VerifyInferenceAllowed(ctx, eventPK)
}

// R02: Generic transient VerifyInferenceAllowed errors retry via FailInferenceJob
// instead of terminally cancelling as CANCELLED_REVOKED.
func TestPhase3TransientVerifyErrorRetriesInsteadOfCancelling(t *testing.T) {
	f := newPhase2bFixture(t, true)
	jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
	ack := f.issueEventGrant(t, "evt-p3-verify-err", jpeg)
	rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", rr.Code)
	}
	var upResp struct {
		EventPK int64 `json:"event_pk"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}
	w, err := NewInferenceWorker(InferenceWorkerConfig{
		Store:       &failingVerifyStore{MemoryEventStore: f.events, verifyErr: errors.New("transient pg disconnect")},
		Snapshots:   f.snapshots,
		BatchSize:   1,
		MaxAttempts: 3,
		Backend:     &SyntheticInferenceBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.ProcessOnce(context.Background())
	if err != nil || res.Failed != 1 || res.Cancelled != 0 {
		t.Fatalf("expected failed=1 cancelled=0, got res=%+v err=%v", res, err)
	}
	if st, _ := f.events.OutboxState(upResp.EventPK); st != "PENDING" {
		t.Fatalf("expected PENDING retry state after transient verify error, got %s", st)
	}
}

// R04: Memory store honors non-default maxAttempts (2 and 5) consistently.
func TestPhase3MemoryStoreHonorsNonDefaultMaxAttempts(t *testing.T) {
	for _, maxAtt := range []int{2, 5} {
		f := newPhase2bFixture(t, true)
		jpeg := makeSyntheticJPEGWithDims(256, 640, 360)
		ack := f.issueEventGrant(t, "evt-p3-maxatt", jpeg)
		rr := f.postSnapshot(ack.UploadGrant, jpeg, nil)
		if rr.Code != http.StatusCreated {
			t.Fatalf("upload failed: %d", rr.Code)
		}
		var upResp struct {
			EventPK int64 `json:"event_pk"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &upResp); err != nil {
			t.Fatal(err)
		}
		for a := 1; a <= maxAtt; a++ {
			claimed, err := f.events.ClaimPendingInference(context.Background(), 1, maxAtt)
			if err != nil || len(claimed) != 1 || claimed[0].Attempts != a {
				t.Fatalf("maxAttempts=%d attempt %d: got %+v err=%v", maxAtt, a, claimed, err)
			}
			f.now = f.now.Add(defaultInferenceClaimLease + time.Second)
		}
		none, err := f.events.ClaimPendingInference(context.Background(), 1, maxAtt)
		if err != nil || len(none) != 0 {
			t.Fatalf("maxAttempts=%d: expected 0 jobs after exhaustion, got %+v err=%v", maxAtt, none, err)
		}
		if st, _ := f.events.OutboxState(upResp.EventPK); st != "FAILED" {
			t.Fatalf("maxAttempts=%d: expected FAILED, got %s", maxAtt, st)
		}
	}
}

// R-001: MemoryEventStore.GetSubscriberEvent matches PostgreSQL deterministic newest-eligible
// selection across multiple revisions sharing the same event_id.
func TestPhase3MemoryGetSubscriberEventPicksNewestEligible(t *testing.T) {
	f := newPhase2bFixture(t, true)
	expPast := f.now.Add(-time.Minute)
	expFuture := f.now.Add(time.Hour)

	f.events.mu.Lock()
	// Older revision (rev 1) is expired; newer revision (rev 2) is eligible and AVAILABLE.
	f.events.events[101] = MotionEventRecord{EventPK: 101, GatewayID: f.gwID, ChildID: f.childID, BindingID: f.bindingID, TenantID: f.tenantID, BindingRevision: 1, EventID: "evt-dup-mem", State: EventStateAvailable, CapturedAt: f.now.Add(-2 * time.Minute), ExpiresAt: expPast}
	f.events.snapshots[101] = SnapshotObjectRecord{EventPK: 101, FinalKey: "final/101/att.jpg", State: EventStateAvailable, ExpiresAt: expPast}
	f.events.detections[101] = []Detection{{Label: "vehicle"}}

	f.events.events[102] = MotionEventRecord{EventPK: 102, GatewayID: f.gwID, ChildID: f.childID, BindingID: f.bindingID, TenantID: f.tenantID, BindingRevision: 2, EventID: "evt-dup-mem", State: EventStateAvailable, CapturedAt: f.now.Add(-time.Minute), ExpiresAt: expFuture}
	f.events.snapshots[102] = SnapshotObjectRecord{EventPK: 102, FinalKey: "final/102/att.jpg", State: EventStateAvailable, ExpiresAt: expFuture}
	f.events.detections[102] = []Detection{{Label: "person"}}
	f.events.mu.Unlock()

	view, err := f.events.GetSubscriberEvent(context.Background(), f.tenantID, "sub-owner", f.childID, "evt-dup-mem")
	if err != nil {
		t.Fatal(err)
	}
	if view.EventPK != 102 || len(view.Detections) != 1 || view.Detections[0].Label != "person" {
		t.Fatalf("expected newest eligible event pk=102 label=person, got %+v", view)
	}
	key, err := f.events.GetSubscriberSnapshotKey(context.Background(), f.tenantID, "sub-owner", f.childID, "evt-dup-mem")
	if err != nil || key != "final/102/att.jpg" {
		t.Fatalf("expected newest eligible snapshot key final/102/att.jpg, got %q err=%v", key, err)
	}

	// Make older revision eligible too; rev 2 must still win deterministically for both event and snapshot.
	f.events.mu.Lock()
	ev101 := f.events.events[101]
	ev101.ExpiresAt = expFuture
	f.events.events[101] = ev101
	s101 := f.events.snapshots[101]
	s101.ExpiresAt = expFuture
	f.events.snapshots[101] = s101
	f.events.mu.Unlock()

	view, err = f.events.GetSubscriberEvent(context.Background(), f.tenantID, "sub-owner", f.childID, "evt-dup-mem")
	if err != nil || view.EventPK != 102 || len(view.Detections) != 1 || view.Detections[0].Label != "person" {
		t.Fatalf("expected deterministic rev 2 winner pk=102 label=person, got %+v err=%v", view, err)
	}
	key, err = f.events.GetSubscriberSnapshotKey(context.Background(), f.tenantID, "sub-owner", f.childID, "evt-dup-mem")
	if err != nil || key != "final/102/att.jpg" {
		t.Fatalf("expected deterministic rev 2 snapshot key final/102/att.jpg, got %q err=%v", key, err)
	}
}
