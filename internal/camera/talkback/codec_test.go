package cameratalkback

import (
	"math"
	"testing"

	"github.com/pion/rtp"
)

func TestEncodeDecodeToneProducesMeasurablePCM(t *testing.T) {
	sink := NewMemorySpeaker(sampleRate * 3)
	for offset := uint64(0); offset < sampleRate*2; offset += 160 {
		pcm := DecodePCMU(EncodeTonePCMU(440, 7000, offset))
		if len(pcm) != 160 {
			t.Fatalf("decoded samples=%d, want 160", len(pcm))
		}
		if err := sink.WritePCM(pcm); err != nil {
			t.Fatal(err)
		}
	}
	stats := sink.Snapshot()
	if stats.Samples != sampleRate*2 {
		t.Fatalf("samples=%d", stats.Samples)
	}
	if stats.RMS < 2500 || stats.RMS > 8000 {
		t.Fatalf("unexpected tone RMS %.1f", stats.RMS)
	}
	if math.Abs(stats.ToneFrequency-440) > 8 {
		t.Fatalf("tone frequency %.1f Hz, want 440±8", stats.ToneFrequency)
	}
}

func TestPCMUDecodesSilence(t *testing.T) {
	payload := make([]byte, 160)
	for i := range payload {
		payload[i] = 0xff
	}
	pcm := DecodePCMU(payload)
	for i, sample := range pcm {
		if sample != 0 {
			t.Fatalf("decoded μ-law silence sample %d=%d", i, sample)
		}
	}
}

func TestMemorySpeakerWindowRMSTracksTalkAndSilence(t *testing.T) {
	sink := NewMemorySpeaker(sampleRate * 2)
	tone := DecodePCMU(EncodeTonePCMU(440, 7000, 0))
	for i := 0; i < speakerWindowSamples/len(tone); i++ {
		if err := sink.WritePCM(tone); err != nil {
			t.Fatal(err)
		}
	}
	active := sink.Snapshot()
	if active.WindowSamples != speakerWindowSamples || active.WindowRMS < 2500 {
		t.Fatalf("active rolling window=%+v, want non-silent full window", active)
	}
	silence := make([]int16, speakerWindowSamples)
	if err := sink.WritePCM(silence); err != nil {
		t.Fatal(err)
	}
	idle := sink.Snapshot()
	if idle.WindowRMS != 0 || idle.RMS == 0 {
		t.Fatalf("idle window=%+v, want silent recent window and retained lifetime signal", idle)
	}
}

func TestRTPSequenceValidation(t *testing.T) {
	previous := &rtp.Packet{Header: rtp.Header{SequenceNumber: 65534, Timestamp: 160}}
	current := &rtp.Packet{Header: rtp.Header{SequenceNumber: 1, Timestamp: 640}, Payload: []byte{1}}
	lost, err := ValidatePacketSequence(previous, current)
	if err != nil || lost != 2 {
		t.Fatalf("wraparound loss=(%d,%v), want (2,nil)", lost, err)
	}
	current.SequenceNumber = 65534
	if _, err := ValidatePacketSequence(previous, current); err == nil {
		t.Fatal("duplicate RTP packet accepted")
	}
}

func TestConfigRejectsUnsafePathsAndURLs(t *testing.T) {
	base := Config{CameraID: "cam", Path: "lab-talkback/cam", BaseURL: "http://mediamtx:8889", Username: "publisher", Password: "p", ReaderUsername: "reader", ReaderPassword: "r"}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Path = "../other" },
		func(c *Config) { c.BaseURL = "http://user:pass@mediamtx:8889" },
		func(c *Config) { c.ReaderPassword = "" },
	} {
		bad := base
		mutate(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid config accepted: %+v", bad)
		}
	}
}
