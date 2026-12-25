package main

import (
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLoadGatewayRuntimeDisabledByDefault(t *testing.T) {
	rt, err := loadGatewayRuntime(nil, slog.Default(), func(string) string { return "" })
	if err != nil || rt != nil {
		t.Fatalf("expected (nil, nil) when gateway disabled, got (%v, %v)", rt, err)
	}
}

func TestLoadGatewayRuntimeFailsClosedWithoutDatabaseOrMTLS(t *testing.T) {
	envNoDB := map[string]string{"CAMERA_GATEWAY_ENABLED": "true"}
	if _, err := loadGatewayRuntime(nil, slog.Default(), func(k string) string { return envNoDB[k] }); err == nil {
		t.Fatal("expected error when CAMERA_GATEWAY_ENABLED=true without DATABASE_URL pool")
	}
	// Missing mTLS fields even with non-nil pool placeholder fails closed.
	envNoMTLS := map[string]string{"CAMERA_GATEWAY_ENABLED": "true", "CAMERA_GATEWAY_TLS_ADDR": ":8443"}
	if _, err := loadGatewayRuntime(&pgxpool.Pool{}, slog.Default(), func(k string) string { return envNoMTLS[k] }); err == nil {
		t.Fatal("expected error when gateway mTLS cert/key/CA files are missing")
	}
}
