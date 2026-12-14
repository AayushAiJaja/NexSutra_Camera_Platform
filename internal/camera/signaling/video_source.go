package cameralink

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os/exec"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"isp_management_abstraction/internal/camera/ffmpegcmd"
)

// videoCodec and videoFormat are private agent-side descriptions. They do not
// alter IF-015B, IF-015C, IF-016, or the negotiated signaling schema.
type videoCodec string

const (
	videoCodecVP8  videoCodec = "vp8"
	videoCodecH264 videoCodec = "h264"
)

const h264ProfileLevelID = "42c01f" // Constrained Baseline, level 3.1.
const h264SDPFmtpLine = "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=" + h264ProfileLevelID

type videoFormat struct {
	Codec           videoCodec
	Profile         string
	SDPFmtpLine     string
	ClockRate       uint32
	Width           int
	Height          int
	NominalDuration time.Duration
}

type mediaTimebase struct {
	// One source tick equals Numerator / Denominator seconds.
	Numerator   uint32
	Denominator uint32
}

// encodedAccessUnit transfers ownership of Data to the reader until Release.
// A source must not reuse its backing storage before Release is called, even
// when Close runs concurrently to unblock a pending Read.
type encodedAccessUnit struct {
	Data          []byte
	Timestamp     uint64
	Timebase      mediaTimebase
	KeyFrame      bool
	Discontinuity bool

	release     func()
	releaseOnce sync.Once
}

func (unit *encodedAccessUnit) Release() {
	if unit == nil {
		return
	}
	unit.releaseOnce.Do(func() {
		if unit.release != nil {
			unit.release()
		}
		unit.Data = nil
	})
}

// encodedVideoSource is a per-stream pull source. Format is available before
// Open because the Pion track is added to the offer before a stream is started.
// Open and Read must honor their contexts. Close must be idempotent, return
// promptly, and unblock an outstanding Read; it must not invalidate units
// already returned to the consumer.
type encodedVideoSource interface {
	Format() videoFormat
	Open(context.Context) error
	Read(context.Context) (*encodedAccessUnit, error)
	Close() error
}

type videoSourceFactory func() encodedVideoSource
type audioSourceRunner func(context.Context, *webrtc.TrackLocalStaticSample) error

const maxVideoSampleDuration = 10 * time.Second

func (f videoFormat) validate() error {
	if f.ClockRate != 90000 || f.Width < 16 || f.Height < 16 || f.NominalDuration <= 0 {
		return errors.New("encoded video source format is invalid")
	}
	switch f.Codec {
	case videoCodecVP8:
		if f.SDPFmtpLine != "" {
			return errors.New("VP8 source cannot declare H.264 format parameters")
		}
	case videoCodecH264:
		if f.Profile != h264ProfileLevelID || f.SDPFmtpLine != h264SDPFmtpLine {
			return errors.New("H.264 source format does not match the experimental Constrained Baseline profile")
		}
	default:
		return errors.New("encoded video source codec is unsupported")
	}
	return nil
}

func runVideoSourceWithAudio(ctx context.Context, newSource videoSourceFactory, video, audio *webrtc.TrackLocalStaticSample, runAudio audioSourceRunner, ready func(error)) error {
	if newSource == nil {
		err := errors.New("encoded video source is unavailable")
		ready(err)
		return err
	}
	source := newSource()
	if source == nil {
		err := errors.New("encoded video source is unavailable")
		ready(err)
		return err
	}
	format := source.Format()
	if err := format.validate(); err != nil {
		_ = source.Close()
		ready(err)
		return err
	}
	if err := source.Open(ctx); err != nil {
		closeErr := source.Close()
		if closeErr != nil { // Keep startup diagnostics fixed and avoid exposing source details.
			err = errors.New("encoded video source failed to open or close")
		}
		ready(err)
		return err
	}
	runCtx, cancel := context.WithCancel(ctx)
	audioDone := make(chan error, 1)
	sourceCloseDone := make(chan error, 1)
	go func() {
		<-runCtx.Done()
		sourceCloseDone <- source.Close()
	}()
	if runAudio != nil {
		go func() { audioDone <- runAudio(runCtx, audio) }()
	} else {
		audioDone <- nil
	}
	videoErr := consumeEncodedVideo(runCtx, source, format, video.WriteSample, ready)
	cancel()
	closeErr := <-sourceCloseDone
	audioErr := <-audioDone
	if ctx.Err() != nil {
		return nil
	}
	if videoErr != nil {
		return videoErr
	}
	if closeErr != nil {
		return errors.New("encoded video source failed to close")
	}
	if audioErr != nil {
		return audioErr
	}
	return nil
}

