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
	"time"

	"isp_management_abstraction/internal/camera/gateway"

	"github.com/jackc/pgx/v5/pgxpool"
)

type gatewayRuntime struct {
	tlsAddr         string
	tlsConfig       *tls.Config
	server          *gateway.Server
	mediaAuth       *gateway.MediaAuthAuthority
	hasCtrl         bool
	stopAuthority   func()
	inferenceWorker *gateway.InferenceWorker
	stopInference   context.CancelFunc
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
		snapStore = gateway.NewMemorySnapshotStore()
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

func (g *gatewayRuntime) startSessionAuthority(ctx context.Context) {
	if g == nil || g.server == nil || g.stopAuthority != nil {
		return
	}
	g.stopAuthority = g.server.StartSessionAuthority(ctx)
	if g.inferenceWorker != nil && g.stopInference == nil {
		wCtx, wCancel := context.WithCancel(ctx)
		g.stopInference = wCancel
		log := g.logger
		go g.inferenceWorker.Run(wCtx, time.Second, nil, func(err error) {
			if log != nil {
				log.Warn("gateway inference worker error", "error", err.Error())
			}
		})
	}
}

func (g *gatewayRuntime) stopSessionAuthority() {
	if g == nil {
		return
	}
	if g.stopInference != nil {
		g.stopInference()
		g.stopInference = nil
	}
	if g.stopAuthority == nil {
		return
	}
	g.stopAuthority()
	g.stopAuthority = nil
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
