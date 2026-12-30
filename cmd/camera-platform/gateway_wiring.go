package main

import (
	"context"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	cameraapi "isp_management_abstraction/internal/camera/api"
	"isp_management_abstraction/internal/camera/gateway"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultAnalyticsSweepInterval = 30 * time.Second
	defaultWorkerShutdownTimeout  = 5 * time.Second
)

type gatewayRuntime struct {
	tlsAddr         string
	tlsConfig       *tls.Config
	server          *gateway.Server
	mediaAuth       *gateway.MediaAuthAuthority
	hasCtrl         bool
	stopAuthority   func()
	eventStore      gateway.EventStore
	snapStore       gateway.EventSnapshotStore
	sweepInterval   time.Duration
	inferenceWorker *gateway.InferenceWorker
	stopInference   context.CancelFunc
	bgWG            sync.WaitGroup
	logger          *slog.Logger
}

type gatewayAdminAuthAdapter struct {
	inner    *deviceCredentialAdminAuthorizer
	tenantID string
}

func (a gatewayAdminAuthAdapter) Authorize(r *http.Request) (gateway.AdminActor, error) {
	actorID, err := a.inner.AuthorizeDeviceCredentialAdmin(r.Context(), r)
	if err != nil {
		return gateway.AdminActor{}, err
	}
	return gateway.AdminActor{
		ActorID:  actorID,
		Role:     "platform_admin",
		TenantID: a.tenantID,
	}, nil
}

