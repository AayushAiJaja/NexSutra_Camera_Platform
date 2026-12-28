package gateway

import (
	"context"
	"net/http"
	"time"
)

const defaultInferenceClaimLease = 30 * time.Second

var _ InferenceOutboxStore = (*MemoryEventStore)(nil)

func (m *MemoryEventStore) ClaimPendingInference(_ context.Context, limit, maxAttempts int) ([]InferenceJob, error) {
	if limit <= 0 {
		limit = 16
	}
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxInferenceAttempts
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var jobs []InferenceJob
	for pk, ob := range m.outbox {
		// F04 / R04: Transition PENDING or stale DISPATCHED rows that have exhausted
		// the authoritative maxAttempts to FAILED (parity with PostgresEventStore).
		isPending := ob.State == "PENDING"
		isStaleDispatched := ob.State == "DISPATCHED" && !now.Before(ob.UpdatedAt.Add(defaultInferenceClaimLease))
		if (isPending || isStaleDispatched) && ob.Attempts >= maxAttempts {
			ob.State = "FAILED"
			ob.UpdatedAt = now
			m.outbox[pk] = ob
			continue
		}
		if !isPending && !isStaleDispatched {
			continue
		}
		ob.State = "DISPATCHED"
		ob.Attempts++
		ob.UpdatedAt = now
		m.outbox[pk] = ob
		jobs = append(jobs, InferenceJob{
			OutboxID:  ob.OutboxID,
			EventPK:   ob.EventPK,
			TenantID:  ob.TenantID,
			ClaimGen:  int64(ob.Attempts),
			Attempts:  ob.Attempts,
			ExpiresAt: ob.ExpiresAt,
		})
		if len(jobs) >= limit {
			break
		}
	}
	return jobs, nil
}

func (m *MemoryEventStore) verifyInferenceConditionsLocked(eventPK int64) (MotionEventRecord, SnapshotObjectRecord, error) {
	now := m.now()
	ev, ok := m.events[eventPK]
	if !ok {
		return MotionEventRecord{}, SnapshotObjectRecord{}, newEventErr(http.StatusNotFound, CodeGrantRevoked)
	}
	snap, ok := m.snapshots[eventPK]
	if !ok || snap.State != EventStateAvailable || ev.State != EventStateAvailable || snap.DeletedAt != nil {
		return ev, snap, newEventErr(http.StatusConflict, CodeGrantRevoked)
	}
	if !now.Before(snap.ExpiresAt) || !now.Before(ev.ExpiresAt) {
		return ev, snap, newEventErr(http.StatusConflict, CodeGrantExpired)
	}
	b, ok := m.getActiveBindingLocked(ev.BindingID)
	if !ok || b.BindingRevision != ev.BindingRevision || b.TenantID != ev.TenantID {
		return ev, snap, newEventErr(http.StatusConflict, CodeStaleBinding)
	}
	pol, ok := m.policies[ev.BindingID]
	if !ok || !pol.AnalyticsEnabled || pol.TenantID != ev.TenantID || pol.BindingRevision != ev.BindingRevision {
		return ev, snap, newEventErr(http.StatusForbidden, CodeAnalyticsDisabled)
	}
	if pol.MaskPolicyVersion != ev.MaskPolicyVersion {
		return ev, snap, newEventErr(http.StatusConflict, CodeMaskPolicyStale)
	}
	return ev, snap, nil
}

func (m *MemoryEventStore) VerifyInferenceAllowed(_ context.Context, eventPK int64) (InferenceJobContext, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ev, snap, err := m.verifyInferenceConditionsLocked(eventPK)
	if err != nil {
		return InferenceJobContext{}, err
	}
	return InferenceJobContext{
		EventPK:   eventPK,
		FinalKey:  snap.FinalKey,
		Width:     ev.Width,
		Height:    ev.Height,
		ExpiresAt: snap.ExpiresAt,
	}, nil
}

func (m *MemoryEventStore) CompleteInferenceJob(_ context.Context, eventPK, claimGen int64, detections []Detection) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ob, ok := m.outbox[eventPK]
	if !ok || ob.State != "DISPATCHED" || int64(ob.Attempts) != claimGen {
		return ErrStaleClaim
	}
	ev, snap, err := m.verifyInferenceConditionsLocked(eventPK)
	if err != nil {
		return err
	}
	// Enforce exact parent expires_at inheritance on every stored detection.
	cp := make([]Detection, len(detections))
	for i, d := range detections {
		d.ExpiresAt = snap.ExpiresAt
		cp[i] = d
	}
	m.detections[eventPK] = cp
	now := m.now()
	ob.State = "COMPLETED"
	ob.UpdatedAt = now
	m.outbox[eventPK] = ob
	m.appendAuditLocked(AnalyticsAuditRecord{
		EventType:         AuditAnalyticsInferenceCompleted,
		GatewayID:         ev.GatewayID,
		ChildID:           ev.ChildID,
		TenantID:          ev.TenantID,
		EventPK:           ev.EventPK,
		BindingRevision:   ev.BindingRevision,
		MaskPolicyVersion: ev.MaskPolicyVersion,
	})
	return nil
}

func (m *MemoryEventStore) CancelInferenceJob(_ context.Context, eventPK, claimGen int64, reasonCode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ob, ok := m.outbox[eventPK]
	if !ok || ob.State != "DISPATCHED" || int64(ob.Attempts) != claimGen {
		return ErrStaleClaim
	}
	now := m.now()
	// Discard any stored detections on cancel/revoke.
	delete(m.detections, eventPK)
	if reasonCode == CodeGrantExpired {
		ob.State = "EXPIRED"
	} else {
		ob.State = "CANCELLED_REVOKED"
	}
	ob.UpdatedAt = now
	m.outbox[eventPK] = ob
	if ev, ok := m.events[eventPK]; ok {
		m.appendAuditLocked(AnalyticsAuditRecord{
			EventType:         AuditAnalyticsInferenceCancelled,
			GatewayID:         ev.GatewayID,
			ChildID:           ev.ChildID,
			TenantID:          ev.TenantID,
			EventPK:           ev.EventPK,
			BindingRevision:   ev.BindingRevision,
			MaskPolicyVersion: ev.MaskPolicyVersion,
			ReasonCode:        reasonCode,
		})
	}
	return nil
}

func (m *MemoryEventStore) FailInferenceJob(_ context.Context, eventPK, claimGen int64, maxAttempts int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ob, ok := m.outbox[eventPK]
	if !ok || ob.State != "DISPATCHED" || int64(ob.Attempts) != claimGen {
		return ErrStaleClaim
	}
	now := m.now()
	if ob.Attempts >= maxAttempts {
		ob.State = "FAILED"
	} else {
		ob.State = "PENDING"
	}
	ob.UpdatedAt = now
	m.outbox[eventPK] = ob
	return nil
}

// OutboxState returns the current state of an outbox row (test inspection helper).
func (m *MemoryEventStore) OutboxState(eventPK int64) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ob, ok := m.outbox[eventPK]
	if !ok {
		return "", false
	}
	return ob.State, true
}
