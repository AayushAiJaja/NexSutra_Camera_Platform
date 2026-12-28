package gateway

import (
	"context"
	"errors"
	"math"
	"time"
)

// CoordinateSpaceRedactedSnapshot identifies normalized bounding boxes mapped
// onto the privacy-redacted JPEG snapshot sent for cloud AI inference (Plan §6).
const CoordinateSpaceRedactedSnapshot = "redacted_snapshot"

// Detection is a single normalized AI detection inheriting its parent event's expires_at.
type Detection struct {
	Label           string         `json:"label"` // "person" | "vehicle" | "package" | "motion"
	Confidence      float64        `json:"confidence"`
	BBox            NormalizedRect `json:"bbox"`
	ReferenceWidth  int            `json:"reference_width"`
	ReferenceHeight int            `json:"reference_height"`
	CoordinateSpace string         `json:"coordinate_space"`
	ExpiresAt       time.Time      `json:"expires_at"`
}

const defaultMaxInferenceAttempts = 3

func (d Detection) Valid() bool {
	switch d.Label {
	case "person", "vehicle", "package", "motion":
	default:
		return false
	}
	if math.IsNaN(d.Confidence) || math.IsInf(d.Confidence, 0) || d.Confidence < 0 || d.Confidence > 1 || !d.BBox.Valid() {
		return false
	}
	// F05: Enforce both min and max bounds matching migrations/008_gateway_detections.sql.
	if d.ReferenceWidth < MinSnapshotWidth || d.ReferenceWidth > MaxSnapshotWidth ||
		d.ReferenceHeight < MinSnapshotHeight || d.ReferenceHeight > MaxSnapshotHeight {
		return false
	}
	return d.CoordinateSpace == CoordinateSpaceRedactedSnapshot
}

// InferenceBackend is the pluggable, vendor-independent AI inference interface (D05).
type InferenceBackend interface {
	Detect(ctx context.Context, jpeg []byte, width, height int) ([]Detection, error)
}

// SyntheticInferenceBackend is a deterministic dev/test adapter for Phase 3 E2E testing.
// It does NOT represent real AI accuracy or qualification.
type SyntheticInferenceBackend struct {
	Detections []Detection
	OnDetect   func(ctx context.Context, jpeg []byte, width, height int) ([]Detection, error)
}

func (b *SyntheticInferenceBackend) Detect(ctx context.Context, jpeg []byte, width, height int) ([]Detection, error) {
	if b.OnDetect != nil {
		return b.OnDetect(ctx, jpeg, width, height)
	}
	if len(b.Detections) > 0 {
		out := make([]Detection, len(b.Detections))
		copy(out, b.Detections)
		for i := range out {
			out[i].ReferenceWidth = width
			out[i].ReferenceHeight = height
			out[i].CoordinateSpace = CoordinateSpaceRedactedSnapshot
		}
		return out, nil
	}
	return []Detection{
		{
			Label:           "person",
			Confidence:      0.92,
			BBox:            NormalizedRect{X: 0.25, Y: 0.20, W: 0.30, H: 0.60},
			ReferenceWidth:  width,
			ReferenceHeight: height,
			CoordinateSpace: CoordinateSpaceRedactedSnapshot,
		},
	}, nil
}

// ErrStaleClaim is returned when a fenced/superseded worker attempts to transition an outbox job.
var ErrStaleClaim = errors.New("inference job claim superseded")

// InferenceJob represents a claimed PENDING (or reclaimed stale) row from gateway_inference_outbox.
type InferenceJob struct {
	OutboxID  int64
	EventPK   int64
	TenantID  string
	ClaimGen  int64 // strictly monotonic fencing token matching Attempts at claim time
	Attempts  int
	ExpiresAt time.Time
}

// InferenceJobContext holds the verified snapshot location & dimensions for an active job.
type InferenceJobContext struct {
	EventPK   int64
	FinalKey  string
	Width     int
	Height    int
	ExpiresAt time.Time
}

