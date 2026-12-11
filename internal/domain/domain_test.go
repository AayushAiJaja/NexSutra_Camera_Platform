package domain

import (
	"net/netip"
	"testing"
	"time"
)

func TestEntityIdentifierIsSourceScoped(t *testing.T) {
	a := EntityIdentifier{Value: "17", Type: "ONU_LOCAL_ID", Namespace: "olt/p/onu", SourceSystemID: "source-a"}
	b := EntityIdentifier{Value: "17", Type: "ONU_LOCAL_ID", Namespace: "olt/p/onu", SourceSystemID: "source-b"}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("same source-local value from separate SourceSystems must remain distinct")
	}
}

func TestRelationshipAuthorityAndValidityAreExplicit(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	rel := Relationship{
		ID: "rel-1", Type: "SESSION_TO_SERVICE",
		From:      EntityRef{Type: EntitySubscriberSession, ID: "session-1"},
		To:        EntityRef{Type: EntityService, ID: "service-1"},
		Authority: AuthorityInferred, Confidence: ConfidenceHigh,
		Validity: TimeInterval{From: &start, To: &end},
	}
	if err := rel.Validate(); err != nil {
		t.Fatal(err)
	}
	if rel.Authority == AuthorityObserved || rel.Authority == AuthorityAuthoritative {
		t.Fatal("inferred relationship authority was collapsed")
	}
	if !rel.Validity.Contains(start.Add(30*time.Minute)) || rel.Validity.Contains(end) {
		t.Fatal("relationship validity interval was not preserved")
	}
	if err := (Relationship{ID: "rel-2", Type: "SERVICE_TO_CPE", From: EntityRef{Type: EntityService, ID: "s"}, To: EntityRef{Type: EntityCPE, ID: "c"}}).Validate(); err == nil {
		t.Fatal("relationship without explicit authority must be rejected")
	}
}

func TestRelationshipStatesRemainDistinctIncludingPartial(t *testing.T) {
	states := []RelationshipState{
		RelationshipResolved,
		RelationshipPartial,
		RelationshipAmbiguous,
		RelationshipConflicting,
		RelationshipUnresolved,
		RelationshipStale,
	}
	seen := make(map[RelationshipState]struct{}, len(states))
	for _, state := range states {
		if _, exists := seen[state]; exists {
			t.Fatalf("relationship state %q aliases another state", state)
		}
		seen[state] = struct{}{}
		relationship := Relationship{
			ID:        RelationshipID("rel-" + string(state)),
			Type:      "SERVICE_TO_CPE",
			From:      EntityRef{Type: EntityService, ID: "service-1"},
			To:        EntityRef{Type: EntityCPE, ID: "cpe-1"},
			Authority: AuthorityObserved,
			State:     state,
		}
		if err := relationship.Validate(); err != nil {
			t.Errorf("relationship state %q should be representable: %v", state, err)
		}
	}
}

func TestMetricDistinguishesZeroFromMissing(t *testing.T) {
	zero := 0.0
	metric := Metric{ID: "metric-1", Name: "packet_loss_percent", Kind: MetricGauge, Subject: EntityRef{Type: EntityService, ID: "service-1"}, Value: MetricValue{Number: &zero}}
	if err := metric.Validate(); err != nil {
		t.Fatalf("zero is a valid observed value: %v", err)
	}
	metric.Value = MetricValue{}
	if err := metric.Validate(); err == nil {
		t.Fatal("missing value must not be represented as numeric zero")
	}
}

func TestAvailabilityAndHealthAreSeparateDimensions(t *testing.T) {
	availability := DataUnavailable
	health := HealthUnknown
	if availability == DataAvailability(health) {
		t.Fatal("availability and health must be distinct vocabularies")
	}
	if HealthHealthy == HealthUnhealthy || DataUnavailable == DataAvailable {
		t.Fatal("state constants collapsed")
	}
}

func TestSubscriberSessionSupportsPPPoEAndIPoE(t *testing.T) {
	for _, protocol := range []SessionProtocol{SessionPPPoE, SessionIPoE} {
		session := SubscriberSession{ID: "session-1", Protocol: protocol, State: SessionActive, ServiceID: "service-1"}
		if err := session.Validate(); err != nil {
			t.Fatalf("protocol %s: %v", protocol, err)
		}
	}
}

