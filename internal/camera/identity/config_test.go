package identity

import "testing"

func TestSecureConfigRequiresExplicitCompleteTrustMapping(t *testing.T) {
	values := map[string]string{
		"CAMERA_AUTH_PROFILE":               "secure",
		"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"CAMERA_OIDC_ISSUER":                "https://idp.example.invalid",
		"CAMERA_OIDC_CLIENT_ID":             "synthetic-client",
		"CAMERA_OIDC_CLIENT_SECRET":         "synthetic-secret",
		"CAMERA_OIDC_REDIRECT_URI":          "https://camera.example.invalid/oidc/callback",
		"CAMERA_AUTH_PUBLIC_ORIGIN":         "https://camera.example.invalid",
		"CAMERA_AUTH_PRINCIPALS_JSON":       `[{"issuer":"https://idp.example.invalid","subject":"synthetic-subject","principal_id":"synthetic-principal","tenant_id":"synthetic-tenant","camera_ids":["TM-CAM-0005"]}]`,
	}
	get := func(k string) string { return values[k] }
	cfg, err := LoadConfig(get)
	if err != nil || cfg.Profile != ProfileSecure || len(cfg.Mappings) != 1 {
		t.Fatalf("valid secure config: %#v %v", cfg, err)
	}
	values["CAMERA_AUTH_PUBLIC_ORIGIN"] = "https://camera.example.invalid/"
	cfg, err = LoadConfig(get)
	if err != nil || cfg.PublicOrigin != "https://camera.example.invalid" {
		t.Fatalf("public origin normalization: %q %v", cfg.PublicOrigin, err)
	}
	values["CAMERA_AUTH_PUBLIC_ORIGIN"] = "HTTPS://CAMERA.EXAMPLE.INVALID:443/"
	cfg, err = LoadConfig(get)
	if err != nil || cfg.PublicOrigin != "https://camera.example.invalid" {
		t.Fatalf("canonical browser origin: %q %v", cfg.PublicOrigin, err)
	}
	values["CAMERA_AUTH_PUBLIC_ORIGIN"] = "https://camera.example.invalid"
	for _, mutate := range []func(map[string]string){func(v map[string]string) { delete(v, "CAMERA_OIDC_CLIENT_SECRET") }, func(v map[string]string) { delete(v, "CAMERA_BFF_SESSION_ENCRYPTION_KEY") }, func(v map[string]string) { v["CAMERA_AUTH_PUBLIC_ORIGIN"] = "http://camera.example.invalid" }, func(v map[string]string) {
		v["CAMERA_AUTH_PRINCIPALS_JSON"] = `[{"issuer":"https://attacker.example.invalid","subject":"x","principal_id":"p","tenant_id":"t"}]`
	}, func(v map[string]string) { v["CAMERA_AUTH_PROFILE"] = "secur" }, func(v map[string]string) { v["CAMERA_OIDC_REDIRECT_URI"] = "https://camera.example.invalid/readyz" }} {
		copy := map[string]string{}
		for k, v := range values {
			copy[k] = v
		}
		mutate(copy)
		if _, err := LoadConfig(func(k string) string { return copy[k] }); err == nil {
			t.Fatal("invalid secure config was accepted")
		}
	}
}

func TestSessionEncryptionKeyMustBeBase64Encoded32Bytes(t *testing.T) {
	values := map[string]string{
		"CAMERA_AUTH_PROFILE": "secure", "CAMERA_OIDC_ISSUER": "https://idp.example.invalid",
		"CAMERA_OIDC_CLIENT_ID": "synthetic-client", "CAMERA_OIDC_CLIENT_SECRET": "synthetic-secret",
		"CAMERA_OIDC_REDIRECT_URI": "https://camera.example.invalid/oidc/callback", "CAMERA_AUTH_PUBLIC_ORIGIN": "https://camera.example.invalid",
		"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"CAMERA_AUTH_PRINCIPALS_JSON":       `[{"issuer":"https://idp.example.invalid","subject":"s","principal_id":"p","tenant_id":"t"}]`,
	}
	cfg, err := LoadConfig(func(k string) string { return values[k] })
	if err != nil || len(cfg.SessionEncryptionKey) != 32 {
		t.Fatalf("valid BFF session encryption key rejected: %v", err)
	}
	values["CAMERA_BFF_SESSION_ENCRYPTION_KEY"] = "short"
	if _, err := LoadConfig(func(k string) string { return values[k] }); err == nil {
		t.Fatal("invalid BFF session encryption key accepted")
	}
}

func TestSecurePrincipalMappingDoesNotRequireCameraAssignments(t *testing.T) {
	values := map[string]string{
		"CAMERA_AUTH_PROFILE":               "secure",
		"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"CAMERA_OIDC_ISSUER":                "https://idp.example.invalid",
		"CAMERA_OIDC_CLIENT_ID":             "synthetic-client",
		"CAMERA_OIDC_CLIENT_SECRET":         "synthetic-secret",
		"CAMERA_OIDC_REDIRECT_URI":          "https://camera.example.invalid/oidc/callback",
		"CAMERA_AUTH_PUBLIC_ORIGIN":         "https://camera.example.invalid",
		"CAMERA_AUTH_PRINCIPALS_JSON":       `[{"issuer":"https://idp.example.invalid","subject":"subject","principal_id":"principal","tenant_id":"tenant"}]`,
	}
	if _, err := LoadConfig(func(k string) string { return values[k] }); err != nil {
		t.Fatalf("secure principal mapping without static ownership assignment rejected: %v", err)
	}
}

