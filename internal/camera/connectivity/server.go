package cameraconnectivity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

var (
	ErrUnauthorized = errors.New("device authentication failed")
	ErrUnavailable  = errors.New("camera device is disconnected")
	ErrForbidden    = errors.New("device command is not authorized")
	ErrDuplicate    = errors.New("duplicate device session")
)

type Provision struct {
	DeviceID          string   `json:"device_id"`
	CameraID          string   `json:"camera_id"`
	Credential        string   `json:"enrollment_credential"`
	ExpiresAt         string   `json:"expires_at,omitempty"`
	Revoked           bool     `json:"revoked,omitempty"`
	AllowedCommands   []string `json:"allowed_commands"`
	credentialHash    [32]byte
	credentialVersion uint64
}

// CredentialRecord is the durable device authentication authority. CredentialHash
// is SHA-256 of the randomly generated bearer credential; plaintext is never
// passed to or returned from CredentialStore. A zero ExpiresAt means no expiry.
type CredentialRecord struct {
	DeviceID        string
	CameraID        string
	CredentialHash  [32]byte
	ExpiresAt       time.Time
	RevokedAt       *time.Time
	AllowedCommands []string
	Version         uint64
}

// CredentialAuditEvent contains metadata only. Stores must commit the event in
// the same transaction as its corresponding credential mutation.
type CredentialAuditEvent struct {
	ActorID           string
	DeviceID          string
	Action            string
	CredentialVersion uint64
	ReasonCode        string
	CorrelationID     string
	OccurredAt        time.Time
}

// CredentialStore provides the persistent authentication authority. Create,
// Rotate, and Revoke must atomically persist their state change and audit event.
// Rotate and Revoke must compare the expected version and fail on mismatch.
type CredentialStore interface {
	List(context.Context) ([]CredentialRecord, error)
	Get(context.Context, string) (CredentialRecord, bool, error)
	Create(context.Context, CredentialRecord, CredentialAuditEvent) error
	Rotate(context.Context, string, uint64, [32]byte, time.Time, CredentialAuditEvent) (CredentialRecord, error)
	Revoke(context.Context, string, uint64, CredentialAuditEvent) (CredentialRecord, error)
}

// DeviceCredentialAdminAuthorizer must authenticate and authorize an operator
// request, returning its verified server-side actor identity. Returning an
// empty actor or an error denies the operation.
type DeviceCredentialAdminAuthorizer interface {
	AuthorizeDeviceCredentialAdmin(context.Context, *http.Request) (string, error)
}

// ClaimSecretProvisioner creates a one-time subscriber claim proof for an
// already provisioned camera. The plaintext is returned exactly once to the
// authenticated operator; implementations persist only its digest.
type ClaimSecretProvisioner interface {
	IssueCameraClaimSecret(context.Context, string, string, string, string, string) (string, error)
}

type Options struct {
	Environment              string
	AllowInsecureDevelopment bool
	TLSCertFile              string
	TLSKeyFile               string
	HeartbeatTimeout         time.Duration
	TicketTTL                time.Duration
	CommandTimeout           time.Duration
	MaxDevices               int
}

type ListenerConfig struct {
	Address     string
	TLSCertFile string
	TLSKeyFile  string
}

func FromEnvironment(environment string, provisions []Provision) (*Server, ListenerConfig, error) {
	return FromEnvironmentWithCredentialStore(environment, provisions, nil, nil)
}

// FromEnvironmentWithCredentialStore configures the same HTTPS/WSS listener
// as FromEnvironment while using a durable credential authority. Static
// plaintext provisions are prohibited when a store is supplied.
func FromEnvironmentWithCredentialStore(environment string, provisions []Provision, store CredentialStore, authorizer DeviceCredentialAdminAuthorizer) (*Server, ListenerConfig, error) {
	if store != nil && len(provisions) > 0 {
		return nil, ListenerConfig{}, errors.New("static device credentials cannot be combined with persistent credential storage")
	}
	if len(provisions) == 0 && store == nil {
		return nil, ListenerConfig{}, nil
	}
	allow := false
	if raw := strings.TrimSpace(os.Getenv("CAMERA_DEVICE_ALLOW_INSECURE")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, ListenerConfig{}, errors.New("CAMERA_DEVICE_ALLOW_INSECURE must be true or false")
		}
		allow = parsed
	}
	cert, key := strings.TrimSpace(os.Getenv("CAMERA_DEVICE_TLS_CERT_FILE")), strings.TrimSpace(os.Getenv("CAMERA_DEVICE_TLS_KEY_FILE"))
	parseDuration := func(name string, fallback time.Duration) (time.Duration, error) {
		raw := strings.TrimSpace(os.Getenv(name))
		if raw == "" {
			return fallback, nil
		}
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return 0, errors.New(name + " must be a positive duration")
		}
		return d, nil
	}
	heartbeat, err := parseDuration("CAMERA_DEVICE_HEARTBEAT_TIMEOUT", 45*time.Second)
	if err != nil {
		return nil, ListenerConfig{}, err
	}
	ticketTTL, err := parseDuration("CAMERA_DEVICE_TICKET_TTL", 60*time.Second)
	if err != nil {
		return nil, ListenerConfig{}, err
	}
	commandTimeout, err := parseDuration("CAMERA_DEVICE_COMMAND_TIMEOUT", 10*time.Second)
	if err != nil {
		return nil, ListenerConfig{}, err
	}
	options := Options{Environment: environment, AllowInsecureDevelopment: allow, TLSCertFile: cert, TLSKeyFile: key, HeartbeatTimeout: heartbeat, TicketTTL: ticketTTL, CommandTimeout: commandTimeout, MaxDevices: 128}
	var server *Server
	if store != nil {
		server, err = NewServerWithCredentialStore(options, store, authorizer)
	} else {
		server, err = NewServer(provisions, options)
	}
	return server, ListenerConfig{Address: envOr("CAMERA_DEVICE_ADDR", ":8097"), TLSCertFile: cert, TLSKeyFile: key}, err
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