// loadGatewayRuntime initializes the optional WP1-C v0.4 Legacy Gateway runtime
// only when CAMERA_GATEWAY_ENABLED=true. When disabled, it returns (nil, nil) so
// native /device/v1/* behavior remains completely unchanged (LG-SR10).
func loadGatewayRuntime(pool *pgxpool.Pool, logger *slog.Logger, getenv func(string) string) (*gatewayRuntime, error) {
	if !strings.EqualFold(strings.TrimSpace(getenv("CAMERA_GATEWAY_ENABLED")), "true") {
		return nil, nil
	}
	if pool == nil {
		return nil, errors.New("CAMERA_GATEWAY_ENABLED=true requires DATABASE_URL")
	}
	tlsAddr := strings.TrimSpace(getenv("CAMERA_GATEWAY_TLS_ADDR"))
	srvCertFile := strings.TrimSpace(getenv("CAMERA_GATEWAY_SERVER_CERT_FILE"))
	srvKeyFile := strings.TrimSpace(getenv("CAMERA_GATEWAY_SERVER_KEY_FILE"))
	clientCAFile := strings.TrimSpace(getenv("CAMERA_GATEWAY_CLIENT_CA_FILE"))
	if tlsAddr == "" || srvCertFile == "" || srvKeyFile == "" || clientCAFile == "" {
		return nil, errors.New("gateway mTLS requires CAMERA_GATEWAY_TLS_ADDR, CAMERA_GATEWAY_SERVER_CERT_FILE, CAMERA_GATEWAY_SERVER_KEY_FILE, and CAMERA_GATEWAY_CLIENT_CA_FILE")
	}
	srvCert, err := tls.LoadX509KeyPair(srvCertFile, srvKeyFile)
	if err != nil {
		return nil, errors.New("load gateway server TLS keypair failed")
	}
	caPEM, err := os.ReadFile(clientCAFile)
	if err != nil {
		return nil, errors.New("read gateway client CA bundle failed")
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("parse gateway client CA bundle failed")
	}
	tlsCfg, err := gateway.BuildServerTLSConfig(srvCert, caPool)
	if err != nil {
		return nil, err
	}

	store, err := gateway.NewPostgresStore(pool)
	if err != nil {
		return nil, err
	}

	var signer *gateway.CertSigner
	signerCertFile := strings.TrimSpace(getenv("CAMERA_GATEWAY_SIGNER_CA_CERT_FILE"))
	signerKeyFile := strings.TrimSpace(getenv("CAMERA_GATEWAY_SIGNER_CA_KEY_FILE"))
	if signerCertFile != "" || signerKeyFile != "" {
		if signerCertFile == "" || signerKeyFile == "" {
			return nil, errors.New("both CAMERA_GATEWAY_SIGNER_CA_CERT_FILE and CAMERA_GATEWAY_SIGNER_CA_KEY_FILE are required")
		}
		signer, err = loadCertSigner(signerCertFile, signerKeyFile)
		if err != nil {
			return nil, err
		}
	}

	var adminAuth gateway.AdminAuthorizer
	if tok := getenv("CAMERA_GATEWAY_ADMIN_TOKEN"); strings.TrimSpace(tok) != "" {
		cidrs := getenv("CAMERA_GATEWAY_ADMIN_ALLOWED_CIDRS")
		tenantID := strings.TrimSpace(getenv("CAMERA_GATEWAY_ADMIN_TENANT_ID"))
		if tenantID == "" {
			return nil, errors.New("CAMERA_GATEWAY_ADMIN_TENANT_ID is required when CAMERA_GATEWAY_ADMIN_TOKEN is set")
		}
		inner, err := newDeviceCredentialAdminAuthorizer(tok, cidrs)
		if err != nil {
			return nil, errors.New("configure gateway admin authorizer failed")
		}
		adminAuth = gatewayAdminAuthAdapter{inner: inner, tenantID: tenantID}
	}

	var mediaAuth *gateway.MediaAuthAuthority
	var hasCtrl bool
	apiUser := strings.TrimSpace(getenv("CAMERA_GATEWAY_MEDIAMTX_API_USER"))
	apiPass := getenv("CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD")
	apiURL := strings.TrimSpace(getenv("CAMERA_GATEWAY_MEDIAMTX_API_URL"))
	authSecret := getenv("CAMERA_GATEWAY_MEDIA_AUTH_SECRET")
	if apiUser != "" || apiPass != "" || apiURL != "" || authSecret != "" {
		if apiUser == "" || apiPass == "" {
			return nil, errors.New("CAMERA_GATEWAY_MEDIAMTX_API_USER and CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD are required when gateway media auth is configured")
		}
		var ctrl gateway.MediaMTXControlClient
		if apiURL != "" {
			ctrl, err = gateway.NewHTTPControlClient(apiURL, apiUser, apiPass)
			if err != nil {
				return nil, err
			}
			hasCtrl = true
		}
		mediaAuth, err = gateway.NewMediaAuthAuthority(gateway.MediaAuthConfig{
			CallbackSecret: authSecret,
			APIUsername:    apiUser,
			APIPassword:    apiPass,
			ControlClient:  ctrl,
			OnEvent: func(ev gateway.SanitizedAuthEvent) {
				// Strictly sanitized: never logs query strings or tokens.
				logger.Info("gateway media auth", "action", ev.Action, "path", ev.Path, "session_id", ev.SessionID, "allowed", ev.Allowed, "reason", ev.Reason)
			},
			OnQuarantine: func(path, sessionID, reason string) {
				logger.Warn("gateway media path quarantined", "path", path, "session_id", sessionID, "reason", reason)
			},
		})
		if err != nil {
			return nil, err
		}
	}

	var revoker gateway.MediaRevoker
	var issuer gateway.MediaGrantIssuer
	if mediaAuth != nil {
		revoker = mediaAuth
		issuer = mediaAuth
	}
	analyticsEnabled := strings.EqualFold(strings.TrimSpace(getenv("CAMERA_ANALYTICS_ENABLED")), "true")
	var eventStore gateway.EventStore
	var snapStore gateway.EventSnapshotStore
	var infWorker *gateway.InferenceWorker
	if analyticsEnabled {
		pgEvents := gateway.NewPostgresEventStore(pool)
		eventStore = pgEvents
		// CP02: MemorySnapshotStore is restricted to single-instance synthetic dev mode.
		// Production multi-instance / restart-durable deployments require a durable EventSnapshotStore.
		snapStore = gateway.NewMemorySnapshotStore()
		logger.Warn("gateway analytics enabled with single-instance in-memory snapshot store (synthetic dev mode only)")
		// Synthetic dev worker loop is strictly opt-in via CAMERA_ANALYTICS_SYNTHETIC_BACKEND=true.
		if strings.EqualFold(strings.TrimSpace(getenv("CAMERA_ANALYTICS_SYNTHETIC_BACKEND")), "true") {
			w, wErr := gateway.NewInferenceWorker(gateway.InferenceWorkerConfig{
				Store:     pgEvents,
				Snapshots: snapStore,
				Backend:   &gateway.SyntheticInferenceBackend{},
			})
			if wErr != nil {
				return nil, wErr
			}
			infWorker = w
		}
	}
	if mediaAuth != nil {
		mediaAuth.SetBindingIdentityValidator(func(gatewayID, childID, bindingID string, revision int64) bool {
			checkCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			bindings, err := store.ListActiveBindings(checkCtx, gatewayID)
			if err != nil {
				return false
			}
			for _, b := range bindings {
				if b.ChildID == childID && b.BindingID == bindingID && b.BindingRevision == revision {
					return true
				}
			}
			return false
		})
		mediaAuth.SetBindingValidator(func(gatewayID, childID string, revision int64) bool {
			checkCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			bindings, err := store.ListActiveBindings(checkCtx, gatewayID)
			if err != nil {
				return false
			}
			for _, b := range bindings {
				if b.ChildID == childID && b.BindingRevision == revision {
					return true
				}
			}
			return false
		})
	}
	gwServer, err := gateway.NewServer(gateway.Config{
		Store:            store,
		EventStore:       eventStore,
		SnapshotStore:    snapStore,
		AnalyticsEnabled: analyticsEnabled,
		CertSigner:       signer,
		AdminAuthorizer:  adminAuth,
		MediaRevoker:     revoker,
		MediaGrantIssuer: issuer,
		WHIPEndpointID:   strings.TrimSpace(getenv("CAMERA_GATEWAY_WHIP_ENDPOINT_ID")),
	})
	if err != nil {
		return nil, err
	}
	return &gatewayRuntime{
		tlsAddr:         tlsAddr,
		tlsConfig:       tlsCfg,
		server:          gwServer,
		mediaAuth:       mediaAuth,
		hasCtrl:         hasCtrl,
		eventStore:      eventStore,
		snapStore:       snapStore,
		sweepInterval:   defaultAnalyticsSweepInterval,
		inferenceWorker: infWorker,
		logger:          logger,
	}, nil
}