// consumeEncodedVideo releases every unit exactly once, including malformed
// units and transport write failures. The writer is synchronous so the source
// may reclaim its buffer immediately after Release.
func consumeEncodedVideo(ctx context.Context, source encodedVideoSource, format videoFormat, write func(media.Sample) error, ready func(error)) error {
	readySent := false
	signalReady := func(err error) {
		if !readySent {
			readySent = true
			ready(err)
		}
	}
	clock := videoSampleClock{}
	for {
		unit, err := source.Read(ctx)
		if err != nil {
			if unit != nil {
				unit.Release()
			}
			if ctx.Err() != nil {
				if !readySent {
					signalReady(ctx.Err())
				}
				return nil
			}
			if errors.Is(err, io.EOF) {
				err = errors.New("encoded video source ended unexpectedly")
			}
			signalReady(err)
			return err
		}
		if unit == nil {
			err = errors.New("encoded video source returned an empty access unit")
			signalReady(err)
			return err
		}
		emitted := false
		writeErr := func() error {
			defer unit.Release()
			if len(unit.Data) == 0 || unit.Timebase.Numerator == 0 || unit.Timebase.Denominator == 0 {
				return errors.New("encoded video source returned invalid access-unit metadata")
			}
			sample, emit, sampleErr := clock.Sample(format, unit)
			if sampleErr != nil {
				return sampleErr
			}
			if !emit {
				return nil
			}
			emitted = true
			if format.Codec == videoCodecH264 {
				// Pion's H.264 payloader retains SPS/PPS slices for later STAP-A
				// packets. Give it stable storage independent of the source's
				// Release contract, which allows source buffers to be recycled.
				sample.Data = append([]byte(nil), sample.Data...)
			}
			if err := write(sample); err != nil {
				return errors.New("video transport failed")
			}
			return nil
		}()
		if writeErr != nil {
			signalReady(writeErr)
			return writeErr
		}
		if emitted && !readySent {
			// Non-keyframes before the initial frame or after a discontinuity are
			// intentionally dropped; readiness follows the first emitted keyframe.
			// The clock tracks this through its keyframe gate.
			signalReady(nil)
		}
	}
}

type videoSampleClock struct {
	previousTimestamp uint64
	previousTimebase  mediaTimebase
	havePrevious      bool
	needKeyFrame      bool
}

func (c *videoSampleClock) Sample(format videoFormat, unit *encodedAccessUnit) (media.Sample, bool, error) {
	if unit == nil || len(unit.Data) == 0 || unit.Timebase.Numerator == 0 || unit.Timebase.Denominator == 0 {
		return media.Sample{}, false, errors.New("encoded video source returned invalid access-unit metadata")
	}
	if unit.Discontinuity {
		c.havePrevious = false
		c.needKeyFrame = true
	}
	if (!c.havePrevious || c.needKeyFrame) && !unit.KeyFrame {
		return media.Sample{}, false, nil
	}
	duration, err := accessUnitDuration(format, unit, c.previousTimestamp, c.previousTimebase, c.havePrevious)
	if err != nil {
		return media.Sample{}, false, err
	}
	c.previousTimestamp, c.previousTimebase, c.havePrevious = unit.Timestamp, unit.Timebase, true
	c.needKeyFrame = false
	return media.Sample{Data: unit.Data, Duration: duration}, true, nil
}