type Server struct {
	provisions       map[string]Provision
	credentialStore  CredentialStore
	adminAuthorizer  DeviceCredentialAdminAuthorizer
	claimProvisioner ClaimSecretProvisioner
	options          Options
	mu               sync.RWMutex
	lifecycleMu      sync.RWMutex
	replayMu         sync.Mutex
	sessions         map[string]*deviceSession
	tickets          map[[32]byte]ticket
	latest           map[string]observation
	usedCommands     map[string]map[string]time.Time
	commandWrite     func(context.Context, *deviceSession, []byte) error
	// stateEventObserver is an unexported, test-only request-window observer.
	// It remains nil in application construction and cannot be configured over
	// the network. Tests use it to detect transient ticket/session mutations
	// that before/after snapshots alone could miss.
	stateEventObserver func(kind, deviceID string)
}

func (s *Server) observeStateEvent(kind, deviceID string) {
	if observer := s.stateEventObserver; observer != nil {
		observer(kind, deviceID)
	}
}

func (s *Server) SetClaimSecretProvisioner(provisioner ClaimSecretProvisioner) {
	s.claimProvisioner = provisioner
}

type observation struct {
	lastSeen time.Time
	payload  json.RawMessage
}

type ticket struct {
	deviceID string
	version  uint64
	expires  time.Time
}
type pending struct {
	command      string
	state        commandState
	acknowledged bool
	early        []Envelope
	done         chan struct{}
	terminal     bool
	outcome      commandOutcome
}

type commandState uint8

const (
	commandRegistered commandState = iota
	commandWriting
	commandDispatched
)

type commandOutcome struct {
	raw json.RawMessage
	err error
}

type deviceSession struct {
	provision    Provision
	conn         *websocket.Conn
	ctx          context.Context
	cancel       context.CancelFunc
	writeGate    chan struct{}
	mu           sync.Mutex
	pending      map[string]*pending
	lastSeen     time.Time
	lastPayload  json.RawMessage
	hasHeartbeat bool
	closed       bool
}

func ParseProvisions(raw string) ([]Provision, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if len(raw) > 1<<20 {
		return nil, errors.New("camera device provisioning exceeds the size limit")
	}
	var items []Provision
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&items); err != nil {
		return nil, errors.New("camera device provisioning must be a JSON array")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("camera device provisioning must contain one JSON value")
	}
	seenDevice, seenCamera, seenCredential := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := range items {
		p := &items[i]
		p.DeviceID, p.CameraID, p.Credential = strings.TrimSpace(p.DeviceID), strings.TrimSpace(p.CameraID), strings.TrimSpace(p.Credential)
		if !safeIdentifier(p.DeviceID) || !safeIdentifier(p.CameraID) || !validProvisionCredential(p.Credential) || seenDevice[p.DeviceID] || seenCamera[p.CameraID] || seenCredential[p.Credential] {
			return nil, errors.New("each camera device requires unique device and camera identities and a credential of at least 24 characters")
		}
		if p.ExpiresAt != "" {
			if _, err := time.Parse(time.RFC3339, p.ExpiresAt); err != nil {
				return nil, errors.New("camera enrollment credential has an invalid expiry")
			}
		}
		if len(p.AllowedCommands) == 0 || len(p.AllowedCommands) > 5 {
			return nil, errors.New("each device requires an explicit bounded command allowlist")
		}
		commands := map[string]bool{}
		for _, command := range p.AllowedCommands {
			if !supportedCommand(command) || commands[command] {
				return nil, errors.New("device command allowlist contains an unsupported or duplicate command")
			}
			commands[command] = true
		}
		seenDevice[p.DeviceID], seenCamera[p.CameraID], seenCredential[p.Credential] = true, true, true
	}
	return items, nil
}