// InferenceOutboxStore defines the transactional outbox operations used by InferenceWorker.
type InferenceOutboxStore interface {
	ClaimPendingInference(ctx context.Context, limit, maxAttempts int) ([]InferenceJob, error)
	VerifyInferenceAllowed(ctx context.Context, eventPK int64) (InferenceJobContext, error)
	CompleteInferenceJob(ctx context.Context, eventPK, claimGen int64, detections []Detection) error
	CancelInferenceJob(ctx context.Context, eventPK, claimGen int64, reasonCode string) error
	FailInferenceJob(ctx context.Context, eventPK, claimGen int64, maxAttempts int) error
}

// InferenceWorkerConfig configures the bounded asynchronous InferenceWorker.
type InferenceWorkerConfig struct {
	Store       InferenceOutboxStore
	Snapshots   EventSnapshotStore
	Backend     InferenceBackend
	BatchSize   int
	MaxAttempts int
	JobTimeout  time.Duration
}

// InferenceWorker processes PENDING inference outbox jobs with pre- and post-inference
// revocation, mask-policy-version, and expiry rechecks (Plan §8.2).
type InferenceWorker struct {
	cfg InferenceWorkerConfig
}

func NewInferenceWorker(cfg InferenceWorkerConfig) (*InferenceWorker, error) {
	if cfg.Store == nil || cfg.Snapshots == nil || cfg.Backend == nil {
		return nil, errors.New("inference worker requires store, snapshots, and backend")
	}
	if cfg.BatchSize <= 0 || cfg.BatchSize > 100 {
		cfg.BatchSize = 16
	}
	if cfg.MaxAttempts <= 0 || cfg.MaxAttempts > 10 {
		cfg.MaxAttempts = 3
	}
	if cfg.JobTimeout <= 0 || cfg.JobTimeout >= defaultInferenceClaimLease {
		cfg.JobTimeout = 10 * time.Second
	}
	return &InferenceWorker{cfg: cfg}, nil
}

// ProcessResult summarizes one ProcessOnce batch execution.
type ProcessResult struct {
	Claimed   int
	Completed int
	Cancelled int
	Failed    int
}

