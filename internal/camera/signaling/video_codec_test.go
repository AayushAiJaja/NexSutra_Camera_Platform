package cameralink

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

func TestServerVideoCodecIsOptInAndRejectsMismatchedRTPTracks(t *testing.T) {
	base := map[string]string{"camera": "camera-token"}
	paths := map[string]string{"camera": "camera-path"}
	vp8, err := NewServer(base, "control-token", "", paths)
	if err != nil {
		t.Fatal(err)
	}
	if vp8.videoCodec != videoCodecVP8 {
		t.Fatalf("default server codec = %q, want VP8", vp8.videoCodec)
	}
	h264, err := NewServerWithVideoCodec(base, "control-token", "", paths, "h264", "development")
	if err != nil {
		t.Fatal(err)
	}
	if h264.videoCodec != videoCodecH264 {
		t.Fatalf("configured server codec = %q, want H.264", h264.videoCodec)
	}
	if !h264.incomingVideoCodecMatches(webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: h264SDPFmtpLine,
	}}) {
		t.Fatal("matching H.264/90kHz/profile/packetization was rejected")
	}
	for _, codec := range []webrtc.RTPCodecParameters{
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}},
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 48000, SDPFmtpLine: h264SDPFmtpLine}},
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "packetization-mode=0;profile-level-id=42c01f"}},
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: "packetization-mode=1;profile-level-id=64001f"}},
	} {
		if h264.incomingVideoCodecMatches(codec) {
			t.Fatalf("mismatched codec unexpectedly accepted: %#v", codec)
		}
	}
	if _, err = NewServerWithVideoCodec(base, "control-token", "", paths, "h265", "development"); err == nil {
		t.Fatal("unsupported codec unexpectedly accepted")
	}
	if _, err = NewServerWithVideoCodec(base, "control-token", "", paths, "h264", "production"); err == nil {
		t.Fatal("experimental H.264 server was accepted outside development")
	}
}

