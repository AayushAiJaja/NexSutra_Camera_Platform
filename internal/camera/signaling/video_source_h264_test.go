package cameralink

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type blockingH264Reader struct {
	started chan struct{}
	closed  chan struct{}
}

func TestSyntheticH264SourceFailsClosedForMissingOrInvalidExecutable(t *testing.T) {
	invalid := filepath.Join(t.TempDir(), "not-an-executable-format")
	if err := os.WriteFile(invalid, []byte("not an executable"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, executable := range map[string]string{
		"missing": filepath.Join(t.TempDir(), "missing-ffmpeg"),
		"invalid": invalid,
	} {
		t.Run(name, func(t *testing.T) {
			source := newSyntheticH264Source(320, 240, 15, func(ctx context.Context, _ string, args ...string) *exec.Cmd {
				return exec.CommandContext(ctx, executable, args...)
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := source.Open(ctx); err == nil {
				t.Fatal("source opened without a usable FFmpeg executable")
			}
			if source.cmd != nil {
				t.Fatal("failed FFmpeg startup retained a child command")
			}
			if _, err := source.Read(ctx); err == nil {
				t.Fatal("source produced a frame after FFmpeg startup failed")
			}
			if err := source.Close(); err != nil {
				t.Fatal("close after failed startup:", err)
			}
		})
	}
}

func (r *blockingH264Reader) Read([]byte) (int, error) {
	select {
	case <-r.started:
	default:
		close(r.started)
	}
	<-r.closed
	return 0, io.ErrClosedPipe
}

func (r *blockingH264Reader) Close() error {
	select {
	case <-r.closed:
	default:
		close(r.closed)
	}
	return nil
}

func TestSyntheticH264SourceReadContextCancellationUnblocksRead(t *testing.T) {
	blocked := &blockingH264Reader{started: make(chan struct{}), closed: make(chan struct{})}
	source := newSyntheticH264Source(320, 240, 15, exec.CommandContext)
	source.opened, source.stdout, source.reader = true, blocked, newAnnexBReader(blocked)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := source.Read(ctx); done <- err }()
	select {
	case <-blocked.started:
	case <-time.After(time.Second):
		t.Fatal("Read did not reach its blocking input")
	}
	cancel()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("Read error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Read context cancellation did not unblock the input")
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAnnexBReaderPreservesNALUnitsAcrossStartCodeSizes(t *testing.T) {
	stream := []byte{0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x1f, 0, 0, 1, 0x68, 0xaa, 0, 0, 0, 1, 0x65, 0xbb}
	reader := newAnnexBReader(bytes.NewReader(stream))
	for i, want := range [][]byte{{0x67, 0x42, 0xc0, 0x1f}, {0x68, 0xaa}, {0x65, 0xbb}} {
		got, err := reader.nextNAL()
		if err != nil {
			t.Fatalf("NAL %d: %v", i, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("NAL %d = %x, want %x", i, got, want)
		}
	}
	if _, err := reader.nextNAL(); err != io.EOF {
		t.Fatalf("final read error = %v, want EOF", err)
	}
}

func TestSyntheticH264SourceEmitsAccessUnitsAndRecoversAtIDR(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg with libx264 is required for the H.264 source test")
	}
	source := newSyntheticH264Source(320, 240, 15, exec.CommandContext)
	if err := source.Format().validate(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := source.Open(ctx); err != nil {
		t.Fatal("open H.264 source:", err)
	}
	defer source.Close()

	first, err := source.Read(ctx)
	if err != nil {
		t.Fatal("read first H.264 access unit:", err)
	}
	if first == nil || !first.KeyFrame || first.Timestamp != 0 || first.Timebase != (mediaTimebase{Numerator: 1, Denominator: 15}) {
		t.Fatalf("first access unit metadata = %#v", first)
	}
	if !bytes.Contains(first.Data, []byte{0, 0, 0, 1, 0x67}) || !bytes.Contains(first.Data, []byte{0, 0, 0, 1, 0x68}) || !bytes.Contains(first.Data, []byte{0, 0, 0, 1, 0x65}) {
		t.Fatalf("first keyframe did not retain SPS/PPS/IDR NALs: %x", first.Data[:min(len(first.Data), 32)])
	}
	first.Release()

	var previous *encodedAccessUnit
	for i := 0; i < 34; i++ {
		unit, readErr := source.Read(ctx)
		if readErr != nil {
			t.Fatalf("read access unit %d: %v", i+1, readErr)
		}
		if unit.Timestamp <= first.Timestamp || unit.Timebase.Denominator != 15 || len(unit.Data) == 0 {
			t.Fatalf("invalid access unit %d: %#v", i+1, unit)
		}
		if previous != nil && unit.Timestamp-previous.Timestamp != 1 {
			t.Fatalf("timestamp delta = %d, want one source frame", unit.Timestamp-previous.Timestamp)
		}
		if i < 28 && unit.KeyFrame {
			t.Fatalf("unexpected keyframe at frame %d", i+2)
		}
		if i == 29 && !unit.KeyFrame {
			t.Fatal("expected an IDR keyframe at the configured recovery boundary")
		}
		if i == 29 && (!bytes.Contains(unit.Data, []byte{0, 0, 0, 1, 0x67}) || !bytes.Contains(unit.Data, []byte{0, 0, 0, 1, 0x68}) || !bytes.Contains(unit.Data, []byte{0, 0, 0, 1, 0x65})) {
			t.Fatal("periodic recovery IDR did not repeat SPS/PPS before its IDR NAL")
		}
		unit.Release()
		previous = unit
	}
}

func TestSyntheticH264SourceUsesExactRationalTimebaseAt29FPS(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg with libx264 is required for the H.264 source test")
	}
	source := newSyntheticH264Source(320, 240, 29, exec.CommandContext)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := source.Open(ctx); err != nil {
		t.Fatal("open H.264 source:", err)
	}
	defer source.Close()
	first, err := source.Read(ctx)
	if err != nil {
		t.Fatal("read first frame:", err)
	}
	defer first.Release()
	second, err := source.Read(ctx)
	if err != nil {
		t.Fatal("read second frame:", err)
	}
	defer second.Release()
	if first.Timebase != (mediaTimebase{Numerator: 1, Denominator: 29}) || second.Timestamp-first.Timestamp != 1 {
		t.Fatalf("29 fps timestamps = (%d, %#v), (%d, %#v)", first.Timestamp, first.Timebase, second.Timestamp, second.Timebase)
	}
	duration, err := accessUnitDuration(source.Format(), second, first.Timestamp, first.Timebase, true)
	if err != nil || uint64(duration.Seconds()*90000) != 3103 {
		t.Fatalf("29 fps duration = %s (%d RTP ticks), err=%v", duration, uint64(duration.Seconds()*90000), err)
	}
	var rtpTicks uint64
	previous := second
	for frame := 2; frame < 30; frame++ {
		unit, readErr := source.Read(ctx)
		if readErr != nil {
			t.Fatalf("read frame %d: %v", frame, readErr)
		}
		frameDuration, durationErr := accessUnitDuration(source.Format(), unit, previous.Timestamp, previous.Timebase, true)
		if durationErr != nil {
			t.Fatal(durationErr)
		}
		ticks := uint64(frameDuration.Seconds() * 90000)
		want := uint64(frame*90000/29 - (frame-1)*90000/29)
		if ticks != want {
			t.Fatalf("frame %d RTP duration ticks = %d, want %d", frame, ticks, want)
		}
		rtpTicks += ticks
		previous.Release()
		previous = unit
	}
	previous.Release()
	if rtpTicks != uint64(29*90000/29-90000/29) {
		t.Fatalf("29-frame RTP delta = %d ticks, want %d", rtpTicks, uint64(29*90000/29-90000/29))
	}
}

func TestSyntheticH264SourceCloseUnblocksReadAndReapsProcess(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg with libx264 is required for the H.264 source test")
	}
	source := newSyntheticH264Source(320, 240, 1, exec.CommandContext)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := source.Open(ctx); err != nil {
		t.Fatal("open H.264 source:", err)
	}
	if _, err := source.Read(ctx); err != nil {
		t.Fatal("read initial keyframe:", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := source.Read(context.Background())
		done <- err
	}()
	if err := source.Close(); err != nil {
		t.Fatal("close H.264 source:", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock the pending H.264 read")
	}
	if err := source.Close(); err != nil {
		t.Fatal("second Close:", err)
	}
}
