package cameralink

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"isp_management_abstraction/internal/camera/ffmpegcmd"
)

const maxH264NALSize = 4 << 20
const maxH264AccessUnitSize = 8 << 20

func newH264MediaEngine(clockRate uint32, fmtp string) (*webrtc.MediaEngine, error) {
	engine := &webrtc.MediaEngine{}
	if err := engine.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeH264, ClockRate: clockRate, SDPFmtpLine: fmtp,
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"}},
		},
		PayloadType: 102,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}
	if err := engine.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1},
		PayloadType:        0,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}
	return engine, nil
}

// syntheticH264Source is an opt-in, local-only compatibility source. Raw
// Annex-B output is framed by AUD NAL units; timestamps are synthesized from
// the configured constant frame rate because this FFmpeg pipe carries no PTS.
type syntheticH264Source struct {
	width, height, fps int
	command            mediaCommandFactory
	format             videoFormat

	mu       sync.Mutex
	readMu   sync.Mutex
	cmd      *exec.Cmd
	stdout   io.ReadCloser
	reader   *annexBReader
	opened   bool
	closed   bool
	closeOne sync.Once

	pendingNAL []byte
	nextEOF    bool
	timestamp  uint64
}

func newSyntheticH264Source(width, height, fps int, command mediaCommandFactory) *syntheticH264Source {
	if command == nil {
		command = exec.CommandContext
	}
	return &syntheticH264Source{
		width: width, height: height, fps: fps, command: command,
		format: videoFormat{
			Codec: videoCodecH264, Profile: h264ProfileLevelID, SDPFmtpLine: h264SDPFmtpLine,
			ClockRate: 90000, Width: width, Height: height,
			NominalDuration: time.Second / time.Duration(max(fps, 1)),
		},
	}
}

func (s *syntheticH264Source) Format() videoFormat { return s.format }

func (s *syntheticH264Source) Open(ctx context.Context) error {
	s.mu.Lock()
	if s.opened || s.closed {
		s.mu.Unlock()
		return errors.New("encoded video source cannot be opened in its current state")
	}
	s.opened = true
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	keyint := max(s.fps*2, 1)
	x264 := fmt.Sprintf("aud=1:repeat-headers=1:bframes=0:keyint=%d:min-keyint=%d:scenecut=0", keyint, keyint)
	args := []string{
		"-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi", "-i",
		fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", s.width, s.height, s.fps),
		"-an", "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency",
		"-profile:v", "baseline", "-level:v", "3.1", "-pix_fmt", "yuv420p",
		"-g", fmt.Sprint(keyint), "-bf", "0", "-x264-params", x264,
		"-f", "h264", "pipe:1",
	}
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
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("encoded video source closed during startup")
	}
	s.cmd, s.stdout, s.reader = cmd, stdout, newAnnexBReader(stdout)
	s.mu.Unlock()
	return nil
}

func (s *syntheticH264Source) Read(ctx context.Context) (*encodedAccessUnit, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()

	s.mu.Lock()
	reader, opened, closed := s.reader, s.opened, s.closed
	s.mu.Unlock()
	if !opened || closed || reader == nil {
		return nil, errors.New("encoded video source is not open")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.nextEOF {
		return nil, io.EOF
	}

	data := make([]byte, 0, 64<<10)
	hasVCL, keyFrame := false, false
	for {
		var nal []byte
		if s.pendingNAL != nil {
			nal, s.pendingNAL = s.pendingNAL, nil
		} else {
			var err error
			stopCancelRead := context.AfterFunc(ctx, func() { _ = s.Close() })
			nal, err = reader.nextNAL()
			stopCancelRead()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					return nil, err
				}
				s.nextEOF = true
				if !hasVCL {
					return nil, io.EOF
				}
				break
			}
		}
		if len(nal) == 0 {
			continue
		}
		nalType := nal[0] & 0x1f
		if nalType == 7 {
			if len(nal) < 4 || hex.EncodeToString(nal[1:4]) != h264ProfileLevelID {
				return nil, errors.New("synthetic H.264 SPS does not match negotiated profile-level-id")
			}
		}
		if nalType == 9 && hasVCL {
			s.pendingNAL = nal
			break
		}
		if len(data)+4+len(nal) > maxH264AccessUnitSize {
			return nil, errors.New("synthetic H.264 access unit exceeds the size limit")
		}
		data = append(data, 0, 0, 0, 1)
		data = append(data, nal...)
		if nalType >= 1 && nalType <= 5 {
			hasVCL = true
			if nalType == 5 {
				keyFrame = true
			}
		}
	}
	if !hasVCL || len(data) == 0 {
		return nil, errors.New("synthetic H.264 stream contained no video picture")
	}
	unit := &encodedAccessUnit{
		Data: data, Timestamp: s.timestamp,
		Timebase: mediaTimebase{Numerator: 1, Denominator: uint32(s.fps)}, KeyFrame: keyFrame,
	}
	s.timestamp++
	return unit, nil
}

func (s *syntheticH264Source) Close() error {
	s.closeOne.Do(func() {
		s.mu.Lock()
		s.closed = true
		cmd, stdout := s.cmd, s.stdout
		s.mu.Unlock()
		if stdout != nil {
			_ = stdout.Close()
		}
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return nil
}

// annexBReader returns NAL unit payloads without start codes. It recognizes
// 3- and 4-byte prefixes across bufio read boundaries and bounds memory.
type annexBReader struct {
	r       *bufio.Reader
	started bool
}

func newAnnexBReader(r io.Reader) *annexBReader {
	return &annexBReader{r: bufio.NewReaderSize(r, 32<<10)}
}

func (r *annexBReader) nextNAL() ([]byte, error) {
	if !r.started {
		zeros := 0
		for {
			b, err := r.r.ReadByte()
			if err != nil {
				return nil, err
			}
			if b == 0 {
				zeros++
				continue
			}
			if b == 1 && zeros >= 2 {
				r.started = true
				break
			}
			zeros = 0
		}
	}

	data := make([]byte, 0, 4096)
	zeros := 0
	for {
		b, err := r.r.ReadByte()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return nil, err
			}
			if len(data) == 0 {
				return nil, io.EOF
			}
			return data, nil
		}
		if b == 0 {
			zeros++
			if len(data)+zeros > maxH264NALSize {
				return nil, errors.New("synthetic H.264 NAL unit exceeds the size limit")
			}
			continue
		}
		if b == 1 && zeros >= 2 {
			// The start code is consumed; the next call begins at its payload.
			r.started = true
			if len(data) == 0 {
				continue
			}
			return data, nil
		}
		for zeros > 0 {
			data = append(data, 0)
			zeros--
		}
		data = append(data, b)
		if len(data) > maxH264NALSize {
			return nil, errors.New("synthetic H.264 NAL unit exceeds the size limit")
		}
	}
}