func loadCertSigner(certFile, keyFile string) (*gateway.CertSigner, error) {
	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		return nil, errors.New("read gateway signer CA cert failed")
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return nil, errors.New("decode gateway signer CA cert failed")
	}
	caCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, errors.New("parse gateway signer CA cert failed")
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, errors.New("load gateway signer CA keypair failed")
	}
	signer, ok := pair.PrivateKey.(crypto.Signer)
	if !ok {
		return nil, errors.New("gateway signer CA key does not implement crypto.Signer")
	}
	return gateway.NewCertSigner(caCert, signer)
}

func (g *gatewayRuntime) reconcileOnStartup(ctx context.Context, logger *slog.Logger) error {
	if g == nil || g.mediaAuth == nil || !g.hasCtrl {
		return nil
	}
	kicked, err := g.mediaAuth.ReconcileOrphans(ctx)
	if err != nil {
		return err
	}
	if kicked > 0 {
		logger.Info("gateway media orphan sessions reconciled", "kicked", kicked)
	}
	return nil
}

func sanitizedWorkerErrorClass(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, gateway.ErrStaleClaim):
		return "stale_claim"
	case errors.Is(err, gateway.ErrNotFound):
		return "not_found"
	default:
		return "store_error"
	}
}

func (g *gatewayRuntime) runAnalyticsSweeper(ctx context.Context) {
	defer g.bgWG.Done()
	interval := g.sweepInterval
	if interval <= 0 {
		interval = defaultAnalyticsSweepInterval
	}
	runSweep := func() {
		sCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		res, err := g.eventStore.SweepExpiredAndOrphans(sCtx, g.snapStore)
		cancel()
		if err != nil {
			if g.logger != nil && ctx.Err() == nil {
				g.logger.Warn("gateway analytics sweeper error", "error_class", sanitizedWorkerErrorClass(err))
			}
			return
		}
		if g.logger != nil && (res.OrphanedAttempts > 0 || res.RecoveredObjects > 0 || res.DeletedObjects > 0) {
			g.logger.Info("gateway analytics sweep complete",
				"orphaned_attempts", res.OrphanedAttempts,
				"recovered_objects", res.RecoveredObjects,
				"deleted_objects", res.DeletedObjects,
			)
		}
	}
	// CP01: Immediate startup recovery pass before entering periodic ticker.
	runSweep()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runSweep()
		}
	}
}

