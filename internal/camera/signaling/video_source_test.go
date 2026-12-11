package cameralink

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

type scriptedVideoSource struct {
	format          videoFormat
	mu              sync.Mutex
	units           []*encodedAccessUnit
	openErr         error
	blockAfterUnits bool
	blockUntilClose bool
	terminalUnit    *encodedAccessUnit
	terminalErr     error
	terminalSent    bool
	closeCh         chan struct{}
	openStarted     chan struct{}
	blockOpen       bool
	opened          atomic.Int32
	closed          atomic.Int32
	closeOnce       sync.Once
}

func newScriptedVideoSource(units ...*encodedAccessUnit) *scriptedVideoSource {
	return &scriptedVideoSource{format: videoFormat{Codec: videoCodecVP8, Profile: "0", ClockRate: 90000, Width: 640, Height: 360, NominalDuration: 20 * time.Millisecond}, units: units, closeCh: make(chan struct{}), openStarted: make(chan struct{})}
}

func (s *scriptedVideoSource) Format() videoFormat { return s.format }
func (s *scriptedVideoSource) Open(ctx context.Context) error {
	s.opened.Add(1)
	if s.blockOpen {
		close(s.openStarted)
		<-ctx.Done()
		return ctx.Err()
	}
	return s.openErr
}
func (s *scriptedVideoSource) Read(ctx context.Context) (*encodedAccessUnit, error) {
	s.mu.Lock()
	if len(s.units) > 0 {
		unit := s.units[0]
		s.units = s.units[1:]
		s.mu.Unlock()
		return unit, nil
	}
	block := s.blockAfterUnits
	blockUntilClose := s.blockUntilClose
	terminalUnit, terminalErr := s.terminalUnit, s.terminalErr
	terminalSent := s.terminalSent
	if terminalUnit != nil && !terminalSent {
		s.terminalSent = true
		s.mu.Unlock()
		return terminalUnit, terminalErr
	}
	s.mu.Unlock()
	if blockUntilClose {
		<-s.closeCh
		return nil, ctx.Err()
	}
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, io.EOF
}
func (s *scriptedVideoSource) Close() error {
	s.closeOnce.Do(func() { s.closed.Add(1); close(s.closeCh) })
	return nil
}

func accessUnit(pts uint64, keyFrame, discontinuity bool, release func()) *encodedAccessUnit {
	return &encodedAccessUnit{Data: []byte{0x10, 0x20}, Timestamp: pts, Timebase: mediaTimebase{Numerator: 1, Denominator: 90000}, KeyFrame: keyFrame, Discontinuity: discontinuity, release: release}
}

func TestEncodedVideoSourceOpenReadCloseLifecycle(t *testing.T) {
	unit := accessUnit(0, true, false, nil)
	source := newScriptedVideoSource(unit)
	var readiness []error
	err := runVideoSourceWithAudio(context.Background(), func() encodedVideoSource { return source }, testVideoTrack(t), nil, nil, func(err error) { readiness = append(readiness, err) })
	if err == nil || err.Error() != "encoded video source ended unexpectedly" {
		t.Fatalf("finite source error=%v", err)
	}
	if source.opened.Load() != 1 || source.closed.Load() != 1 {
		t.Fatalf("source lifecycle open=%d close=%d", source.opened.Load(), source.closed.Load())
	}
	if len(readiness) != 1 || readiness[0] != nil {
		t.Fatalf("readiness callbacks=%v", readiness)
	}
}

func TestEncodedVideoReadCancellationClosesSource(t *testing.T) {
	source := newScriptedVideoSource(accessUnit(0, true, false, nil))
	source.blockUntilClose = true
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan error, 1)
	done := make(chan error, 1)
	go func() {
		done <- runVideoSourceWithAudio(ctx, func() encodedVideoSource { return source }, testVideoTrack(t), nil, nil, func(err error) { ready <- err })
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("source failed before blocking read: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("source did not produce first access unit")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancelled source returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocking read ignored cancellation")
	}
	if source.closed.Load() != 1 {
		t.Fatalf("source close count=%d", source.closed.Load())
	}
}

func TestEncodedVideoOpenHonorsCancellationAndClosesPartialSource(t *testing.T) {
	source := newScriptedVideoSource()
	source.blockOpen = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runVideoSourceWithAudio(ctx, func() encodedVideoSource { return source }, testVideoTrack(t), nil, nil, func(error) {})
	}()
	select {
	case <-source.openStarted:
	case <-time.After(time.Second):
		t.Fatal("source Open did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Open cancellation error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("source Open ignored cancellation")
	}
	if source.closed.Load() != 1 {
		t.Fatalf("partial source close count=%d", source.closed.Load())
	}
}