// ProcessOnce claims and processes up to BatchSize pending (or stale-lease dispatched)
// outbox jobs one at a time (just-in-time claim so no queued job can outlive its lease; R-02).
// Persistence transition errors are aggregated and returned (F-02).
func (w *InferenceWorker) ProcessOnce(ctx context.Context) (ProcessResult, error) {
	var res ProcessResult
	var errs []error
	for i := 0; i < w.cfg.BatchSize; i++ {
		jobs, err := w.cfg.Store.ClaimPendingInference(ctx, 1, w.cfg.MaxAttempts)
		if err != nil {
			errs = append(errs, err)
			break
		}
		if len(jobs) == 0 {
			break
		}
		job := jobs[0]
		res.Claimed++
		// Pre-inference authorization, policy, and expiry recheck.
		jctx, err := w.cfg.Store.VerifyInferenceAllowed(ctx, job.EventPK)
		if err != nil {
			var ee *EventError
			if !errors.As(err, &ee) {
				// Transient/internal error: retry via FailInferenceJob instead of cancelling (F-001).
				if fErr := w.cfg.Store.FailInferenceJob(ctx, job.EventPK, job.ClaimGen, w.cfg.MaxAttempts); fErr != nil {
					if !errors.Is(fErr, ErrStaleClaim) {
						errs = append(errs, fErr)
					}
					continue
				}
				res.Failed++
				continue
			}
			if cErr := w.cfg.Store.CancelInferenceJob(ctx, job.EventPK, job.ClaimGen, ee.Code); cErr != nil {
				if !errors.Is(cErr, ErrStaleClaim) {
					errs = append(errs, cErr)
				}
				continue
			}
			res.Cancelled++
			continue
		}
		jpeg, err := w.cfg.Snapshots.Get(ctx, jctx.FinalKey)
		if err != nil {
			if fErr := w.cfg.Store.FailInferenceJob(ctx, job.EventPK, job.ClaimGen, w.cfg.MaxAttempts); fErr != nil {
				if !errors.Is(fErr, ErrStaleClaim) {
					errs = append(errs, fErr)
				}
				continue
			}
			res.Failed++
			continue
		}
		jobCtx, cancel := context.WithTimeout(ctx, w.cfg.JobTimeout)
		dets, err := w.cfg.Backend.Detect(jobCtx, jpeg, jctx.Width, jctx.Height)
		cancel()
		if err != nil {
			if fErr := w.cfg.Store.FailInferenceJob(ctx, job.EventPK, job.ClaimGen, w.cfg.MaxAttempts); fErr != nil {
				if !errors.Is(fErr, ErrStaleClaim) {
					errs = append(errs, fErr)
				}
				continue
			}
			res.Failed++
			continue
		}
		// Normalize, validate against authoritative snapshot dimensions (F05), and inherit exact expires_at.
		validated := make([]Detection, 0, len(dets))
		invalidBackendOutput := false
		for _, d := range dets {
			d.ExpiresAt = jctx.ExpiresAt
			if d.ReferenceWidth == 0 {
				d.ReferenceWidth = jctx.Width
			}
			if d.ReferenceHeight == 0 {
				d.ReferenceHeight = jctx.Height
			}
			if d.CoordinateSpace == "" {
				d.CoordinateSpace = CoordinateSpaceRedactedSnapshot
			}
			if !d.Valid() || d.ReferenceWidth != jctx.Width || d.ReferenceHeight != jctx.Height {
				invalidBackendOutput = true
				break
			}
			validated = append(validated, d)
		}
		if invalidBackendOutput {
			if fErr := w.cfg.Store.FailInferenceJob(ctx, job.EventPK, job.ClaimGen, w.cfg.MaxAttempts); fErr != nil {
				if !errors.Is(fErr, ErrStaleClaim) {
					errs = append(errs, fErr)
				}
				continue
			}
			res.Failed++
			continue
		}
		// Post-inference serialized recheck inside CompleteInferenceJob:
		// discards detections if claim was superseded, revoked, policy-bumped, or expired mid-job.
		// Generic/transient store errors retry via FailInferenceJob instead of terminally cancelling (F-001).
		if err := w.cfg.Store.CompleteInferenceJob(ctx, job.EventPK, job.ClaimGen, validated); err != nil {
			if errors.Is(err, ErrStaleClaim) {
				continue
			}
			var ee *EventError
			if !errors.As(err, &ee) {
				if fErr := w.cfg.Store.FailInferenceJob(ctx, job.EventPK, job.ClaimGen, w.cfg.MaxAttempts); fErr != nil {
					if !errors.Is(fErr, ErrStaleClaim) {
						errs = append(errs, fErr)
					}
					continue
				}
				res.Failed++
				continue
			}
			if cErr := w.cfg.Store.CancelInferenceJob(ctx, job.EventPK, job.ClaimGen, ee.Code); cErr != nil {
				if !errors.Is(cErr, ErrStaleClaim) {
					errs = append(errs, cErr)
				}
				continue
			}
			res.Cancelled++
			continue
		}
		res.Completed++
	}
	return res, errors.Join(errs...)
}

// Run executes ProcessOnce on the configured poll interval until ctx is cancelled.
// Optional onResult and onErr callbacks observe outcomes without crashing the host process.
func (w *InferenceWorker) Run(ctx context.Context, interval time.Duration, onResult func(ProcessResult), onErr func(error)) {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			res, err := w.ProcessOnce(ctx)
			if err != nil && onErr != nil {
				onErr(err)
			}
			if onResult != nil && (res.Claimed > 0 || res.Completed > 0 || res.Cancelled > 0 || res.Failed > 0) {
				onResult(res)
			}
		}
	}
}
