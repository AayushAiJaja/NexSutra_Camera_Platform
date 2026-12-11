package main

import (
	"net/http/httptest"
	"testing"
)

func TestDeviceCredentialAdminAuthorizer(t *testing.T) {
	token := "high-entropy-device-admin-secret-for-tests"
	authorizer, err := newDeviceCredentialAdminAuthorizer(token, "192.0.2.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		header string
		want   bool
	}{{"valid", "Bearer " + token, true}, {"missing", "", false}, {"wrong", "Bearer not-the-token", false}, {"malformed", "Basic " + token, false}, {"extra token", "Bearer " + token + " other", false}} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/device/admin/v1/devices", nil)
			req.RemoteAddr = "192.0.2.10:5555"
			if test.header != "" {
				req.Header.Set("Authorization", test.header)
			}
			actor, err := authorizer.AuthorizeDeviceCredentialAdmin(req.Context(), req)
			if test.want && err != nil {
				t.Fatalf("valid token rejected: %v", err)
			}
			if !test.want && err == nil {
				t.Fatalf("invalid token accepted as %q", actor)
			}
		})
	}
}

func TestDeviceCredentialAdminAuthorizerRejectsUntrustedNetwork(t *testing.T) {
	authorizer, err := newDeviceCredentialAdminAuthorizer("high-entropy-device-admin-secret-for-tests", "192.0.2.0/24")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/device/admin/v1/devices", nil)
	req.RemoteAddr = "198.51.100.8:5555"
	req.Header.Set("Authorization", "Bearer high-entropy-device-admin-secret-for-tests")
	if _, err := authorizer.AuthorizeDeviceCredentialAdmin(req.Context(), req); err == nil {
		t.Fatal("admin token from an untrusted source network was accepted")
	}
}

func TestDeviceCredentialAdminAuthorizerRequiresStrongConfiguredToken(t *testing.T) {
	for _, token := range []string{"", "short", " has-leading-whitespace-which-is-too-long "} {
		if _, err := newDeviceCredentialAdminAuthorizer(token, "192.0.2.0/24"); err == nil {
			t.Fatalf("weak or malformed admin token accepted: %q", token)
		}
	}
	for _, cidrs := range []string{"", "not-a-cidr"} {
		if _, err := newDeviceCredentialAdminAuthorizer("high-entropy-device-admin-secret-for-tests", cidrs); err == nil {
			t.Fatalf("missing or invalid admin network allowlist accepted: %q", cidrs)
		}
	}
}
