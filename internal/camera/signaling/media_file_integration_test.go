package cameralink

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

type receivedRTP struct {
	kind      webrtc.RTPCodecType
	timestamp uint32
	payload   []byte
}

func TestFileMediaVideoOnlyProducesSilentPCMU(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is required for the file media integration test")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is required for the file media integration test")
	}

	root := t.TempDir()
	fixture := filepath.Join(root, "video only fixture.mkv")
	runFixtureFFmpeg(t, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15",
		"-t", "2", "-an", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-threads", "1",
		"-pix_fmt", "yuv420p", "-f", "matroska", "-y", fixture,
	)
	streams := probeFixtureStreams(t, fixture)
	if len(streams) != 1 || streams[0].CodecType != "video" || streams[0].CodecName != "vp8" {
		t.Fatalf("expected video-only VP8 fixture, got %+v", streams)
	}

	video, audio := testTracks(t)
	peer, remoteTracks, packets := connectLocalMediaPeer(t, video, audio)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		peer.close()
	}()

	ready := make(chan error, 1)
	var readyOnce sync.Once
	producerDone := make(chan error, 1)
	go func() {
		producerDone <- runFileMediaWithRootAndCommand(ctx, video, audio, func(err error) {
			readyOnce.Do(func() { ready <- err })
		}, root, fixture, 640, 360, 15, exec.CommandContext)
	}()

	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("video-only producer failed to become ready: %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("video-only producer did not reach readiness")
	}

	deadline := time.After(5 * time.Second)
	var audioPackets int
	var lastAudioTimestamp uint32
	var videoFrames map[uint32]struct{} = make(map[uint32]struct{})
	for audioPackets < 8 || len(videoFrames) < 2 {
		select {
		case remote := <-remoteTracks:
			if remote == nil {
				t.Fatal("WebRTC track ended before receiving media")
			}
		case packet := <-packets:
			if packet.kind == webrtc.RTPCodecTypeAudio {
				if len(packet.payload) != 160 {
					t.Fatalf("PCMU payload length=%d, want 160 samples", len(packet.payload))
				}
				for i, sample := range packet.payload {
					if sample != 0xff {
						t.Fatalf("silent PCMU payload byte %d = 0x%02x, want μ-law silence 0xff", i, sample)
					}
				}
				if audioPackets > 0 && int32(packet.timestamp-lastAudioTimestamp) <= 0 {
					t.Fatalf("PCMU RTP timestamp did not advance: previous=%d current=%d", lastAudioTimestamp, packet.timestamp)
				}
				lastAudioTimestamp = packet.timestamp
				audioPackets++
			} else if packet.kind == webrtc.RTPCodecTypeVideo {
				videoFrames[packet.timestamp] = struct{}{}
			}
		case <-deadline:
			t.Fatalf("timed out receiving silent PCMU and VP8; audio packets=%d video frames=%d", audioPackets, len(videoFrames))
		}
	}

	cancel()
	select {
	case err := <-producerDone:
		if err != nil {
			t.Fatalf("producer did not stop cleanly: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("file producer did not exit after cancellation")
	}
}

func TestFileMediaLoopTimestampResetKeepsVideoAndAudio(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is required for the file media loop integration test")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is required for the file media loop integration test")
	}
	root := t.TempDir()
	fixture := filepath.Join(root, "short looping vp8.mkv")
	runFixtureFFmpeg(t, ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15", "-t", "0.4", "-an", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-threads", "1", "-pix_fmt", "yuv420p", "-f", "matroska", "-y", fixture)
	video, audio := testTracks(t)
	peer, remoteTracks, packets := connectLocalMediaPeer(t, video, audio)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); peer.close() }()
	ready := make(chan error, 1)
	producerDone := make(chan error, 1)
	go func() {
		producerDone <- runFileMediaWithRootAndCommand(ctx, video, audio, func(err error) { ready <- err }, root, fixture, 640, 360, 15, exec.CommandContext)
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("looping file source failed startup: %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("looping file source did not become ready")
	}
	videoCount, audioCount := 0, 0
	var priorVideo, priorAudio uint32
	seenVideo, seenAudio := false, false
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for videoCount < 20 || audioCount < 40 {
		select {
		case track := <-remoteTracks:
			if track == nil {
				t.Fatal("looping file track ended")
			}
		case packet := <-packets:
			if packet.kind == webrtc.RTPCodecTypeVideo {
				if seenVideo && packet.timestamp != priorVideo && int32(packet.timestamp-priorVideo) <= 0 {
					t.Fatalf("video RTP timestamp regressed across file loop: %d -> %d", priorVideo, packet.timestamp)
				}
				if !seenVideo || packet.timestamp != priorVideo {
					videoCount++
				}
				seenVideo, priorVideo = true, packet.timestamp
			} else {
				if seenAudio && int32(packet.timestamp-priorAudio) <= 0 {
					t.Fatalf("audio RTP timestamp regressed: %d -> %d", priorAudio, packet.timestamp)
				}
				seenAudio, priorAudio = true, packet.timestamp
				audioCount++
			}
		case <-deadline.C:
			t.Fatalf("loop playback stalled: video packets=%d audio packets=%d", videoCount, audioCount)
		}
	}
	cancel()
	select {
	case err := <-producerDone:
		if err != nil {
			t.Fatalf("looping producer cleanup: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("looping producer ignored cancellation")
	}
}

func TestFileMediaRejectsCorruptAndNoVideoWithoutStartingProducer(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is required for file media rejection tests")
	}
	root := t.TempDir()
	valid := filepath.Join(root, "valid.mkv")
	runFixtureFFmpeg(t, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=8000",
		"-t", "1", "-vn", "-c:a", "pcm_mulaw", "-ar", "8000", "-ac", "1", "-f", "matroska", "-y", valid,
	)
	corrupt := filepath.Join(root, "corrupt.mkv")
	if err := os.WriteFile(corrupt, []byte("not a media container\x00\xff"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, fixture := range []string{corrupt, valid} {
		t.Run(filepath.Base(fixture), func(t *testing.T) {
			video, audio := testTracks(t)
			var ffmpegStarts atomic.Int32
			runner := func(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error)) error {
				return runFileMediaWithRootAndCommand(ctx, video, audio, ready, root, fixture, 640, 360, 15, func(ctx context.Context, name string, args ...string) *exec.Cmd {
					if name == "ffmpeg" {
						ffmpegStarts.Add(1)
					}
					return exec.CommandContext(ctx, name, args...)
				})
			}
			controller := newMediaController(runner, video, audio, nil)
			if err := controller.Start(context.Background()); err == nil {
				t.Fatal("invalid video source unexpectedly started")
			}
			state := controller.Snapshot()
			if state.State != "FAILED" || state.Streaming || state.Error == "" {
				t.Fatalf("invalid source produced incorrect runtime state: %+v", state)
			}
			if got := ffmpegStarts.Load(); got != 0 {
				t.Fatalf("FFmpeg producer started %d times for rejected input", got)
			}
			if err := controller.Stop(context.Background()); err != nil {
				t.Fatalf("repeated stop after failure: %v", err)
			}
			if state := controller.Snapshot(); state.State != "STOPPED" || state.Streaming {
				t.Fatalf("stop did not clear failed state: %+v", state)
			}
		})
	}
}

func TestFileMediaReapsProcessWhenFirstFrameFails(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is required for file media startup cleanup tests")
	}
	root := t.TempDir()
	fixture := filepath.Join(root, "probeable-but-empty-frames.mkv")
	runFixtureFFmpeg(t, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15",
		"-t", "1", "-an", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-threads", "1",
		"-f", "matroska", "-y", fixture,
	)
	video, audio := testTracks(t)
	var child *exec.Cmd
	runner := func(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error)) error {
		return runFileMediaWithRootAndCommand(ctx, video, audio, ready, root, fixture, 640, 360, 15, func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
			child = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFileProducerProcessHelper$", "--", "--file-producer-helper")
			return child
		})
	}
	controller := newMediaController(runner, video, audio, nil)
	if err := controller.Start(context.Background()); err == nil {
		t.Fatal("producer without a decodable first frame unexpectedly started")
	}
	if state := controller.Snapshot(); state.State != "FAILED" || state.Streaming || state.Error == "" {
		t.Fatalf("first-frame failure produced incorrect runtime state: %+v", state)
	}
	if child == nil || child.ProcessState == nil {
		t.Fatalf("producer process was not reaped after first-frame failure: %#v", child)
	}
	if err := controller.Stop(context.Background()); err != nil {
		t.Fatalf("stop after startup failure: %v", err)
	}
}