func NewServer(provisions []Provision, options Options) (*Server, error) {
	if options.Environment == "" {
		return nil, errors.New("camera device environment is required")
	}
	if options.Environment != "development" && len(provisions) > 0 {
		return nil, errors.New("static device credentials are allowed only in development; configure a persistent credential store")
	}
	if options.Environment != "development" && options.AllowInsecureDevelopment {
		return nil, errors.New("insecure camera device transport is allowed only in development")
	}
	if (options.TLSCertFile == "") != (options.TLSKeyFile == "") {
		return nil, errors.New("both camera device TLS certificate and key are required")
	}
	if len(provisions) > 0 && options.Environment != "development" && options.TLSCertFile == "" {
		return nil, errors.New("TLS certificate and key are required outside development")
	}
	if len(provisions) > 0 && options.Environment == "development" && options.TLSCertFile == "" && !options.AllowInsecureDevelopment {
		return nil, errors.New("development without TLS requires explicit insecure camera device transport configuration")
	}
	if options.HeartbeatTimeout <= 0 {
		options.HeartbeatTimeout = 45 * time.Second
	}
	if options.TicketTTL <= 0 {
		options.TicketTTL = 60 * time.Second
	}
	if options.CommandTimeout <= 0 {
		options.CommandTimeout = 10 * time.Second
	}
	if options.MaxDevices <= 0 {
		options.MaxDevices = 128
	}
	if len(provisions) > options.MaxDevices {
		return nil, errors.New("camera device provisioning exceeds configured session limit")
	}
	byID, cameraIDs, credentials := make(map[string]Provision, len(provisions)), map[string]bool{}, map[[32]byte]bool{}
	for _, original := range provisions {
		p := original
		if !safeIdentifier(p.DeviceID) || !safeIdentifier(p.CameraID) || !validProvisionCredential(p.Credential) || len(p.AllowedCommands) == 0 || len(p.AllowedCommands) > 5 {
			return nil, errors.New("invalid camera device provisioning")
		}
		commands := make(map[string]bool, len(p.AllowedCommands))
		for _, command := range p.AllowedCommands {
			if !supportedCommand(command) || commands[command] {
				return nil, errors.New("invalid camera device command allowlist")
			}
			commands[command] = true
		}
		if _, ok := byID[p.DeviceID]; ok || cameraIDs[p.CameraID] {
			return nil, errors.New("device and canonical camera mappings must be unique")
		}
		if p.ExpiresAt != "" {
			if _, err := time.Parse(time.RFC3339, p.ExpiresAt); err != nil {
				return nil, errors.New("camera enrollment credential expiry is invalid")
			}
		}
		p.credentialHash = sha256.Sum256([]byte(p.Credential))
		p.credentialVersion = 1
		if credentials[p.credentialHash] {
			return nil, errors.New("camera device enrollment credentials must be unique")
		}
		credentials[p.credentialHash] = true
		p.Credential = ""
		p.AllowedCommands = append([]string(nil), p.AllowedCommands...)
		byID[p.DeviceID] = p
		cameraIDs[p.CameraID] = true
	}
	return &Server{provisions: byID, options: options, sessions: map[string]*deviceSession{}, tickets: map[[32]byte]ticket{}, latest: map[string]observation{}, usedCommands: map[string]map[string]time.Time{}}, nil
}

// NewServerWithCredentialStore loads camera identity and command policy from a
// persistent store. Startup fails closed if the store cannot be read or contains
// invalid/ambiguous records. Empty stores are valid for operator issuance.
func NewServerWithCredentialStore(options Options, store CredentialStore, authorizer DeviceCredentialAdminAuthorizer) (*Server, error) {
	if store == nil {
		return nil, errors.New("persistent device credential store is required")
	}
	if options.Environment == "" {
		return nil, errors.New("camera device environment is required")
	}
	if (options.TLSCertFile == "") != (options.TLSKeyFile == "") {
		return nil, errors.New("both camera device TLS certificate and key are required")
	}
	if options.Environment != "development" && options.TLSCertFile == "" {
		return nil, errors.New("TLS certificate and key are required outside development")
	}
	if options.Environment == "development" && options.TLSCertFile == "" && !options.AllowInsecureDevelopment {
		return nil, errors.New("development without TLS requires explicit insecure camera device transport configuration")
	}
	base, err := NewServer(nil, options)
	if err != nil {
		return nil, err
	}
	records, err := store.List(context.Background())
	if err != nil {
		return nil, errors.New("persistent device credential store is unavailable")
	}
	cameraIDs := map[string]bool{}
	credentialHashes := map[[32]byte]bool{}
	for _, record := range records {
		if !validCredentialRecord(record) || record.Version == 0 || cameraIDs[record.CameraID] || credentialHashes[record.CredentialHash] {
			return nil, errors.New("persistent device credential store contains invalid records")
		}
		if len(base.provisions) >= base.options.MaxDevices {
			return nil, errors.New("persistent device credential registry exceeds configured device limit")
		}
		base.provisions[record.DeviceID] = provisionFromRecord(record)
		cameraIDs[record.CameraID] = true
		credentialHashes[record.CredentialHash] = true
	}
	base.credentialStore = store
	base.adminAuthorizer = authorizer
	return base, nil
}

