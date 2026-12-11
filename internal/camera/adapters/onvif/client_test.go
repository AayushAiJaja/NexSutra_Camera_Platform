package onvif

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReadOnlyONVIFOperationsNormalizeDeviceAndProfiles(t *testing.T) {
	var calls []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestBody, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		body := string(requestBody)
		if strings.Contains(body, "secret-password") {
			t.Error("password sent in clear text")
		}
		if !strings.Contains(body, "<wsse:Password Type=") {
			t.Error("expected ONVIF UsernameToken digest")
		}
		calls = append(calls, r.URL.Path)
		w.Header().Set("Content-Type", "application/soap+xml")
		switch r.URL.Path {
		case "/device":
			if strings.Contains(body, "GetDeviceInformation") {
				ioWrite(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><tds:GetDeviceInformationResponse xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><tds:Manufacturer>ExampleCam</tds:Manufacturer><tds:Model>Indoor 2</tds:Model><tds:FirmwareVersion>1.2.3</tds:FirmwareVersion><tds:SerialNumber>SERIAL-8</tds:SerialNumber><tds:HardwareId>HW-2</tds:HardwareId></tds:GetDeviceInformationResponse></s:Body></s:Envelope>`)
			} else if strings.Contains(body, "GetCapabilities") {
				ioWrite(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><tds:GetCapabilitiesResponse xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><tds:Capabilities><tt:Media xmlns:tt="http://www.onvif.org/ver10/schema"><tt:XAddr>`+server.URL+`/media</tt:XAddr></tt:Media><tt:PTZ xmlns:tt="http://www.onvif.org/ver10/schema"><tt:XAddr>`+server.URL+`/ptz</tt:XAddr></tt:PTZ></tds:Capabilities></tds:GetCapabilitiesResponse></s:Body></s:Envelope>`)
			} else {
				t.Errorf("unexpected device operation: %s", body)
			}
		case "/media":
			if !strings.Contains(body, "GetProfiles") {
				t.Errorf("unexpected media operation: %s", body)
			}
			ioWrite(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><trt:GetProfilesResponse xmlns:trt="http://www.onvif.org/ver10/media/wsdl"><trt:Profiles token="profile-main"><tt:Name xmlns:tt="http://www.onvif.org/ver10/schema">Main</tt:Name><tt:VideoEncoderConfiguration xmlns:tt="http://www.onvif.org/ver10/schema"><tt:Encoding>H264</tt:Encoding><tt:Resolution><tt:Width>1920</tt:Width><tt:Height>1080</tt:Height></tt:Resolution><tt:RateControl><tt:FrameRateLimit>25</tt:FrameRateLimit></tt:RateControl></tt:VideoEncoderConfiguration></trt:Profiles></trt:GetProfilesResponse></s:Body></s:Envelope>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := newClient(server.URL+"/device", "operator", "secret-password", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC) }
	info, err := c.getDeviceInformation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Manufacturer != "ExampleCam" || info.Serial != "SERIAL-8" || info.HardwareID != "HW-2" {
		t.Fatalf("unexpected device info: %+v", info)
	}
	caps, err := c.getCapabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.Media != server.URL+"/media" || caps.PTZ != server.URL+"/ptz" || caps.Events != "" {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}
	profiles, err := c.getProfiles(context.Background(), caps.Media)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Token != "profile-main" || profiles[0].Encoding != "H264" || profiles[0].Width != 1920 || profiles[0].Height != 1080 || profiles[0].FrameRate != 25 {
		t.Fatalf("unexpected profiles: %+v", profiles)
	}
	if len(calls) != 3 {
		t.Fatalf("made %d calls, want only three read calls", len(calls))
	}
}

func TestONVIFServiceEndpointMustStayOnConfiguredOrigin(t *testing.T) {
	c, err := newClient("http://camera.example/onvif/device", "", "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.resolveServiceEndpoint("http://attacker.example/steal"); err == nil {
		t.Fatal("foreign service endpoint must not be trusted")
	}
	if got, err := c.resolveServiceEndpoint("../media"); err != nil || got != "http://camera.example/media" {
		t.Fatalf("relative endpoint resolved to %q: %v", got, err)
	}
	if got, err := c.resolveServiceEndpoint("http://camera.example:80/onvif/media_service"); err != nil || got != "http://camera.example:80/onvif/media_service" {
		t.Fatalf("explicit default port should remain same-origin, got %q: %v", got, err)
	}
	for _, endpoint := range []string{"http://camera.example:81/media", "https://camera.example/media", "http://camera.attacker.example/media"} {
		if _, err := c.resolveServiceEndpoint(endpoint); err == nil {
			t.Errorf("foreign origin %q must not be trusted", endpoint)
		}
	}
}

func TestONVIFClientDoesNotFollowRedirects(t *testing.T) {
	var redirected bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected = true }))
	defer other.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer origin.Close()
	c, err := newClient(origin.URL, "user", "password", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.getDeviceInformation(context.Background())
	if err == nil {
		t.Fatal("redirect response must not be treated as a device-information response")
	}
	if redirected {
		t.Fatal("ONVIF client followed a redirect to a different endpoint")
	}
}