func TestFileProducerProcessHelper(t *testing.T) {
	helper := false
	for _, arg := range os.Args {
		if arg == "--file-producer-helper" {
			helper = true
		}
	}
	if !helper {
		return
	}
	header := make([]byte, 32)
	copy(header[:4], "DKIF")
	copy(header[8:12], "VP80")
	binary.LittleEndian.PutUint32(header[16:20], 15)
	binary.LittleEndian.PutUint32(header[20:24], 1)
	_, _ = os.Stdout.Write(header)
	os.Exit(0)
}

type fixtureStream struct {
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
}

func probeFixtureStreams(t *testing.T, fixture string) []fixtureStream {
	t.Helper()
	cmd := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name", "-of", "json", fixture)
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("ffprobe fixture: %v", err)
	}
	var result struct {
		Streams []fixtureStream `json:"streams"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("decode ffprobe output: %v", err)
	}
	return result.Streams
}

func runFixtureFFmpeg(t *testing.T, ffmpeg string, args ...string) {
	t.Helper()
	output, err := exec.Command(ffmpeg, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("create deterministic media fixture: %v: %s", err, output)
	}
}

type localMediaPeer struct {
	offerer  *webrtc.PeerConnection
	answerer *webrtc.PeerConnection
}

func (p *localMediaPeer) close() {
	if p != nil {
		_ = p.offerer.Close()
		_ = p.answerer.Close()
	}
}

func connectLocalMediaPeer(t *testing.T, video, audio *webrtc.TrackLocalStaticSample) (*localMediaPeer, <-chan *webrtc.TrackRemote, <-chan receivedRTP) {
	t.Helper()
	offerer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	answerer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = offerer.Close()
		t.Fatal(err)
	}
	peer := &localMediaPeer{offerer: offerer, answerer: answerer}
	tracks := make(chan *webrtc.TrackRemote, 2)
	packets := make(chan receivedRTP, 256)
	answerer.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		tracks <- track
		go func() {
			for {
				packet, _, readErr := track.ReadRTP()
				if readErr != nil {
					return
				}
				copyPayload := append([]byte(nil), packet.Payload...)
				select {
				case packets <- receivedRTP{kind: track.Kind(), timestamp: packet.Timestamp, payload: copyPayload}:
				default:
				}
			}
		}()
	})
	if _, err = offerer.AddTrack(video); err != nil {
		peer.close()
		t.Fatal(err)
	}
	if _, err = offerer.AddTrack(audio); err != nil {
		peer.close()
		t.Fatal(err)
	}
	offer, err := offerer.CreateOffer(nil)
	if err != nil {
		peer.close()
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(offerer)
	if err = offerer.SetLocalDescription(offer); err != nil {
		peer.close()
		t.Fatal(err)
	}
	select {
	case <-gathered:
	case <-time.After(5 * time.Second):
		peer.close()
		t.Fatal("local offer ICE gathering timed out")
	}
	if err = answerer.SetRemoteDescription(*offerer.LocalDescription()); err != nil {
		peer.close()
		t.Fatal(err)
	}
	answer, err := answerer.CreateAnswer(nil)
	if err != nil {
		peer.close()
		t.Fatal(err)
	}
	gathered = webrtc.GatheringCompletePromise(answerer)
	if err = answerer.SetLocalDescription(answer); err != nil {
		peer.close()
		t.Fatal(err)
	}
	select {
	case <-gathered:
	case <-time.After(5 * time.Second):
		peer.close()
		t.Fatal("local answer ICE gathering timed out")
	}
	if err = offerer.SetRemoteDescription(*answerer.LocalDescription()); err != nil {
		peer.close()
		t.Fatal(err)
	}
	connected := make(chan struct{})
	offerer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			select {
			case <-connected:
			default:
				close(connected)
			}
		}
	})
	if offerer.ConnectionState() != webrtc.PeerConnectionStateConnected {
		select {
		case <-connected:
		case <-time.After(5 * time.Second):
			peer.close()
			t.Fatal("local WebRTC peers did not connect")
		}
	}
	return peer, tracks, packets
}