func validCredentialRecord(record CredentialRecord) bool {
	if !safeIdentifier(record.DeviceID) || !safeIdentifier(record.CameraID) || record.Version == 0 || record.CredentialHash == ([32]byte{}) || len(record.AllowedCommands) == 0 || len(record.AllowedCommands) > 5 {
		return false
	}
	seen := map[string]bool{}
	for _, command := range record.AllowedCommands {
		if !supportedCommand(command) || seen[command] {
			return false
		}
		seen[command] = true
	}
	return true
}

func provisionFromRecord(record CredentialRecord) Provision {
	p := Provision{DeviceID: record.DeviceID, CameraID: record.CameraID, AllowedCommands: append([]string(nil), record.AllowedCommands...), credentialHash: record.CredentialHash, credentialVersion: record.Version}
	if !record.ExpiresAt.IsZero() {
		p.ExpiresAt = record.ExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	if record.RevokedAt != nil {
		p.Revoked = true
	}
	return p
}

func validProvisionCredential(value string) bool {
	if len(value) < 24 || len(value) > 512 {
		return false
	}
	lower := strings.ToLower(value)
	for _, marker := range []string{"replace_with", "change_me", "changeme", "your_", "example"} {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	return true
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /device/v1/enroll", s.enroll)
	mux.HandleFunc("GET /device/v1/connect", s.connect)
	if s.credentialStore != nil {
		mux.HandleFunc("POST /device/admin/v1/devices/{deviceID}/credentials", s.issueCredential)
		mux.HandleFunc("PUT /device/admin/v1/devices/{deviceID}/credentials", s.rotateCredential)
		mux.HandleFunc("DELETE /device/admin/v1/devices/{deviceID}/credentials", s.revokeCredential)
		if s.claimProvisioner != nil {
			mux.HandleFunc("POST /device/admin/v1/devices/{deviceID}/claim-secret", s.issueClaimSecret)
		}
	}
	return mux
}

func (s *Server) Close() {
	s.mu.RLock()
	active := make([]*deviceSession, 0, len(s.sessions))
	for _, ds := range s.sessions {
		active = append(active, ds)
	}
	s.mu.RUnlock()
	for _, ds := range active {
		ds.cancel()
		_ = ds.conn.Close(websocket.StatusGoingAway, "camera platform shutting down")
		s.remove(ds)
	}
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(r) {
		http.Error(w, "TLS required", http.StatusUpgradeRequired)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	var req struct {
		DeviceID   string `json:"device_id"`
		Credential string `json:"enrollment_credential"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || req.DeviceID == "" || req.Credential == "" {
		http.Error(w, "invalid enrollment request", http.StatusBadRequest)
		return
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		http.Error(w, "invalid enrollment request", http.StatusBadRequest)
		return
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	p, version, revoked, err := s.activeProvision(r.Context(), req.DeviceID)
	if err != nil {
		http.Error(w, "device credential service unavailable", http.StatusServiceUnavailable)
		return
	}
	credentialHash := sha256.Sum256([]byte(req.Credential))
	if p.DeviceID == "" || revoked || !credentialActive(p) || subtle.ConstantTimeCompare(credentialHash[:], p.credentialHash[:]) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		http.Error(w, "enrollment unavailable", http.StatusInternalServerError)
		return
	}
	value := base64.RawURLEncoding.EncodeToString(bytes)
	hash := sha256.Sum256([]byte(value))
	now := time.Now().UTC()
	s.mu.Lock()
	s.pruneTicketsLocked(now)
	if len(s.tickets) >= s.options.MaxDevices*4 {
		s.mu.Unlock()
		http.Error(w, "enrollment capacity reached", http.StatusTooManyRequests)
		return
	}
	s.tickets[hash] = ticket{deviceID: req.DeviceID, version: version, expires: now.Add(s.options.TicketTTL)}
	s.mu.Unlock()
	s.observeStateEvent("ticket-created", req.DeviceID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"device_id": p.DeviceID, "camera_id": p.CameraID, "connection_token": value, "expires_at": now.Add(s.options.TicketTTL)})
}

func credentialActive(p Provision) bool {
	if p.ExpiresAt == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, p.ExpiresAt)
	return err == nil && time.Now().Before(t)
}
func (s *Server) transportAllowed(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return s.options.Environment == "development" && s.options.AllowInsecureDevelopment
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(r) {
		http.Error(w, "TLS required", http.StatusUpgradeRequired)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return
	}
	deviceID := r.URL.Query().Get("device_id")
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !safeIdentifier(deviceID) || token == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	hash := sha256.Sum256([]byte(token))
	now := time.Now().UTC()
	s.lifecycleMu.RLock()
	lifecycleLocked := true
	defer func() {
		if lifecycleLocked {
			s.lifecycleMu.RUnlock()
		}
	}()
	s.mu.Lock()
	s.pruneTicketsLocked(now)
	t, ok := s.tickets[hash]
	if ok {
		delete(s.tickets, hash)
	}
	s.mu.Unlock()
	if ok {
		s.observeStateEvent("ticket-consumed", t.deviceID)
	}
	p, version, revoked, err := s.activeProvision(r.Context(), deviceID)
	if err != nil {
		http.Error(w, "device credential service unavailable", http.StatusServiceUnavailable)
		return
	}
	if !ok || t.deviceID != deviceID || t.version != version || p.DeviceID == "" || !credentialActive(p) || revoked {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	ds := &deviceSession{provision: p, conn: conn, ctx: ctx, cancel: cancel, pending: map[string]*pending{}, writeGate: make(chan struct{}, 1), lastSeen: now}
	s.mu.Lock()
	if old := s.sessions[deviceID]; old != nil {
		s.mu.Unlock()
		cancel()
		_ = conn.Close(websocket.StatusPolicyViolation, "duplicate active device session")
		return
	}
	if len(s.sessions) >= s.options.MaxDevices {
		s.mu.Unlock()
		cancel()
		_ = conn.Close(websocket.StatusTryAgainLater, "device session capacity reached")
		return
	}
	s.sessions[deviceID] = ds
	s.mu.Unlock()
	s.observeStateEvent("session-created", deviceID)
	lifecycleLocked = false
	s.lifecycleMu.RUnlock()
	s.readLoop(ds)
}

func (s *Server) readLoop(ds *deviceSession) {
	defer s.remove(ds)
	ds.conn.SetReadLimit(MaxMessageBytes)
	monitorCtx, monitorCancel := context.WithCancel(ds.ctx)
	defer monitorCancel()
	go func() {
		interval := s.options.HeartbeatTimeout / 3
		if interval < 10*time.Millisecond {
			interval = 10 * time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var expiryTimer *time.Timer
		var expiry <-chan time.Time
		if deadline, ok := credentialDeadline(ds.provision); ok {
			delay := time.Until(deadline)
			if delay < 0 {
				delay = 0
			}
			expiryTimer = time.NewTimer(delay)
			expiry = expiryTimer.C
			defer expiryTimer.Stop()
		}
		for {
			select {
			case <-monitorCtx.Done():
				return
			case <-expiry:
				_ = ds.conn.Close(websocket.StatusPolicyViolation, "device credential expired")
				return
			case now := <-ticker.C:
				ds.mu.Lock()
				stale := !ds.hasHeartbeat || now.Sub(ds.lastSeen) > s.options.HeartbeatTimeout
				ds.mu.Unlock()
				if stale || !credentialActive(ds.provision) || ds.provision.Revoked {
					_ = ds.conn.Close(websocket.StatusPolicyViolation, "heartbeat timeout")
					return
				}
			}
		}
	}()
	for {
		_, raw, err := ds.conn.Read(ds.ctx)
		if err != nil {
			return
		}
		msg, decodeErr := DecodeEnvelope(raw)
		if decodeErr != nil || msg.DeviceID != ds.provision.DeviceID || msg.CameraID != ds.provision.CameraID {
			_ = ds.conn.Close(websocket.StatusPolicyViolation, "invalid device protocol message")
			return
		}
		if msg.Type == TypeHeartbeat {
			seen := time.Now().UTC()
			payload := append(json.RawMessage(nil), msg.Payload...)
			ds.mu.Lock()
			ds.lastSeen = seen
			ds.lastPayload = payload
			ds.hasHeartbeat = true
			ds.mu.Unlock()
			s.mu.Lock()
			s.latest[ds.provision.DeviceID] = observation{lastSeen: seen, payload: payload}
			s.mu.Unlock()
			ack, _ := json.Marshal(map[string]any{"received_at": seen})
			response := Envelope{Version: ProtocolVersion, Type: TypeHeartbeatAck, DeviceID: ds.provision.DeviceID, CameraID: ds.provision.CameraID, Timestamp: seen, Payload: ack}
			writeCtx, cancel := context.WithTimeout(ds.ctx, 3*time.Second)
			if !acquireDeviceWrite(writeCtx, ds) {
				cancel()
				return
			}
			writeErr := ds.conn.Write(writeCtx, websocket.MessageText, mustJSON(response))
			releaseDeviceWrite(ds)
			cancel()
			if writeErr != nil {
				return
			}
			continue
		}
		if msg.Type != TypeResult && msg.Type != TypeCommandAck {
			_ = ds.conn.Close(websocket.StatusPolicyViolation, "unexpected device message")
			return
		}
		ds.mu.Lock()
		p := ds.pending[msg.RequestID]
		if p != nil && p.command == msg.Command && !p.terminal {
			if p.state != commandDispatched {
				seenType := false
				for _, staged := range p.early {
					if staged.Type == msg.Type {
						seenType = true
						break
					}
				}
				if !seenType && len(p.early) < 2 {
					p.early = append(p.early, msg)
				}
			} else {
				s.applyCommandMessageLocked(ds, msg.RequestID, p, msg)
			}
		}
		ds.mu.Unlock()
	}
}

func (s *Server) applyCommandMessageLocked(ds *deviceSession, requestID string, p *pending, msg Envelope) {
	if p.terminal || ds.pending[requestID] != p {
		return
	}
	switch msg.Type {
	case TypeCommandAck:
		if msg.Success == nil {
			return
		}
		if !*msg.Success {
			raw, err := json.Marshal(map[string]any{"request_id": requestID, "accepted": false, "execution": map[string]any{"state": "REJECTED"}})
			s.commitPendingLocked(ds, requestID, p, commandOutcome{raw: raw, err: err})
			return
		}
		p.acknowledged = true
	case TypeResult:
		if !p.acknowledged {
			return
		}
		state := "COMPLETED"
		if msg.Success == nil || !*msg.Success {
			state = "FAILED"
		}
		raw, err := json.Marshal(map[string]any{"request_id": requestID, "accepted": true, "execution": map[string]any{"state": state, "result": msg.Payload, "error": msg.Error}})
		s.commitPendingLocked(ds, requestID, p, commandOutcome{raw: raw, err: err})
	}
}

func (s *Server) commitPendingLocked(ds *deviceSession, requestID string, p *pending, outcome commandOutcome) bool {
	if p.terminal {
		return false
	}
	p.terminal = true
	p.outcome = outcome
	if ds.pending[requestID] == p {
		delete(ds.pending, requestID)
	}
	close(p.done)
	return true
}

func (s *Server) remove(ds *deviceSession) {
	ds.cancel()
	s.mu.Lock()
	// Session-map and per-session state transitions use this lock order so
	// replacement checks and disconnect completion have one linearization.
	ds.mu.Lock()
	if ds.closed {
		ds.mu.Unlock()
		s.mu.Unlock()
		return
	}
	ds.closed = true
	removed := false
	if s.sessions[ds.provision.DeviceID] == ds {
		delete(s.sessions, ds.provision.DeviceID)
		removed = true
	}
	for id, p := range ds.pending {
		s.commitPendingLocked(ds, id, p, commandOutcome{err: ErrUnavailable})
	}
	ds.mu.Unlock()
	s.mu.Unlock()
	if removed {
		s.observeStateEvent("session-removed", ds.provision.DeviceID)
	}
	_ = ds.conn.Close(websocket.StatusNormalClosure, "device disconnected")
}

func (s *Server) pruneTicketsLocked(now time.Time) {
	for hash, t := range s.tickets {
		if !now.Before(t.expires) {
			delete(s.tickets, hash)
		}
	}
}

func (s *Server) Status(ctx context.Context, cameraID string) (json.RawMessage, error) {
	s.mu.RLock()
	var provision Provision
	var found bool
	for _, p := range s.provisions {
		if p.CameraID == cameraID {
			provision = p
			found = true
			break
		}
	}
	ds := s.sessions[provision.DeviceID]
	latest := s.latest[provision.DeviceID]
	s.mu.RUnlock()
	if !found {
		return nil, ErrUnavailable
	}
	seen := latest.lastSeen
	payload := append(json.RawMessage(nil), latest.payload...)
	state := "DISCONNECTED"
	if ds != nil {
		ds.mu.Lock()
		if ds.lastSeen.After(seen) {
			seen = ds.lastSeen
			payload = append(json.RawMessage(nil), ds.lastPayload...)
		}
		active := !ds.closed
		hasHeartbeat := ds.hasHeartbeat
		ds.mu.Unlock()
		if active && !hasHeartbeat {
			state = "CONNECTING"
		} else if active {
			state = "ONLINE"
		}
	}
	if state == "ONLINE" && time.Since(seen) > s.options.HeartbeatTimeout {
		state = "STALE"
	}
	var base map[string]any
	if json.Unmarshal(payload, &base) != nil {
		base = map[string]any{}
	}
	base["camera_id"] = cameraID
	base["device_connectivity"] = state
	freshness := "UNKNOWN"
	if !seen.IsZero() {
		base["last_seen_at"] = seen
		freshness = "STALE"
	}
	if state == "ONLINE" {
		freshness = "FRESH"
	}
	base["heartbeat_freshness"] = freshness
	encoded, err := json.Marshal(base)
	return encoded, err
}

func (s *Server) Command(ctx context.Context, cameraID, command, requestID string) (json.RawMessage, error) {
	if !supportedCommand(command) {
		return nil, ErrForbidden
	}
	if requestID == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		requestID = base64.RawURLEncoding.EncodeToString(b)
	}
	if !safeIdentifier(requestID) {
		return nil, errors.New("invalid camera command request ID")
	}
	commandCtx, cancelCommand := context.WithTimeout(ctx, s.options.CommandTimeout)
	defer cancelCommand()
	if err := commandContextError(ctx, commandCtx); err != nil {
		return nil, err
	}
	if !lockServerRContext(commandCtx, &s.lifecycleMu) {
		return nil, commandContextError(ctx, commandCtx)
	}
	lifecycleLocked := true
	defer func() {
		if lifecycleLocked {
			s.lifecycleMu.RUnlock()
		}
	}()
	ds, found := s.sessionForCameraContext(commandCtx, cameraID)
	if !found {
		return nil, commandContextError(ctx, commandCtx)
	}
	if err := commandContextError(ctx, commandCtx); err != nil {
		return nil, err
	}
	if ds == nil {
		return nil, ErrUnavailable
	}
	current, version, revoked, credentialErr := s.activeProvision(commandCtx, ds.provision.DeviceID)
	if credentialErr != nil {
		if err := commandContextError(ctx, commandCtx); err != nil {
			return nil, err
		}
		if errors.Is(credentialErr, context.Canceled) || errors.Is(credentialErr, context.DeadlineExceeded) {
			return nil, credentialErr
		}
		if errors.Is(credentialErr, ErrInvalidCredentialRecord) {
			s.invalidateDeviceState(ds.provision.DeviceID, "device credential inactive")
		}
		return nil, ErrUnavailable
	}
	if current.DeviceID == "" || revoked || version != ds.provision.credentialVersion || subtle.ConstantTimeCompare(current.credentialHash[:], ds.provision.credentialHash[:]) != 1 || !credentialActive(current) {
		s.invalidateDeviceState(ds.provision.DeviceID, "device credential inactive")
		return nil, ErrUnavailable
	}
	if err := commandContextError(ctx, commandCtx); err != nil {
		return nil, err
	}
	allowed := false
	for _, item := range ds.provision.AllowedCommands {
		if item == command {
			allowed = true
			break
		}
	}
	if err := commandContextError(ctx, commandCtx); err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrForbidden
	}
	if !lockServerRContext(commandCtx, &s.mu) {
		return nil, commandContextError(ctx, commandCtx)
	}
	ds.mu.Lock()
	if commandCtx.Err() != nil || s.sessions[ds.provision.DeviceID] != ds || ds.closed || !ds.hasHeartbeat || time.Since(ds.lastSeen) > s.options.HeartbeatTimeout {
		ds.mu.Unlock()
		s.mu.RUnlock()
		if err := commandContextError(ctx, commandCtx); err != nil {
			return nil, err
		}
		return nil, ErrUnavailable
	}
	if _, exists := ds.pending[requestID]; exists {
		ds.mu.Unlock()
		s.mu.RUnlock()
		return nil, errors.New("duplicate in-flight camera command ID")
	}
	if len(ds.pending) >= 32 {
		ds.mu.Unlock()
		s.mu.RUnlock()
		return nil, errors.New("camera command queue is full")
	}
	s.replayMu.Lock()
	used := s.usedCommands[ds.provision.DeviceID]
	if used == nil {
		used = map[string]time.Time{}
		s.usedCommands[ds.provision.DeviceID] = used
	}
	now := time.Now()
	for id, expiry := range used {
		if !now.Before(expiry) {
			delete(used, id)
		}
	}
	if _, exists := used[requestID]; exists {
		s.replayMu.Unlock()
		ds.mu.Unlock()
		s.mu.RUnlock()
		return nil, errors.New("camera command ID was already used")
	}
	if len(used) >= 1024 {
		s.replayMu.Unlock()
		ds.mu.Unlock()
		s.mu.RUnlock()
		return nil, errors.New("camera command replay cache is full")
	}
	used[requestID] = now.Add(10 * time.Minute)
	s.replayMu.Unlock()
	p := &pending{command: command, state: commandRegistered, done: make(chan struct{})}
	ds.pending[requestID] = p
	ds.mu.Unlock()
	s.mu.RUnlock()
	stopContextCallback := context.AfterFunc(commandCtx, func() {
		s.finishPending(ds, requestID, p, commandOutcome{err: commandContextError(ctx, commandCtx)})
	})
	defer stopContextCallback()
	payload, _ := json.Marshal(map[string]any{})
	msg := Envelope{Version: ProtocolVersion, Type: TypeCommand, DeviceID: ds.provision.DeviceID, CameraID: cameraID, RequestID: requestID, Timestamp: time.Now().UTC(), Command: command, Payload: payload}
	if commandCtx.Err() != nil {
		s.finishPending(ds, requestID, p, commandOutcome{err: commandContextError(ctx, commandCtx)})
	}
	if !acquireDeviceWrite(commandCtx, ds) {
		failure := commandContextError(ctx, commandCtx)
		if failure == nil {
			failure = ErrUnavailable
		}
		s.finishPending(ds, requestID, p, commandOutcome{err: failure})
	} else {
		claimed := false
		if lockServerRContext(commandCtx, &s.mu) {
			ds.mu.Lock()
			if s.sessions[ds.provision.DeviceID] == ds && !ds.closed && !p.terminal && ds.pending[requestID] == p && commandCtx.Err() == nil && ds.ctx.Err() == nil {
				p.state = commandWriting
				claimed = true
			} else if !p.terminal {
				failure := commandContextError(ctx, commandCtx)
				if failure == nil {
					failure = ErrUnavailable
				}
				s.commitPendingLocked(ds, requestID, p, commandOutcome{err: failure})
			}
			ds.mu.Unlock()
			s.mu.RUnlock()
		} else {
			s.finishPending(ds, requestID, p, commandOutcome{err: commandContextError(ctx, commandCtx)})
		}
		if claimed {
			writeCtx, cancelWrite := context.WithCancel(commandCtx)
			stopSessionCancel := context.AfterFunc(ds.ctx, cancelWrite)
			writePayload := mustJSON(msg)
			var writeErr error
			if s.commandWrite != nil {
				writeErr = s.commandWrite(writeCtx, ds, writePayload)
			} else {
				writeErr = ds.conn.Write(writeCtx, websocket.MessageText, writePayload)
			}
			stopSessionCancel()
			cancelWrite()
			releaseDeviceWrite(ds)
			ds.mu.Lock()
			if writeErr != nil {
				failure := commandContextError(ctx, commandCtx)
				if failure == nil {
					failure = ErrUnavailable
				}
				s.commitPendingLocked(ds, requestID, p, commandOutcome{err: failure})
			} else if !p.terminal && ds.pending[requestID] == p {
				p.state = commandDispatched
				early := p.early
				p.early = nil
				for _, response := range early {
					s.applyCommandMessageLocked(ds, requestID, p, response)
				}
			}
			ds.mu.Unlock()
		} else {
			releaseDeviceWrite(ds)
		}
	}
	if lifecycleLocked {
		s.lifecycleMu.RUnlock()
		lifecycleLocked = false
	}
	<-p.done
	return append(json.RawMessage(nil), p.outcome.raw...), p.outcome.err
}

func (s *Server) finishPending(ds *deviceSession, requestID string, p *pending, outcome commandOutcome) {
	ds.mu.Lock()
	s.commitPendingLocked(ds, requestID, p, outcome)
	ds.mu.Unlock()
}

func (s *Server) sessionForCamera(cameraID string) *deviceSession {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ds := range s.sessions {
		if ds.provision.CameraID == cameraID {
			return ds
		}
	}
	return nil
}

func lockServerRContext(ctx context.Context, mu *sync.RWMutex) bool {
	for {
		if err := ctx.Err(); err != nil {
			return false
		}
		if mu.TryRLock() {
			if err := ctx.Err(); err == nil {
				return true
			}
			mu.RUnlock()
			return false
		}
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return false
		case <-timer.C:
		}
	}
}

func (s *Server) sessionForCameraContext(ctx context.Context, cameraID string) (*deviceSession, bool) {
	if !lockServerRContext(ctx, &s.mu) {
		return nil, false
	}
	defer s.mu.RUnlock()
	for _, ds := range s.sessions {
		if ds.provision.CameraID == cameraID {
			return ds, true
		}
	}
	return nil, true
}

func acquireDeviceWrite(ctx context.Context, ds *deviceSession) bool {
	select {
	case ds.writeGate <- struct{}{}:
		if ctx.Err() == nil && ds.ctx.Err() == nil {
			return true
		}
		<-ds.writeGate
		return false
	case <-ctx.Done():
		return false
	case <-ds.ctx.Done():
		return false
	}
}

func releaseDeviceWrite(ds *deviceSession) { <-ds.writeGate }

func commandContextError(_ context.Context, commandCtx context.Context) error {
	return commandCtx.Err()
}

func mustJSON(value any) []byte { raw, _ := json.Marshal(value); return raw }
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