func TestONVIFMapsAuthTimeoutMalformedAndSOAPFaults(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{{"auth", 401, "", "AUTHENTICATION_ERROR"}, {"forbidden", 403, "", "AUTHORIZATION_ERROR"}, {"malformed", 200, "<not-xml", "INVALID_RESPONSE"}, {"fault", 500, `<Envelope><Body><Fault><Reason>unsupported</Reason></Fault></Body></Envelope>`, "UNSUPPORTED"}, {"security fault", 500, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><s:Fault><s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code><s:Reason><s:Text>Security token could not be authenticated</s:Text></s:Reason></s:Fault></s:Body></s:Envelope>`, "AUTHENTICATION_ERROR"}, {"not authorized code", 500, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><s:Fault><s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code></s:Fault></s:Body></s:Envelope>`, "AUTHENTICATION_ERROR"}, {"unknown fault", 500, `<Envelope><Body><Fault><Reason>request rejected</Reason></Fault></Body></Envelope>`, "INVALID_RESPONSE"}} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); ioWrite(w, tc.body) }))
			defer server.Close()
			c, _ := newClient(server.URL, "", "", time.Second)
			_, err := c.getDeviceInformation(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v, want category %s", err, tc.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c, _ := newClient("http://127.0.0.1:1", "", "", time.Second)
	_, err := c.getDeviceInformation(ctx)
	if err == nil {
		t.Fatal("cancelled request should fail")
	}
}

func TestSafeFaultCodeIncludesOnlyBoundedCodeValues(t *testing.T) {
	fault, err := parseXML([]byte(`<Envelope><Body><Fault><Code><Value>env:Sender</Value><Subcode><Value>ter:ActionNotSupported</Value></Subcode></Code><Reason><Text>private diagnostic text</Text></Reason></Fault></Body></Envelope>`))
	if err != nil {
		t.Fatal(err)
	}
	got := safeFaultCode(findNode(fault, "Fault"))
	if got != "env:Sender/ter:ActionNotSupported" {
		t.Fatalf("safe fault code = %q", got)
	}
	if strings.Contains(got, "private") {
		t.Fatal("fault reason leaked into diagnostic code")
	}
}

func TestONVIFDigestIsNotPlainPassword(t *testing.T) {
	message, err := soapEnvelope(credentials{"user&name", "private"}, "tds", "urn:test", "<tds:GetDeviceInformation/>", time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(message, "private") || strings.Contains(message, "user&name") {
		t.Fatal("SOAP header contains unescaped credential")
	}
	if !strings.Contains(message, "user&amp;name") {
		t.Fatal("SOAP username is not XML escaped")
	}
}

func ioWrite(w http.ResponseWriter, value string) { _, _ = w.Write([]byte(value)) }
