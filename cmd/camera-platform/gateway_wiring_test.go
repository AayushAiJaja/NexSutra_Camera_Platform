package main

import (
	"log/slog"
	"testing"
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
}
