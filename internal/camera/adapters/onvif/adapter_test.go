package onvif

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isp_management_abstraction/internal/domain"
)

func TestAdapterStableCanonicalCameraAndVendorNeutralProfiles(t *testing.T) {
	var origin string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/soap+xml")
		body := readTestBody(r)
		switch r.URL.Path {
		case "/device":
			if strings.Contains(body, "GetDeviceInformation") {
				ioWrite(w, deviceInfoFixture)
				return
			}
			ioWrite(w, capabilityFixture(origin))
		case "/media":
			ioWrite(w, profilesFixture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	origin = server.URL
	source := testSource("camera-source")
	a, err := NewAdapter([]DeviceConfig{{Key: "front-door", Label: "Front entrance", Endpoint: server.URL + "/device", Source: source}}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cameras, err := a.ListCameras(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) != 1 {
		t.Fatalf("got %d cameras", len(cameras))
	}
	camera := cameras[0]
	if camera.ID != canonicalCameraID(source, "front-door") || camera.DisplayName != "Front entrance" || camera.Status.ManagementState != domain.CameraManagementAvailable {
		t.Fatalf("unexpected camera: %+v", camera)
	}
	if len(camera.Identifiers) != 2 || camera.Identifiers[0].Namespace != "configured-camera-key" || camera.Identifiers[0].Value != "front-door" {
		t.Fatalf("source identifiers not scoped: %+v", camera.Identifiers)
	}
	if err := camera.Validate(); err != nil {
		t.Fatal(err)
	}
	again, err := a.ReadCamera(context.Background(), camera.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != camera.ID {
		t.Fatalf("canonical camera ID changed: %s -> %s", camera.ID, again.ID)
	}
	other := canonicalCameraID(testSource("camera-source-other"), "front-door")
	if other == camera.ID {
		t.Fatal("SourceSystem context did not scope the camera identity")
	}
	profiles, err := a.ReadCameraProfiles(context.Background(), camera.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Name != "Main" || profiles[0].VideoEncoding != "H264" || profiles[0].Resolution == nil || profiles[0].Resolution.Width != 1920 {
		t.Fatalf("unexpected normalized profile: %+v", profiles)
	}
	if strings.Contains(profiles[0].Name, "rtsp://") || strings.Contains(profiles[0].Name, "profile-main") {
		t.Fatal("source profile token or URI became public canonical metadata")
	}
	caps, err := a.ReadCameraCapabilities(context.Background(), camera.ID)
	if err != nil {
		t.Fatal(err)
	}
	var ptz, media bool
	for _, capability := range caps {
		if err := capability.Validate(); err != nil {
			t.Fatal(err)
		}
		if capability.Feature == domain.CameraFeaturePTZ {
			ptz = capability.DeviceSupport == domain.CapabilitySupported && capability.ReadSupport == domain.CapabilityUnsupported
		}
		if capability.Feature == domain.CameraFeatureMedia {
			media = capability.DeviceSupport == domain.CapabilitySupported && capability.ReadSupport == domain.CapabilitySupported
		}
	}
	if !ptz || !media {
		t.Fatalf("device support and implemented reads were not distinguished: %+v", caps)
	}
}

func TestAdapterSupportsConfiguredCanonicalCameraID(t *testing.T) {
	var origin string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/soap+xml")
		switch r.URL.Path {
		case "/device":
			if strings.Contains(readTestBody(r), "GetDeviceInformation") {
				ioWrite(w, deviceInfoFixture)
			} else {
				ioWrite(w, capabilityFixture(origin))
			}
		case "/media":
			ioWrite(w, profilesFixture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	origin = server.URL
	source := testSource("dlink-camera-lab")
	adapter, err := NewAdapter([]DeviceConfig{{Key: "dlink", Label: "D-Link", CanonicalID: "TM-CAM-0003", Endpoint: server.URL + "/device", Source: source}}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	camera, err := adapter.ReadCamera(context.Background(), "TM-CAM-0003")
	if err != nil {
		t.Fatal(err)
	}
	if camera.ID != "TM-CAM-0003" {
		t.Fatalf("camera ID = %q, want configured ID", camera.ID)
	}
}

func TestAdapterRejectsDuplicateConfiguredSourceIdentity(t *testing.T) {
	source := testSource("camera-source")
	_, err := NewAdapter([]DeviceConfig{{Key: "same", Endpoint: "http://camera.test/onvif/device", Source: source}, {Key: "same", Endpoint: "http://other.test/onvif/device", Source: source}}, time.Second)
	if err == nil {
		t.Fatal("duplicate local camera key in one SourceSystem accepted")
	}
}

func testSource(id string) domain.SourceSystem {
	return domain.SourceSystem{ID: domain.SourceSystemID(id), Name: "Lab cameras", Type: domain.SourceCamera, Deployment: "test", Adapter: domain.AdapterReference{Type: "onvif", Version: "read-only-1"}, Availability: domain.SourceAvailabilityUnknown}
}
func readTestBody(r *http.Request) string         { data, _ := io.ReadAll(r.Body); return string(data) }
func serverURLFromRequest(r *http.Request) string { return "http://" + r.Host }

const deviceInfoFixture = `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><tds:GetDeviceInformationResponse xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><tds:Manufacturer>ExampleCam</tds:Manufacturer><tds:Model>Indoor 2</tds:Model><tds:FirmwareVersion>1.2.3</tds:FirmwareVersion><tds:SerialNumber>SERIAL-8</tds:SerialNumber><tds:HardwareId>HW-2</tds:HardwareId></tds:GetDeviceInformationResponse></s:Body></s:Envelope>`
const profilesFixture = `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><trt:GetProfilesResponse xmlns:trt="http://www.onvif.org/ver10/media/wsdl"><trt:Profiles token="profile-main"><tt:Name xmlns:tt="http://www.onvif.org/ver10/schema">Main</tt:Name><tt:VideoEncoderConfiguration xmlns:tt="http://www.onvif.org/ver10/schema"><tt:Encoding>H264</tt:Encoding><tt:Resolution><tt:Width>1920</tt:Width><tt:Height>1080</tt:Height></tt:Resolution><tt:RateControl><tt:FrameRateLimit>25</tt:FrameRateLimit></tt:RateControl></tt:VideoEncoderConfiguration></trt:Profiles></trt:GetProfilesResponse></s:Body></s:Envelope>`

func capabilityFixture(origin string) string {
	return `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><tds:GetCapabilitiesResponse xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><tds:Capabilities><tt:Media xmlns:tt="http://www.onvif.org/ver10/schema"><tt:XAddr>` + origin + `/media</tt:XAddr></tt:Media><tt:PTZ xmlns:tt="http://www.onvif.org/ver10/schema"><tt:XAddr>` + origin + `/ptz</tt:XAddr></tt:PTZ></tds:Capabilities></tds:GetCapabilitiesResponse></s:Body></s:Envelope>`
}