func accessUnitDuration(format videoFormat, unit *encodedAccessUnit, previousTimestamp uint64, previousTimebase mediaTimebase, havePrevious bool) (time.Duration, error) {
	if !havePrevious || unit.Discontinuity {
		if format.Codec == videoCodecH264 {
			ticks := new(big.Int).SetInt64(int64(format.NominalDuration))
			ticks.Mul(ticks, new(big.Int).SetUint64(uint64(format.ClockRate)))
			ticks.Add(ticks, big.NewInt(int64(time.Second/2)))
			ticks.Quo(ticks, big.NewInt(int64(time.Second)))
			if !ticks.IsUint64() {
				return 0, errors.New("encoded video nominal duration exceeds the supported range")
			}
			return durationForClockTicks(ticks.Uint64(), format.ClockRate)
		}
		return format.NominalDuration, nil
	}
	if unit.Timebase != previousTimebase || unit.Timestamp <= previousTimestamp {
		return 0, errors.New("encoded video timestamps moved without a discontinuity")
	}
	if format.Codec == videoCodecH264 {
		currentTicks, ok := sourceTimestampAtClock(unit.Timestamp, unit.Timebase, format.ClockRate)
		if !ok {
			return 0, errors.New("encoded video timestamp exceeds the supported range")
		}
		previousTicks, ok := sourceTimestampAtClock(previousTimestamp, previousTimebase, format.ClockRate)
		if !ok || currentTicks <= previousTicks {
			return 0, errors.New("encoded video timestamps do not advance at the RTP clock rate")
		}
		return durationForClockTicks(currentTicks-previousTicks, format.ClockRate)
	}
	delta := unit.Timestamp - previousTimestamp
	numerator := new(big.Int).SetUint64(delta)
	numerator.Mul(numerator, new(big.Int).SetUint64(uint64(unit.Timebase.Numerator)))
	numerator.Mul(numerator, big.NewInt(int64(time.Second)))
	numerator.Quo(numerator, new(big.Int).SetUint64(uint64(unit.Timebase.Denominator)))
	if !numerator.IsInt64() || numerator.Sign() <= 0 || numerator.Int64() > int64(maxVideoSampleDuration) {
		return 0, errors.New("encoded video timestamp delta is outside the supported range")
	}
	return time.Duration(numerator.Int64()), nil
}

func sourceTimestampAtClock(timestamp uint64, timebase mediaTimebase, clockRate uint32) (uint64, bool) {
	ticks := new(big.Int).SetUint64(timestamp)
	ticks.Mul(ticks, new(big.Int).SetUint64(uint64(timebase.Numerator)))
	ticks.Mul(ticks, new(big.Int).SetUint64(uint64(clockRate)))
	ticks.Quo(ticks, new(big.Int).SetUint64(uint64(timebase.Denominator)))
	if !ticks.IsUint64() {
		return 0, false
	}
	return ticks.Uint64(), true
}

// durationForClockTicks rounds up to the first nanosecond value Pion will
// convert back to the requested number of RTP clock ticks.
func durationForClockTicks(ticks uint64, clockRate uint32) (time.Duration, error) {
	nanos := new(big.Int).SetUint64(ticks)
	nanos.Mul(nanos, big.NewInt(int64(time.Second)))
	divisor := new(big.Int).SetUint64(uint64(clockRate))
	nanos.Add(nanos, new(big.Int).Sub(divisor, big.NewInt(1)))
	nanos.Quo(nanos, divisor)
	if !nanos.IsInt64() || nanos.Sign() <= 0 || nanos.Int64() > int64(maxVideoSampleDuration) {
		return 0, errors.New("encoded video RTP timestamp delta is outside the supported range")
	}
	return time.Duration(nanos.Int64()), nil
}

// syntheticVP8Source adapts FFmpeg's deterministic IVF output into encoded
// access units. It is a local test/development source, not an ODM binding.
type syntheticVP8Source struct {
	width, height, fps int
	command            mediaCommandFactory
	format             videoFormat
	mu                 sync.Mutex
	cmd                *exec.Cmd
	stdout             io.ReadCloser
	timebase           mediaTimebase
	opened             bool
	closed             bool
	waitOnce           sync.Once
	waitErr            error
}

func newSyntheticVP8Source(width, height, fps int, command mediaCommandFactory) *syntheticVP8Source {
	if command == nil {
		command = exec.CommandContext
	}
	return &syntheticVP8Source{width: width, height: height, fps: fps, command: command, format: videoFormat{Codec: videoCodecVP8, Profile: "0", ClockRate: 90000, Width: width, Height: height, NominalDuration: time.Second / time.Duration(max(fps, 1))}}
}

func (s *syntheticVP8Source) Format() videoFormat { return s.format }

