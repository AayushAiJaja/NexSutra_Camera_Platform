package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	onvifadapter "isp_management_abstraction/internal/camera/adapters/onvif"
	virtualcameralabadapter "isp_management_abstraction/internal/camera/adapters/virtualcameralab"
	"isp_management_abstraction/internal/camera/api"
	"isp_management_abstraction/internal/camera/catalog"
	"isp_management_abstraction/internal/camera/connectivity"
	"isp_management_abstraction/internal/camera/gateway"
	"isp_management_abstraction/internal/camera/connectivity/postgresstore"
	"isp_management_abstraction/internal/camera/identity"
	identitypostgres "isp_management_abstraction/internal/camera/identity/postgresstore"
	"isp_management_abstraction/internal/camera/media"
	"isp_management_abstraction/internal/camera/ownership"
	ownershippostgres "isp_management_abstraction/internal/camera/ownership/postgresstore"
	"isp_management_abstraction/internal/camera/signaling"
	"isp_management_abstraction/internal/camera/virtualcamera"
	"isp_management_abstraction/internal/config"
	"isp_management_abstraction/internal/domain"
	"isp_management_abstraction/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://127.0.0.1:8080/readyz")
		if err != nil {
			os.Exit(1)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("camera platform stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadFor(config.ModeCamera)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}))
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var oidcProvider identity.Provider
	if cfg.CameraAuth.Profile == identity.ProfileSecure {
		provider, providerErr := identity.NewOIDCProvider(ctx, cfg.CameraAuth)
		if providerErr != nil {
			return providerErr
		}
		oidcProvider = provider
	}

	onvifTimeout, _ := time.ParseDuration(cfg.ONVIFTimeout)
	onvifConfigs := make([]onvifadapter.DeviceConfig, 0, len(cfg.ONVIFCameras))
	for _, camera := range cfg.ONVIFCameras {
		onvifConfigs = append(onvifConfigs, onvifadapter.DeviceConfig{Key: camera.Key, Label: camera.Label, CanonicalID: camera.CanonicalID, Endpoint: camera.Endpoint, Username: camera.Username, Password: camera.Password, Source: domain.SourceSystem{ID: domain.SourceSystemID(camera.SourceSystemID), Name: camera.SourceSystemName, Type: domain.SourceCamera, Deployment: cfg.Environment, Adapter: domain.AdapterReference{Type: "onvif", Version: "read-only-1"}, Availability: domain.SourceAvailabilityUnknown}})
	}
	cameraAdapter, err := onvifadapter.NewAdapter(onvifConfigs, onvifTimeout)
	if err != nil {
		return errors.New("configure camera read adapter failed")
	}
	providers := make([]cameras.Provider, 0, 3)
	providers = append(providers, cameraAdapter)
	secureDeviceMode := cfg.Environment != "development" || cfg.CameraAuth.Profile == identity.ProfileSecure
	var provisions []cameraconnectivity.Provision
	if secureDeviceMode {
		if strings.TrimSpace(os.Getenv("CAMERA_DEVICE_PROVISIONING_JSON")) != "" {
			return errors.New("static camera device provisioning is allowed only in development")
		}
	} else {
		provisions, err = cameraconnectivity.ParseProvisions(os.Getenv("CAMERA_DEVICE_PROVISIONING_JSON"))
		if err != nil {
			return err
		}
	}
	var credentialPool *pgxpool.Pool
	var credentialStore cameraconnectivity.CredentialStore
	var credentialAdminAuthorizer cameraconnectivity.DeviceCredentialAdminAuthorizer
	var bffSessionStore identity.SessionStore
	usePersistentCredentialStore := cfg.DatabaseURL != "" && !(cfg.Environment == "development" && len(provisions) > 0)
	if usePersistentCredentialStore {
		credentialPool, err = postgres.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return errors.New("connect to camera credential PostgreSQL failed")
		}
		defer credentialPool.Close()
		if err := postgres.Migrate(ctx, credentialPool, cfg.MigrationsDir); err != nil {
			return errors.New("apply camera credential PostgreSQL migrations failed")
		}
		credentialStore, err = postgresstore.New(credentialPool)
		if err != nil {
			return errors.New("configure camera credential store failed")
		}
	}
	if secureDeviceMode && credentialStore == nil {
		return errors.New("secure camera device credentials require DATABASE_URL")
	}
	if credentialStore != nil && strings.TrimSpace(os.Getenv("CAMERA_DEVICE_ADMIN_TOKEN")) != "" {
		credentialAdminAuthorizer, err = newDeviceCredentialAdminAuthorizer(os.Getenv("CAMERA_DEVICE_ADMIN_TOKEN"), os.Getenv("CAMERA_DEVICE_ADMIN_ALLOWED_CIDRS"))
		if err != nil {
			return errors.New("configure camera device credential administration failed")
		}
	}
	if secureDeviceMode && credentialAdminAuthorizer == nil {
		return errors.New("secure camera device credentials require CAMERA_DEVICE_ADMIN_TOKEN and CAMERA_DEVICE_ADMIN_ALLOWED_CIDRS")
	}
	if cfg.CameraAuth.Profile == identity.ProfileSecure {
		if credentialPool == nil {
			return errors.New("secure camera BFF sessions require DATABASE_URL")
		}
		if len(cfg.CameraAuth.SessionEncryptionKey) != 32 {
			return errors.New("secure camera BFF sessions require CAMERA_BFF_SESSION_ENCRYPTION_KEY")
		}
		bffSessionStore, err = identitypostgres.New(credentialPool, cfg.CameraAuth.SessionEncryptionKey)
		if err != nil {
			return errors.New("configure persistent camera BFF session store failed")
		}
	}
	deviceEnvironment := cfg.Environment
	if secureDeviceMode && strings.EqualFold(deviceEnvironment, "development") {
		deviceEnvironment = "secure"
	}
	deviceServer, deviceListener, err := cameraconnectivity.FromEnvironmentWithCredentialStore(deviceEnvironment, provisions, credentialStore, credentialAdminAuthorizer)
	if err != nil {
		return err
	}
	var ownershipStore ownership.Store
	if cfg.CameraAuth.Profile == identity.ProfileSecure {
		if credentialPool == nil {
			return errors.New("secure camera ownership requires DATABASE_URL")
		}
		ownershipStore, err = ownershippostgres.New(credentialPool)
		if err != nil {
			return errors.New("configure persistent camera ownership store failed")
		}
		deviceServer.SetClaimSecretProvisioner(claimSecretProvisioner{store: ownershipStore})
	}
	var fallbackControl cameraapi.ControlService
	var labControl cameraapi.ControlService
	if cfg.CameraControlServiceURL != "" {
		var catalog *virtualcamera.Catalog
		if len(cfg.VirtualCameraCatalog) > 0 {
			entries := make([]virtualcamera.Entry, 0, len(cfg.VirtualCameraCatalog))
			for _, entry := range cfg.VirtualCameraCatalog {
				entries = append(entries, virtualcamera.Entry{CameraID: entry.CameraID, Model: entry.Model, ProfileID: entry.ProfileID})
			}
			catalog, err = virtualcamera.NewCatalogEntries(entries)
			if err != nil {
				return errors.New("configure static virtual camera catalog failed")
			}
		} else {
			catalog = virtualcamera.NewCatalog(cfg.VirtualCameraID, cfg.VirtualCameraModel, cfg.VirtualCameraProfileID)
		}
		providers = append(providers, catalog)
		controlClient, clientErr := cameralink.NewClient(cfg.CameraControlServiceURL, cfg.CameraControlToken)
		err = clientErr
		if err != nil {
			return errors.New("configure camera control bridge failed")
		}
		fallbackControl = cameralink.NewAPIClient(controlClient)
	}
	if cfg.VirtualCameraLabURL != "" {
		source := domain.SourceSystem{ID: domain.SourceSystemID(cfg.VirtualCameraLabSourceID), Name: cfg.VirtualCameraLabSourceName, Type: domain.SourceCamera, Deployment: cfg.Environment, Adapter: domain.AdapterReference{Type: "virtual-camera-lab", Version: "1"}, Availability: domain.SourceAvailabilityUnknown}
		timeout, _ := time.ParseDuration(cfg.VirtualCameraLabTimeout)
		labAdapter, adapterErr := virtualcameralabadapter.New(cfg.VirtualCameraLabURL, cfg.VirtualCameraLabToken, source, timeout)
		if adapterErr != nil {
			return errors.New("configure virtual camera lab adapter failed")
		}
		providers = append(providers, labAdapter)
		labControl = labAdapter
	}
	var provider cameras.Provider = cameraAdapter
	if len(providers) > 1 {
		provider, err = cameras.NewCompositeProvider(providers...)
		if err != nil {
			return errors.New("configure camera sources failed")
		}
	}
	control, err := buildCameraControlRouter(cfg.Environment, fallbackControl, labControl, cfg.VirtualCameraLabIDs, deviceServer, provisions)
	if err != nil {
		return errors.New("configure camera control routing failed")
	}
	cameraService, err := cameras.NewService(provider)
	if err != nil {
		return errors.New("configure camera read service failed")
	}
	ttl, _ := time.ParseDuration(cfg.MediaSessionTTL)
	mappings := make([]media.Mapping, 0, len(cfg.MediaSessionMappings))
	for _, item := range cfg.MediaSessionMappings {
		mappings = append(mappings, media.Mapping{CameraID: domain.CameraID(item.CameraID), ProfileID: domain.CameraProfileID(item.ProfileID), Path: item.Path, SourceLabel: item.SourceLabel, AllowedDemoSubscribers: item.AllowedDemoSubscribers, AudioEnabled: item.AudioEnabled})
	}
	mediaService, err := media.NewService(cameraService, cfg.MediaWebRTCBaseURL, ttl, mappings)
	if err != nil {
		return errors.New("configure camera media session service failed")
	}
	var reconcileMediaSessions func() error
	if cfg.MediaMTXAuthCallbackSecret != "" {
		kicker, kickerErr := media.NewHTTPWebRTCSessionKicker(cfg.MediaMTXAPIBaseURL, cfg.MediaMTXAPIUsername, cfg.MediaMTXAPIPassword, &http.Client{Timeout: 5 * time.Second})
		if kickerErr != nil {
			return errors.New("configure MediaMTX session termination failed")
		}
		mediaService.SetSessionTerminator(kicker)
		reconcileMediaSessions = func() error {
			recoveryCtx, cancelRecovery := context.WithTimeout(ctx, time.Minute)
			defer cancelRecovery()
			if err := kicker.ReconcileProtectedWebRTCSessions(recoveryCtx, mediaService.ProtectedPaths()); err != nil {
				return errors.New("reconcile protected MediaMTX sessions before serving camera API failed: " + err.Error())
			}
			return nil
		}
	}

	accessGrants := make([]cameraapi.AccessGrant, 0)
	devFixtures := make(map[string]identity.Principal)
	if cfg.CameraAuth.Profile != identity.ProfileSecure && cfg.Environment == "development" {
		for _, mapping := range cfg.MediaSessionMappings {
			for _, subscriberID := range mapping.AllowedDemoSubscribers {
				devFixtures[subscriberID] = identity.Principal{ID: subscriberID, Tenant: "development-fixture", Subject: subscriberID}
				accessGrants = append(accessGrants, cameraapi.AccessGrant{PrincipalID: subscriberID, TenantID: "development-fixture", CameraID: domain.CameraID(mapping.CameraID)})
			}
		}
	}
	var authorization cameraapi.AuthorizationPolicy
	if cfg.CameraAuth.Profile == identity.ProfileSecure {
		authorization, err = ownership.NewPolicy(ownershipStore)
	} else {
		authorization, err = cameraapi.NewConfiguredAccessPolicy(accessGrants)
	}
	if err != nil {
		return errors.New("configure camera authorization policy failed")
	}
	cameraHandler := cameraapi.NewHandlerWithOwnership(cameraService, mediaService, control, authorization, cameraapi.MediaMTXAuthConfig{CallbackSecret: cfg.MediaMTXAuthCallbackSecret, APIUsername: cfg.MediaMTXAPIUsername, APIPassword: cfg.MediaMTXAPIPassword, PublisherUsername: cfg.MediaMTXPublisherUsername, PublisherPassword: cfg.MediaMTXPublisherPassword}, ownershipStore)
	var apiHandler http.Handler = cameraHandler
	if oidcProvider != nil {
		apiHandler, err = identity.NewHandlerWithSessionLogout(cfg.CameraAuth, oidcProvider, bffSessionStore, apiHandler, func(ctx context.Context, _ identity.Principal, sessionID string) error {
			return cameraHandler.RevokeSessionMedia(ctx, sessionID)
		})
		if err != nil {
			return errors.New("configure protected camera API failed")
		}
	}
	if oidcProvider == nil && cfg.Environment == "development" && len(devFixtures) > 0 {
		apiHandler, err = identity.NewDevelopmentFixtureMiddleware(devFixtures, apiHandler)
		if err != nil {
			return errors.New("configure isolated camera development fixtures failed")
		}
	}
	gwRuntime, err := loadGatewayRuntime(credentialPool, logger, os.Getenv)
	if err != nil {
		return err
	}
	if gwRuntime != nil && gwRuntime.server != nil && gwRuntime.mediaAuth != nil {
		if activeChecker, ok := bffSessionStore.(interface {
			IsActive(context.Context, string, time.Time) (bool, error)
		}); ok {
			gwRuntime.mediaAuth.SetSessionValidator(func(checkCtx context.Context, bffSessionID string, now time.Time) bool {
				active, err := activeChecker.IsActive(checkCtx, bffSessionID, now)
				return err == nil && active
			})
		}
		cameraHandler.SetGatewayReadGrantIssuer(gwRuntime.subscriberReadGrantIssuer())
	}
	if cfg.MediaMTXAuthCallbackSecret != "" || (gwRuntime != nil && gwRuntime.mediaAuth != nil) {
		outer := http.NewServeMux()
		if cfg.MediaMTXAuthCallbackSecret != "" {
			outer.Handle("/internal/media/authorize", cameraHandler)
		}
		if gwRuntime != nil && gwRuntime.mediaAuth != nil {
			outer.Handle(gateway.GatewayMediaAuthRoute, gwRuntime.mediaAuth)
		}
		outer.Handle("/", apiHandler)
		apiHandler = outer
	}
	apiHandler = cameraapi.WithCORS(apiHandler, cfg.CORSAllowedOrigins)
	if deviceServer != nil && cfg.Environment == "development" {
		mux := http.NewServeMux()
		mux.Handle("/", apiHandler)
		if err := cameraconnectivity.RegisterLabRoutes(mux, cfg.Environment, os.Getenv("CAMERA_DEVICE_OPERATOR_TOKEN"), deviceServer); err != nil {
			return err
		}
		apiHandler = mux
	}
	var apiReady atomic.Bool
	server := &http.Server{Addr: cfg.HTTPAddress, Handler: startupGateHandler{next: apiHandler, ready: &apiReady}, ReadHeaderTimeout: 5 * time.Second}
	return serveCamera(ctx, server, deviceServer, deviceListener, gwRuntime, logger, cfg, func() error {
		if reconcileMediaSessions != nil {
			if err := reconcileMediaSessions(); err != nil {
				return err
			}
			go mediaService.RunMaintenance(ctx, 15*time.Second)
		}
		if err := gwRuntime.reconcileOnStartup(ctx, logger); err != nil {
			return err
		}
		apiReady.Store(true)
		return nil
	})
}