func TestH264PionTrackEmitsRFC6184RTPAnd90KHzTimestamps(t *testing.T) {
	engine, err := newH264MediaEngine(90000, h264SDPFmtpLine)
	if err != nil {
		t.Fatal(err)
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(engine))
	senderPC, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer senderPC.Close()
	receiverPC, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer receiverPC.Close()

	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: h264SDPFmtpLine,
	}, "video", "h264-rtp-test")
	if err != nil {
		t.Fatal(err)
	}
	sender, err := senderPC.AddTrack(track)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, readErr := sender.Read(buf); readErr != nil {
				return
			}
		}
	}()

	packets := make(chan *rtp.Packet, 32)
	codec := make(chan webrtc.RTPCodecParameters, 1)
	receiverPC.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		codec <- remote.Codec()
		for {
			packet, _, readErr := remote.ReadRTP()
			if readErr != nil {
				return
			}
			packets <- packet
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	offer, err := senderPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	complete := webrtc.GatheringCompletePromise(senderPC)
	if err = senderPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-complete:
	case <-ctx.Done():
		t.Fatal("sender ICE gathering timed out")
	}
	if err = receiverPC.SetRemoteDescription(*senderPC.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := receiverPC.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	complete = webrtc.GatheringCompletePromise(receiverPC)
	if err = receiverPC.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-complete:
	case <-ctx.Done():
		t.Fatal("receiver ICE gathering timed out")
	}
	if err = senderPC.SetRemoteDescription(*receiverPC.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	connected := make(chan struct{})
	go func() {
		for senderPC.ConnectionState() != webrtc.PeerConnectionStateConnected {
			if senderPC.ConnectionState() == webrtc.PeerConnectionStateFailed || ctx.Err() != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		close(connected)
	}()
	select {
	case <-connected:
	case <-ctx.Done():
		t.Fatal("Pion peers did not connect")
	}

	format := videoFormat{Codec: videoCodecH264, Profile: h264ProfileLevelID, SDPFmtpLine: h264SDPFmtpLine, ClockRate: 90000, Width: 320, Height: 240, NominalDuration: time.Second / 15}
	firstAU := []byte{0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x1f, 0xaa, 0, 0, 1, 0x68, 0xce, 0x06, 0, 0, 0, 1, 0x65, 0x88, 0x84}
	secondAU := []byte{0, 0, 1, 0x65, 0x9a, 0x22, 0x11}
	firstStorage := append([]byte(nil), firstAU...)
	secondStorage := append([]byte(nil), secondAU...)
	firstSource := newScriptedVideoSource(
		h264ReleaseUnit(0, firstStorage, true),
		h264ReleaseUnit(1, secondStorage, true),
	)
	firstSource.format = format
	if err = consumeFiniteH264Source(ctx, firstSource, format, track.WriteSample); err != nil {
		t.Fatal("consume first source:", err)
	}
	if !allBytesEqual(firstStorage, 0xa5) || !allBytesEqual(secondStorage, 0xa5) {
		t.Fatal("source Release did not recycle test access-unit buffers")
	}
	firstFrame := readH264RTPFrame(t, ctx, packets)
	secondFrame := readH264RTPFrame(t, ctx, packets)
	assertRTPFrameHasNALTypes(t, firstFrame, 7, 8, 5)
	assertRTPFrameContainsNAL(t, firstFrame, []byte{0x67, 0x42, 0xc0, 0x1f, 0xaa})
	assertRTPFrameContainsNAL(t, firstFrame, []byte{0x68, 0xce, 0x06})
	assertRTPFrameHasNALTypes(t, secondFrame, 5)

	largeIDR := make([]byte, 6000)
	largeIDR[0] = 0x65
	for i := 1; i < len(largeIDR); i++ {
		largeIDR[i] = byte((i % 251) + 1)
	}
	thirdStorage := append([]byte{0, 0, 0, 1}, largeIDR...)
	restartStorage := append([]byte(nil), firstAU...)
	restartKeyframe := h264ReleaseUnit(0, restartStorage, true)
	restartedSource := newScriptedVideoSource(
		restartKeyframe, // A fresh source clock starts at zero.
		h264ReleaseUnit(1, thirdStorage, true),
	)
	if restartKeyframe.Timestamp != 0 {
		t.Fatalf("restarted source timestamp = %d, want reset to zero", restartKeyframe.Timestamp)
	}
	restartedSource.format = format
	if err = consumeFiniteH264Source(ctx, restartedSource, format, track.WriteSample); err != nil {
		t.Fatal("consume restarted source:", err)
	}
	if !allBytesEqual(restartStorage, 0xa5) || !allBytesEqual(thirdStorage, 0xa5) {
		t.Fatal("restarted source Release did not recycle test access-unit buffers")
	}
	restartFrame := readH264RTPFrame(t, ctx, packets)
	fragmentedFrame := readH264RTPFrame(t, ctx, packets)
	assertRTPFrameHasNALTypes(t, restartFrame, 7, 8, 5)
	assertRTPFrameContainsNAL(t, restartFrame, []byte{0x67, 0x42, 0xc0, 0x1f, 0xaa})
	assertRTPFrameContainsNAL(t, restartFrame, []byte{0x68, 0xce, 0x06})
	assertRTPFrameHasNALTypes(t, fragmentedFrame, 5)
	assertH264FUAAReassembles(t, fragmentedFrame, largeIDR)
	select {
	case negotiated := <-codec:
		if negotiated.MimeType != webrtc.MimeTypeH264 || negotiated.PayloadType != 102 || negotiated.ClockRate != 90000 {
			t.Fatalf("negotiated remote codec = %#v", negotiated)
		}
	case <-ctx.Done():
		t.Fatal("remote H.264 track was not observed")
	}
	if secondFrame[0].Timestamp-firstFrame[0].Timestamp != 6000 {
		t.Fatalf("RTP timestamp delta = %d, want 6000", secondFrame[0].Timestamp-firstFrame[0].Timestamp)
	}
	if restartFrame[0].Timestamp-secondFrame[0].Timestamp != 6000 || fragmentedFrame[0].Timestamp-restartFrame[0].Timestamp != 6000 {
		t.Fatalf("RTP timestamps did not remain continuous across source restart: %d, %d, %d, %d", firstFrame[0].Timestamp, secondFrame[0].Timestamp, restartFrame[0].Timestamp, fragmentedFrame[0].Timestamp)
	}
}

func h264ReleaseUnit(timestamp uint64, annexB []byte, keyFrame bool) *encodedAccessUnit {
	return &encodedAccessUnit{
		Data: annexB, Timestamp: timestamp, Timebase: mediaTimebase{Numerator: 1, Denominator: 15}, KeyFrame: keyFrame,
		release: func() {
			for i := range annexB {
				annexB[i] = 0xa5
			}
		},
	}
}

func consumeFiniteH264Source(ctx context.Context, source *scriptedVideoSource, format videoFormat, write func(media.Sample) error) error {
	var readyErr error
	err := consumeEncodedVideo(ctx, source, format, write, func(err error) { readyErr = err })
	if err == nil || err.Error() != "encoded video source ended unexpectedly" {
		return err
	}
	if readyErr != nil {
		return readyErr
	}
	return nil
}

func readH264RTPFrame(t *testing.T, ctx context.Context, packets <-chan *rtp.Packet) []*rtp.Packet {
	t.Helper()
	var frame []*rtp.Packet
	for {
		select {
		case packet := <-packets:
			if packet.PayloadType != 102 {
				t.Fatalf("unexpected H.264 RTP payload type: %d", packet.PayloadType)
			}
			if len(packet.Payload) == 0 {
				t.Fatal("empty H.264 RTP payload")
			}
			if len(frame) > 0 && (packet.Timestamp != frame[0].Timestamp || packet.SequenceNumber != frame[len(frame)-1].SequenceNumber+1) {
				t.Fatalf("RTP access unit has discontinuous sequence/timestamp: packet=%d", len(frame))
			}
			nalType := packet.Payload[0] & 0x1f
			if nalType != 24 && nalType != 28 && (nalType == 0 || nalType > 23) {
				t.Fatalf("invalid RFC 6184 payload NAL type %d", nalType)
			}
			frame = append(frame, packet)
			if packet.Marker {
				return frame
			}
		case <-ctx.Done():
			t.Fatal("timed out reading H.264 RTP access unit:", ctx.Err())
		}
	}
}

func allBytesEqual(data []byte, value byte) bool {
	for _, item := range data {
		if item != value {
			return false
		}
	}
	return true
}

func assertRTPFrameHasNALTypes(t *testing.T, packets []*rtp.Packet, want ...byte) {
	t.Helper()
	seen := make(map[byte]bool)
	for _, packet := range packets {
		typ := packet.Payload[0] & 0x1f
		switch typ {
		case 24: // STAP-A, containing one or more length-prefixed NAL units.
			for offset := 1; offset < len(packet.Payload); {
				if offset+2 > len(packet.Payload) {
					t.Fatalf("truncated STAP-A length in payload %x", packet.Payload)
				}
				size := int(binary.BigEndian.Uint16(packet.Payload[offset : offset+2]))
				offset += 2
				if size == 0 || offset+size > len(packet.Payload) {
					t.Fatalf("invalid STAP-A NAL size %d", size)
				}
				seen[packet.Payload[offset]&0x1f] = true
				offset += size
			}
		case 28: // FU-A: NAL type is in the FU header.
			if len(packet.Payload) < 2 {
				t.Fatal("truncated FU-A header")
			}
			seen[packet.Payload[1]&0x1f] = true
		default:
			seen[typ] = true
		}
	}
	for _, typ := range want {
		if !seen[typ] {
			t.Fatalf("RTP access unit does not contain NAL type %d: packets=%v", typ, packets)
		}
	}
}

func assertRTPFrameContainsNAL(t *testing.T, packets []*rtp.Packet, want []byte) {
	t.Helper()
	for _, packet := range packets {
		typ := packet.Payload[0] & 0x1f
		if typ == 24 {
			for offset := 1; offset+2 <= len(packet.Payload); {
				size := int(binary.BigEndian.Uint16(packet.Payload[offset : offset+2]))
				offset += 2
				if size <= 0 || offset+size > len(packet.Payload) {
					t.Fatalf("invalid STAP-A NAL size %d", size)
				}
				if bytes.Equal(packet.Payload[offset:offset+size], want) {
					return
				}
				offset += size
			}
			continue
		}
		if typ < 24 && bytes.Equal(packet.Payload, want) {
			return
		}
	}
	t.Fatalf("RTP access unit does not contain expected NAL %x", want)
}

func assertH264FUAAReassembles(t *testing.T, packets []*rtp.Packet, wantNAL []byte) {
	t.Helper()
	var reconstructed []byte
	startCount, endCount, fragmentCount := 0, 0, 0
	for _, packet := range packets {
		if packet.Payload[0]&0x1f != 28 {
			continue
		}
		if len(packet.Payload) < 3 {
			t.Fatal("truncated FU-A payload")
		}
		fuHeader := packet.Payload[1]
		if fuHeader&0x80 != 0 {
			startCount++
			reconstructed = append(reconstructed, (packet.Payload[0]&0xe0)|(fuHeader&0x1f))
		} else if fragmentCount == 0 {
			t.Fatal("FU-A stream does not begin with a start fragment")
		}
		if fuHeader&0x40 != 0 {
			endCount++
		}
		reconstructed = append(reconstructed, packet.Payload[2:]...)
		fragmentCount++
	}
	if startCount != 1 || endCount != 1 || fragmentCount < 2 {
		t.Fatalf("FU-A start/end/fragments = %d/%d/%d, want 1/1/at least 2", startCount, endCount, fragmentCount)
	}
	if !bytes.Equal(reconstructed, wantNAL) {
		t.Fatalf("FU-A reassembly differs: got %d bytes, want %d", len(reconstructed), len(wantNAL))
	}
}