func (s *syntheticVP8Source) Open(ctx context.Context) error {
	s.mu.Lock()
	if s.opened || s.closed {
		s.mu.Unlock()
		return errors.New("encoded video source cannot be opened in its current state")
	}
	s.opened = true
	s.mu.Unlock()
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", s.width, s.height, s.fps), "-an", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-f", "ivf", "pipe:1"}
	cmd := ffmpegcmd.New(ctx, s.command, "ffmpeg", args...)
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		_ = stdout.Close()
		return err
	}
	s.mu.Lock()
	s.cmd, s.stdout = cmd, stdout
	s.mu.Unlock()
	timebase, _, headerErr := readIVFHeaderMetadata(stdout)
	if headerErr != nil {
		return errors.New("synthetic VP8 source emitted an invalid IVF header")
	}
	s.mu.Lock()
	s.timebase = timebase
	s.mu.Unlock()
	return nil
}

func (s *syntheticVP8Source) Read(ctx context.Context) (*encodedAccessUnit, error) {
	s.mu.Lock()
	stdout, opened, closed := s.stdout, s.opened, s.closed
	s.mu.Unlock()
	if !opened || closed || stdout == nil {
		return nil, errors.New("encoded video source is not open")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	timebase := s.timebase
	s.mu.Unlock()
	unit, err := readIVFAccessUnit(stdout, timebase)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return unit, nil
}

func (s *syntheticVP8Source) Close() error {
	s.mu.Lock()
	s.closed = true
	cmd, stdout := s.cmd, s.stdout
	s.mu.Unlock()
	s.waitOnce.Do(func() {
		if stdout != nil {
			_ = stdout.Close()
		}
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			s.waitErr = cmd.Wait()
		}
	})
	return nil
}

func readIVFHeaderMetadata(r io.Reader) (timebase mediaTimebase, frameRate uint32, err error) {
	var h [32]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return mediaTimebase{}, 0, err
	}
	if string(h[:4]) != "DKIF" || string(h[8:12]) != "VP80" {
		return mediaTimebase{}, 0, errors.New("invalid IVF VP8 header")
	}
	rate := uint32(h[16]) | uint32(h[17])<<8 | uint32(h[18])<<16 | uint32(h[19])<<24
	scale := uint32(h[20]) | uint32(h[21])<<8 | uint32(h[22])<<16 | uint32(h[23])<<24
	if rate == 0 || scale == 0 {
		return mediaTimebase{}, 0, errors.New("invalid IVF timestamp timebase")
	}
	return mediaTimebase{Numerator: scale, Denominator: rate}, rate / scale, nil
}

func readIVFAccessUnit(r io.Reader, timebase mediaTimebase) (*encodedAccessUnit, error) {
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := uint32(header[0]) | uint32(header[1])<<8 | uint32(header[2])<<16 | uint32(header[3])<<24
	if size == 0 || size > 2<<20 {
		return nil, errors.New("invalid IVF access-unit size")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("empty VP8 access unit")
	}
	return &encodedAccessUnit{Data: data, Timestamp: binary.LittleEndian.Uint64(header[4:12]), Timebase: timebase, KeyFrame: data[0]&1 == 0}, nil
}

type ivfReaderSource struct {
	reader   io.ReadCloser
	format   videoFormat
	timebase mediaTimebase
	opened   bool
	previous uint64
	hasPrev  bool
	closed   sync.Once
}

func newIVFReaderSource(reader io.ReadCloser, format videoFormat) *ivfReaderSource {
	return &ivfReaderSource{reader: reader, format: format}
}

func (s *ivfReaderSource) Format() videoFormat { return s.format }

func (s *ivfReaderSource) Open(ctx context.Context) error {
	if s.opened || s.reader == nil {
		return errors.New("IVF video source cannot be opened")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	timebase, fps, err := readIVFHeaderMetadata(s.reader)
	if err != nil {
		return err
	}
	if fps <= 0 {
		return errors.New("IVF stream has an invalid frame rate")
	}
	s.timebase, s.opened = timebase, true
	return nil
}

func (s *ivfReaderSource) Read(ctx context.Context) (*encodedAccessUnit, error) {
	if !s.opened || s.reader == nil {
		return nil, errors.New("IVF video source is not open")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unit, err := readIVFAccessUnit(s.reader, s.timebase)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		if s.hasPrev && unit.Timestamp <= s.previous {
			unit.Discontinuity = true
		}
		s.previous, s.hasPrev = unit.Timestamp, true
	}
	return unit, err
}

func (s *ivfReaderSource) Close() error {
	var err error
	s.closed.Do(func() {
		if s.reader != nil {
			err = s.reader.Close()
		}
	})
	return err
}