func TestDevelopmentProfileDoesNotInferSecureProfile(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil || cfg.Profile != "development" {
		t.Fatalf("default profile: %#v %v", cfg, err)
	}
}

func TestSecureConfigAllowsHTTPOnlyForLoopbackURLs(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
		t.Run(host, func(t *testing.T) {
			issuer := "http://" + host + ":9000/application/o/camera/"
			origin := "http://" + host + ":8080"
			values := map[string]string{
				"CAMERA_AUTH_PROFILE": "secure", "CAMERA_OIDC_ISSUER": issuer,
				"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				"CAMERA_OIDC_CLIENT_ID":             "synthetic-client", "CAMERA_OIDC_CLIENT_SECRET": "synthetic-secret",
				"CAMERA_OIDC_REDIRECT_URI": origin + "/oidc/callback", "CAMERA_AUTH_PUBLIC_ORIGIN": origin,
				"CAMERA_AUTH_PRINCIPALS_JSON": `[{"issuer":"` + issuer + `","subject":"synthetic-subject","principal_id":"synthetic-principal","tenant_id":"synthetic-tenant","camera_ids":["TM-CAM-0005"]}]`,
			}
			cfg, err := LoadConfig(func(k string) string { return values[k] })
			if err != nil || !cfg.RequiresLoopbackListener() || cfg.PublicOrigin != origin {
				t.Fatalf("valid loopback HTTP config: %#v %v", cfg, err)
			}
		})
	}
	issuer := "http://authentik.localhost:9000/application/o/camera/"
	origin := "http://localhost:8080"
	values := map[string]string{
		"CAMERA_AUTH_PROFILE": "secure", "CAMERA_OIDC_ISSUER": issuer,
		"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"CAMERA_OIDC_CLIENT_ID":             "synthetic-client", "CAMERA_OIDC_CLIENT_SECRET": "synthetic-secret",
		"CAMERA_OIDC_REDIRECT_URI": origin + "/oidc/callback", "CAMERA_AUTH_PUBLIC_ORIGIN": origin,
		"CAMERA_AUTH_PRINCIPALS_JSON": `[{"issuer":"` + issuer + `","subject":"synthetic-subject","principal_id":"synthetic-principal","tenant_id":"synthetic-tenant","camera_ids":["TM-CAM-0005"]}]`,
	}
	if cfg, err := LoadConfig(func(k string) string { return values[k] }); err != nil || !cfg.RequiresLoopbackListener() {
		t.Fatalf("valid localhost-subdomain issuer: %#v %v", cfg, err)
	}
	for _, bad := range []string{"http://camera.example.test", "http://192.168.1.5", "http://localhost.attacker.test"} {
		values := map[string]string{
			"CAMERA_AUTH_PROFILE": "secure", "CAMERA_OIDC_ISSUER": "https://idp.example.test",
			"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"CAMERA_OIDC_CLIENT_ID":             "synthetic-client", "CAMERA_OIDC_CLIENT_SECRET": "synthetic-secret",
			"CAMERA_OIDC_REDIRECT_URI": bad + "/oidc/callback", "CAMERA_AUTH_PUBLIC_ORIGIN": bad,
			"CAMERA_AUTH_PRINCIPALS_JSON": `[{"issuer":"https://idp.example.test","subject":"s","principal_id":"p","tenant_id":"t","camera_ids":["TM-CAM-0005"]}]`,
		}
		if _, err := LoadConfig(func(k string) string { return values[k] }); err == nil {
			t.Fatalf("non-loopback or deceptive HTTP host accepted: %s", bad)
		}
	}
	issuer = "http://192.168.1.8:9000/application/o/camera/"
	values = map[string]string{
		"CAMERA_AUTH_PROFILE": "secure", "CAMERA_OIDC_ISSUER": issuer,
		"CAMERA_BFF_SESSION_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"CAMERA_OIDC_CLIENT_ID":             "synthetic-client", "CAMERA_OIDC_CLIENT_SECRET": "synthetic-secret",
		"CAMERA_OIDC_REDIRECT_URI": "https://camera.example.test/oidc/callback", "CAMERA_AUTH_PUBLIC_ORIGIN": "https://camera.example.test",
		"CAMERA_AUTH_PRINCIPALS_JSON": `[{"issuer":"` + issuer + `","subject":"s","principal_id":"p","tenant_id":"t","camera_ids":["TM-CAM-0005"]}]`,
	}
	if _, err := LoadConfig(func(k string) string { return values[k] }); err == nil {
		t.Fatal("non-loopback HTTP issuer was accepted")
	}
}

func TestProductionCannotSelectDevelopmentProfile(t *testing.T) {
	for _, values := range []map[string]string{{"APP_ENV": "production"}, {"APP_ENV": "production", "CAMERA_AUTH_PROFILE": "development"}} {
		if _, err := LoadConfig(func(k string) string { return values[k] }); err == nil {
			t.Fatal("production silently selected the development profile")
		}
	}
}