func (g *gatewayRuntime) startSessionAuthority(ctx context.Context) {
	if g == nil || g.server == nil || g.stopAuthority != nil {
		return
	}
	g.stopAuthority = g.server.StartSessionAuthority(ctx)
	if g.stopInference != nil {
		return
	}
	bgCtx, bgCancel := context.WithCancel(ctx)
	started := false
	// CP01: Run periodic retention/orphan sweeper whenever analytics is enabled
	// (independent of synthetic inference worker activation).
	if g.eventStore != nil && g.snapStore != nil {
		started = true
		g.bgWG.Add(1)
		go g.runAnalyticsSweeper(bgCtx)
	}
	if g.inferenceWorker != nil {
		started = true
		log := g.logger
		g.bgWG.Add(1)
		go func() {
			defer g.bgWG.Done()
			g.inferenceWorker.Run(bgCtx, time.Second, func(res gateway.ProcessResult) {
				if log != nil {
					log.Info("gateway inference batch",
						"claimed", res.Claimed,
						"completed", res.Completed,
						"cancelled", res.Cancelled,
						"failed", res.Failed,
					)
				}
			}, func(err error) {
				if log != nil && bgCtx.Err() == nil {
					log.Warn("gateway inference worker error", "error_class", sanitizedWorkerErrorClass(err))
				}
			})
		}()
	}
	if g.mediaAuth != nil {
		started = true
		g.bgWG.Add(1)
		go func() {
			defer g.bgWG.Done()
			g.mediaAuth.RunExpirySweeper(bgCtx, 15*time.Second)
		}()
	}
	if started {
		g.stopInference = bgCancel
	} else {
		bgCancel()
	}
}

func (g *gatewayRuntime) stopSessionAuthority() {
	if g == nil {
		return
	}
	if g.stopInference != nil {
		g.stopInference()
		g.stopInference = nil
		// CP03: Bounded wait so background worker/sweeper goroutines exit before return.
		done := make(chan struct{})
		go func() {
			g.bgWG.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(defaultWorkerShutdownTimeout):
			if g.logger != nil {
				g.logger.Warn("gateway analytics background shutdown timed out")
			}
		}
	}
	if g.stopAuthority == nil {
		return
	}
	g.stopAuthority()
	g.stopAuthority = nil
}

type gatewaySubscriberReadGrantAdapter struct {
	server    *gateway.Server
	mediaAuth *gateway.MediaAuthAuthority
}

func (a gatewaySubscriberReadGrantAdapter) IssueSubscriberReadGrant(ctx context.Context, tenantID, cameraID, principalID, bffSessionID string, req cameraapi.GatewayReadGrantRequest) (cameraapi.GatewayReadGrantResponse, error) {
	grant, err := a.server.IssueReadGrantForTenant(ctx, tenantID, cameraID, req.GatewayID, req.ChildID, req.ProfileID, req.StreamID, principalID, bffSessionID, req.TTLSeconds)
	if err != nil {
		var grantErr gateway.ReadGrantError
		if errors.As(err, &grantErr) {
			return cameraapi.GatewayReadGrantResponse{}, cameraapi.GatewayReadGrantError{
				Status: grantErr.Status,
				Code:   grantErr.Code,
			}
		}
		return cameraapi.GatewayReadGrantResponse{}, err
	}
	return cameraapi.GatewayReadGrantResponse{
		GrantID:   grant.GrantID,
		Token:     grant.Token,
		Path:      grant.Path,
		ExpiresAt: grant.ExpiresAt,
	}, nil
}

func (a gatewaySubscriberReadGrantAdapter) RevokeGrant(ctx context.Context, grantID string) error {
	if a.mediaAuth == nil {
		return nil
	}
	return a.mediaAuth.RevokeGrant(ctx, grantID)
}

func (a gatewaySubscriberReadGrantAdapter) RevokeByBFFSession(ctx context.Context, bffSessionID string) error {
	if a.mediaAuth == nil {
		return nil
	}
	return a.mediaAuth.RevokeByBFFSession(ctx, bffSessionID)
}

func (a gatewaySubscriberReadGrantAdapter) RevokeByPrincipalCamera(ctx context.Context, principalID, tenantID, cameraID string) error {
	if a.mediaAuth == nil {
		return nil
	}
	return a.mediaAuth.RevokeByPrincipalCamera(ctx, principalID, tenantID, cameraID)
}

func (g *gatewayRuntime) subscriberReadGrantIssuer() cameraapi.GatewayReadGrantIssuer {
	if g == nil || g.server == nil || g.mediaAuth == nil || !g.mediaAuth.HasControlClient() {
		return nil
	}
	return gatewaySubscriberReadGrantAdapter{server: g.server, mediaAuth: g.mediaAuth}
}

func (g *gatewayRuntime) newHTTPServer() *http.Server {
	return &http.Server{
		Addr:              g.tlsAddr,
		Handler:           g.server.Handler(),
		TLSConfig:         g.tlsConfig,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