func TestAccessUnitReturnedWithErrorIsReleased(t *testing.T) {
	var releases atomic.Int32
	unit := accessUnit(0, true, false, func() { releases.Add(1) })
	source := newScriptedVideoSource()
	source.terminalUnit = unit
	source.terminalErr = io.EOF
	err := consumeEncodedVideo(context.Background(), source, source.Format(), func(media.Sample) error { return nil }, func(error) {})
	if err == nil || releases.Load() != 1 || unit.Data != nil {
		t.Fatalf("unit+error cleanup err=%v releases=%d retained=%t", err, releases.Load(), unit.Data != nil)
	}
}

func TestAccessUnitBufferReleasedExactlyOnceOnWriteFailure(t *testing.T) {
	var releases atomic.Int32
	unit := accessUnit(0, true, false, func() { releases.Add(1) })
	source := newScriptedVideoSource(unit)
	var readyErr error
	err := consumeEncodedVideo(context.Background(), source, source.Format(), func(media.Sample) error { return errors.New("write failed") }, func(err error) { readyErr = err })
	if err == nil || readyErr == nil {
		t.Fatalf("write failure was not surfaced: err=%v ready=%v", err, readyErr)
	}
	if releases.Load() != 1 || unit.Data != nil {
		t.Fatalf("buffer release count=%d data retained=%t", releases.Load(), unit.Data != nil)
	}
	unit.Release()
	if releases.Load() != 1 {
		t.Fatalf("repeated Release invoked callback %d times", releases.Load())
	}
}

func TestTimestampConversionAndDiscontinuityHandling(t *testing.T) {
	format := newScriptedVideoSource().Format()
	var releases atomic.Int32
	units := []*encodedAccessUnit{
		accessUnit(9000, true, false, func() { releases.Add(1) }),
		accessUnit(12000, false, false, func() { releases.Add(1) }),
		accessUnit(0, true, true, func() { releases.Add(1) }),
	}
	source := newScriptedVideoSource(units...)
	var got []time.Duration
	_ = consumeEncodedVideo(context.Background(), source, format, func(sample media.Sample) error { got = append(got, sample.Duration); return nil }, func(error) {})
	want := []time.Duration{20 * time.Millisecond, time.Second * 3000 / 90000, 20 * time.Millisecond}
	if len(got) != len(want) {
		t.Fatalf("sample durations=%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("duration[%d]=%s want %s", i, got[i], want[i])
		}
	}
	if releases.Load() != int32(len(units)) {
		t.Fatalf("successful unit release count=%d want %d", releases.Load(), len(units))
	}
	if !units[0].KeyFrame || units[1].KeyFrame || !units[2].Discontinuity || !units[2].KeyFrame {
		t.Fatal("keyframe/discontinuity metadata was not retained on access units")
	}
}

func TestDiscontinuityDropsDeltaFramesUntilKeyframe(t *testing.T) {
	format := newScriptedVideoSource().Format()
	var releases atomic.Int32
	units := []*encodedAccessUnit{
		accessUnit(0, true, false, func() { releases.Add(1) }),
		accessUnit(30, false, true, func() { releases.Add(1) }),
		accessUnit(60, false, false, func() { releases.Add(1) }),
		accessUnit(90, true, false, func() { releases.Add(1) }),
	}
	source := newScriptedVideoSource(units...)
	var written [][]byte
	_ = consumeEncodedVideo(context.Background(), source, format, func(sample media.Sample) error {
		written = append(written, append([]byte(nil), sample.Data...))
		return nil
	}, func(error) {})
	if len(written) != 2 {
		t.Fatalf("written access units=%d, want initial and post-discontinuity keyframes only", len(written))
	}
	if units[1].Data != nil || units[2].Data != nil {
		t.Fatal("discarded delta-frame buffers were not released")
	}
	if releases.Load() != int32(len(units)) {
		t.Fatalf("successful/dropped release count=%d want %d", releases.Load(), len(units))
	}
}