type startupGateHandler struct {
	next  http.Handler
	ready *atomic.Bool
}

func (h startupGateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.ready.Load() || r.URL.Path == "/internal/media/authorize" || r.URL.Path == gateway.GatewayMediaAuthRoute {
		h.next.ServeHTTP(w, r)
		return
	}
	http.Error(w, "camera platform startup recovery is in progress", http.StatusServiceUnavailable)
}

type claimSecretProvisioner struct{ store ownership.Store }

func (p claimSecretProvisioner) IssueCameraClaimSecret(ctx context.Context, cameraID, tenantID, actorID, reasonCode, correlationID string) (string, error) {
	secret, digest, err := ownership.NewClaimSecret()
	if err != nil {
		return "", err
	}
	err = p.store.Provision(ctx, ownership.Provisioning{CameraID: cameraID, TenantID: tenantID, ClaimSecretHash: digest, ActorID: actorID, ReasonCode: reasonCode, CorrelationID: correlationID, OccurredAt: time.Now().UTC()})
	if err != nil {
		return "", err
	}
	return secret, nil
}

func serveCamera(ctx context.Context, apiServer *http.Server, deviceServer *cameraconnectivity.Server, listener cameraconnectivity.ListenerConfig, gwRuntime *gatewayRuntime, logger *slog.Logger, cfg config.Config, startup func() error) error {
	serverErrors := make(chan error, 3)
	apiListener, err := net.Listen("tcp", apiServer.Addr)
	if err != nil {
		return err
	}
	go func() {
		logger.Info("camera platform listening", "address", cfg.HTTPAddress, "environment", cfg.Environment)
		if err := apiServer.Serve(apiListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()
	if startup != nil {
		if err := startup(); err != nil {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = apiServer.Shutdown(shutdownCtx)
			return err
		}
	}
	var deviceHTTP *http.Server
	if deviceServer != nil {
		deviceHTTP = &http.Server{Addr: listener.Address, Handler: deviceServer.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
		go func() {
			logger.Info("camera device endpoint listening", "address", listener.Address, "tls", listener.TLSCertFile != "")
			var err error
			if listener.TLSCertFile != "" && listener.TLSKeyFile != "" {
				err = deviceHTTP.ListenAndServeTLS(listener.TLSCertFile, listener.TLSKeyFile)
			} else {
				err = deviceHTTP.ListenAndServe()
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				serverErrors <- err
			}
		}()
	}
	var gwHTTP *http.Server
	if gwRuntime != nil {
		gwRuntime.startSessionAuthority(ctx)
		gwHTTP = gwRuntime.newHTTPServer()
		go func() {
			logger.Info("camera gateway mTLS endpoint listening", "address", gwRuntime.tlsAddr)
			if err := gwHTTP.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				serverErrors <- err
			}
		}()
	}
	select {
	case err := <-serverErrors:
		if gwRuntime != nil {
			gwRuntime.stopSessionAuthority()
		}
		if deviceServer != nil {
			deviceServer.Close()
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var shutdownErr error
		if gwHTTP != nil {
			if err := gwHTTP.Shutdown(shutdownCtx); err != nil {
				shutdownErr = err
			}
		}
		if gwRuntime != nil {
			gwRuntime.stopSessionAuthority()
		}
		if deviceHTTP != nil {
			if err := deviceHTTP.Shutdown(shutdownCtx); err != nil && shutdownErr == nil {
				shutdownErr = err
			}
			deviceServer.Close()
		}
		if err := apiServer.Shutdown(shutdownCtx); err != nil && shutdownErr == nil {
			shutdownErr = err
		}
		logger.Info("camera platform stopped")
		return shutdownErr
	}
}

func serve(ctx context.Context, server *http.Server, logger *slog.Logger, cfg config.Config) error {
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("camera platform listening", "address", cfg.HTTPAddress, "environment", cfg.Environment)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()
	select {
	case err := <-serverErrors:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		logger.Info("camera platform stopped")
		return nil
	}
}

func parseLevel(value string) slog.Level {
	switch value {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
