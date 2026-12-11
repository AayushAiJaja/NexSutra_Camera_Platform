package main

import "testing"

func TestProvisionForCameraRequiresOneMatchingActiveDevice(t *testing.T) {
	valid := `{"device_id":"device-a","camera_id":"camera-a","enrollment_credential":"a-long-generated-device-secret-0001","allowed_commands":["ping"]}`
	provision, err := provisionForCamera("camera-a", valid)
	if err != nil {
		t.Fatal(err)
	}
	if provision.DeviceID != "device-a" || provision.CameraID != "camera-a" {
		t.Fatalf("unexpected provision mapping: device=%q camera=%q", provision.DeviceID, provision.CameraID)
	}
	invalid := []string{
		"",
		`{"device_id":"device-a","camera_id":"camera-b","enrollment_credential":"a-long-generated-device-secret-0001","allowed_commands":["ping"]}`,
		`{"device_id":"device-a","camera_id":"camera-a","enrollment_credential":"a-long-generated-device-secret-0001","allowed_commands":["ping"],"revoked":true}`,
		`{"device_id":"device-a","camera_id":"camera-a","enrollment_credential":"replace_with_random_credential_camera_0005","allowed_commands":["ping"]}`,
	}
	for index, raw := range invalid {
		if _, err := provisionForCamera("camera-a", raw); err == nil {
			t.Fatalf("invalid process provision %d was accepted", index)
		}
	}
}