func TestSubscriberSessionCanRemainUncorrelatedAndFreshnessIsTemporal(t *testing.T) {
	for _, protocol := range []SessionProtocol{SessionPPPoE, SessionIPoE} {
		session := SubscriberSession{ID: "session-source-scoped", Protocol: protocol, State: SessionActive, BNGID: "bng-1", Availability: DataAvailable}
		if err := session.Validate(); err != nil {
			t.Fatalf("unlinked %s session should validate: %v", protocol, err)
		}
		if session.ServiceID != "" {
			t.Fatal("test session unexpectedly has a correlated service")
		}
	}
	now := time.Date(2026, 10, 4, 10, 0, 0, 0, time.UTC)
	observed := now.Add(-90 * time.Second)
	if got := AssessFreshness(&observed, now, 2*time.Minute); got != FreshnessAging {
		t.Fatalf("freshness=%s", got)
	}
	observed = now.Add(-3 * time.Minute)
	if got := AssessFreshness(&observed, now, 2*time.Minute); got != FreshnessStale {
		t.Fatalf("freshness=%s", got)
	}
	if got := AssessFreshness(nil, now, 2*time.Minute); got != FreshnessUnknown {
		t.Fatalf("missing observation freshness=%s", got)
	}
}

func TestDHCPLeaseIsTemporal(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	lease := DHCPLease{ID: "lease-1", IPAddressID: "ip-1", StartedAt: &start, ExpiresAt: &end}
	if err := lease.Validate(); err != nil {
		t.Fatal(err)
	}
	lease.ExpiresAt = &start
	lease.StartedAt = &end
	if err := lease.Validate(); err == nil {
		t.Fatal("lease with expiry before start must be invalid")
	}
}

func TestIPAddressSupportsIPv4AndIPv6(t *testing.T) {
	for _, address := range []string{"192.0.2.1", "2001:db8::1"} {
		ip := IPAddress{ID: IPAddressID(address), Address: netip.MustParseAddr(address)}
		if err := ip.Validate(); err != nil {
			t.Fatalf("address %s: %v", address, err)
		}
	}
}

func TestDiagnosticSeverityConfidenceAndFiveDomains(t *testing.T) {
	domains := []struct {
		domain DiagnosticDomain
		value  string
	}{
		{DiagnosticHomeWiFi, "HOME_WIFI"},
		{DiagnosticACSCPE, "ACS_CPE"},
		{DiagnosticOLTONUAccess, "OLT_ONU_ACCESS"},
		{DiagnosticBNGAAASession, "BNG_AAA_SESSION"},
		{DiagnosticInternetService, "INTERNET_SERVICE"},
	}
	for _, tc := range domains {
		if !tc.domain.Valid() {
			t.Errorf("domain %q is not supported", tc.domain)
		}
		if string(tc.domain) != tc.value {
			t.Errorf("domain %q has serialized value %q; want %q", tc.domain, tc.domain, tc.value)
		}
	}
	for _, legacy := range []DiagnosticDomain{"CPE", "ACCESS", "SUBSCRIBER_SESSION"} {
		if legacy.Valid() {
			t.Errorf("legacy short diagnostic value %q must not be canonical", legacy)
		}
	}
	finding := DiagnosticFinding{
		ID: "finding-1", RunID: "run-1", ServiceID: "service-1", Type: "PACKET_LOSS",
		Domain: DiagnosticInternetService, Severity: SeverityCritical, Confidence: ConfidenceMedium,
		TemporalContext: TimeInterval{},
	}
	if err := finding.Validate(); err != nil {
		t.Fatal(err)
	}
	if finding.Severity == Severity(finding.Confidence) {
		t.Fatal("severity and confidence must be independent")
	}
}

func TestProposedActionCatalogAndDistinctExecutionVerification(t *testing.T) {
	if ActionType("EXECUTE_COMMAND").Valid() {
		t.Fatal("arbitrary command action must not be in catalog")
	}
	proposal := ProposedAction{ID: "proposal-1", Type: ActionRebootCPE, Target: ActionTarget{Entity: EntityRef{Type: EntityCPE, ID: "cpe-1"}}, RequestedAt: time.Now()}
	if err := proposal.Validate(); err != nil {
		t.Fatal(err)
	}
	proposal.Target.Entity.Type = EntityONU
	if err := proposal.Validate(); err == nil {
		t.Fatal("action target type mismatch must be rejected")
	}
	execution := ActionExecution{
		ID: "execution-1", ProposedActionID: "proposal-1", Target: ActionTarget{Entity: EntityRef{Type: EntityCPE, ID: "cpe-1"}},
		State: ExecutionUnknown, Verification: VerificationInProgress,
	}
	if err := execution.Validate(); err != nil {
		t.Fatal(err)
	}
	if execution.State == ExecutionState(execution.Verification) {
		t.Fatal("execution and verification states must remain separate")
	}
}

func TestCapabilityIsNotAuthorization(t *testing.T) {
	capability := Capability{Operation: CapabilityOperation(ActionRebootCPE), State: CapabilitySupported, Scope: CapabilityEffective}
	if err := capability.Validate(); err != nil {
		t.Fatal(err)
	}
	if capability.State == CapabilityState(DispositionAllowed) {
		t.Fatal("capability state must not encode authorization")
	}
}