func TestIVFParserPreservesTimestampAndVP8KeyframeMetadata(t *testing.T) {
	var stream []byte
	header := make([]byte, 32)
	copy(header[:4], "DKIF")
	copy(header[8:12], "VP80")
	binary.LittleEndian.PutUint32(header[16:20], 30)
	binary.LittleEndian.PutUint32(header[20:24], 1)
	stream = append(stream, header...)
	appendFrame := func(pts uint64, frame byte) {
		frameHeader := make([]byte, 12)
		binary.LittleEndian.PutUint32(frameHeader[:4], 1)
		binary.LittleEndian.PutUint64(frameHeader[4:12], pts)
		stream = append(stream, frameHeader...)
		stream = append(stream, frame)
	}
	appendFrame(100, 0x00)
	appendFrame(103, 0x01)
	reader := bytes.NewReader(stream)
	timebase, fps, err := readIVFHeaderMetadata(reader)
	if err != nil || fps != 30 || timebase != (mediaTimebase{Numerator: 1, Denominator: 30}) {
		t.Fatalf("metadata timebase=%+v fps=%d err=%v", timebase, fps, err)
	}
	first, err := readIVFAccessUnit(reader, timebase)
	if err != nil || first.Timestamp != 100 || !first.KeyFrame {
		t.Fatalf("first unit=%+v err=%v", first, err)
	}
	second, err := readIVFAccessUnit(reader, timebase)
	if err != nil || second.Timestamp != 103 || second.KeyFrame {
		t.Fatalf("second unit=%+v err=%v", second, err)
	}
}

func TestIVFSourceMarksTimestampResetAsDiscontinuity(t *testing.T) {
	var stream []byte
	header := make([]byte, 32)
	copy(header[:4], "DKIF")
	copy(header[8:12], "VP80")
	binary.LittleEndian.PutUint32(header[16:20], 30)
	binary.LittleEndian.PutUint32(header[20:24], 1)
	stream = append(stream, header...)
	for _, item := range []struct {
		timestamp uint64
		frame     byte
	}{{10, 0}, {11, 1}, {0, 0}} {
		frameHeader := make([]byte, 12)
		binary.LittleEndian.PutUint32(frameHeader[:4], 1)
		binary.LittleEndian.PutUint64(frameHeader[4:12], item.timestamp)
		stream = append(stream, frameHeader...)
		stream = append(stream, item.frame)
	}
	source := newIVFReaderSource(io.NopCloser(bytes.NewReader(stream)), videoFormat{Codec: videoCodecVP8, Profile: "0", ClockRate: 90000, Width: 640, Height: 360, NominalDuration: time.Second / 30})
	if err := source.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	for i := 0; i < 3; i++ {
		unit, err := source.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if unit.Discontinuity != (i == 2) {
			t.Fatalf("unit %d discontinuity=%t", i, unit.Discontinuity)
		}
		unit.Release()
	}
}

func TestSyntheticVP8SourceProducesEncodedAccessUnits(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for the synthetic VP8 source integration test")
	}
	source := newSyntheticVP8Source(320, 240, 15, exec.CommandContext)
	format := source.Format()
	if err := format.validate(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := source.Open(ctx); err != nil {
		t.Fatalf("open source: %v", err)
	}
	defer source.Close()
	first, err := source.Read(ctx)
	if err != nil {
		t.Fatalf("read first access unit: %v", err)
	}
	if len(first.Data) == 0 || !first.KeyFrame || first.Timebase != (mediaTimebase{Numerator: 1, Denominator: 15}) {
		t.Fatalf("unexpected first access unit: bytes=%d keyframe=%t timebase=%+v", len(first.Data), first.KeyFrame, first.Timebase)
	}
	first.Release()
	second, err := source.Read(ctx)
	if err != nil {
		t.Fatalf("read second access unit: %v", err)
	}
	defer second.Release()
	if second.Timestamp <= first.Timestamp {
		t.Fatalf("source timestamps did not advance: %d -> %d", first.Timestamp, second.Timestamp)
	}
}

func TestSourceControllerRestartAndOpenFailureCleanup(t *testing.T) {
	video, audio := testTracks(t)
	var created atomic.Int32
	factory := func() encodedVideoSource {
		created.Add(1)
		source := newScriptedVideoSource(accessUnit(0, true, false, nil))
		source.blockAfterUnits = true
		return source
	}
	controller := newMediaControllerWithVideoSource(factory, nil, video, audio, nil)
	for range 2 {
		if err := controller.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		if err := controller.Stop(stopCtx); err != nil {
			cancel()
			t.Fatal(err)
		}
		cancel()
	}
	if created.Load() != 2 {
		t.Fatalf("source instances=%d want 2", created.Load())
	}

	failed := newScriptedVideoSource()
	failed.openErr = errors.New("private vendor detail")
	var readyErr error
	err := runVideoSourceWithAudio(context.Background(), func() encodedVideoSource { return failed }, video, audio, nil, func(err error) { readyErr = err })
	if err == nil || readyErr == nil || failed.closed.Load() != 1 {
		t.Fatalf("open failure cleanup err=%v ready=%v closes=%d", err, readyErr, failed.closed.Load())
	}
}

func testVideoTrack(t *testing.T) *webrtc.TrackLocalStaticSample {
	t.Helper()
	video, _ := testTracks(t)
	return video
}
