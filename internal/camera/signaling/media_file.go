package cameralink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"isp_management_abstraction/internal/camera/ffmpegcmd"
)

const virtualCameraMediaRoot = "/sim_videos"

type safeMediaStartError struct{ message string }

func (e *safeMediaStartError) Error() string { return e.message }

func safeMediaError(message string) error { return &safeMediaStartError{message: message} }

// validateMediaFile confines configured file playback to the read-only media
// mount. Symlinks are resolved before checking the containment boundary.
func validateMediaFile(root, configured string) (string, error) {
	if strings.TrimSpace(configured) == "" {
		return "", safeMediaError("video file is not configured; set VIRTUAL_CAMERA_VIDEO_FILE")
	}
	rootPath, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", safeMediaError("approved video directory is unavailable; check the /sim_videos mount")
	}
	if !filepath.IsAbs(configured) {
		return "", safeMediaError("video file must be an absolute path inside /sim_videos")
	}
	resolved, err := filepath.EvalSymlinks(configured)
	if err != nil {
		return "", safeMediaError("video file is unavailable or unreadable; check VIRTUAL_CAMERA_VIDEO_FILE")
	}
	rel, err := filepath.Rel(rootPath, resolved)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", safeMediaError("video file must be inside the approved /sim_videos directory")
	}
	file, err := os.Open(resolved)
	if err != nil {
		return "", errors.New("configured video file is unavailable or unreadable")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", safeMediaError("video file must be a readable regular file under /sim_videos")
	}
	return resolved, nil
}

func runFileMedia(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error), configured string, width, height, fps int) error {
	return runFileMediaWithCommand(ctx, video, audio, ready, configured, width, height, fps, exec.CommandContext)
}

func runFileMediaWithCommand(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error), configured string, width, height, fps int, command mediaCommandFactory) error {
	return runFileMediaWithRootAndCommand(ctx, video, audio, ready, virtualCameraMediaRoot, configured, width, height, fps, command)
}

// runFileMediaWithRootAndCommand keeps the production root fixed at
// /sim_videos while allowing deterministic producer tests to use a temp dir.
func runFileMediaWithRootAndCommand(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error), root, configured string, width, height, fps int, command mediaCommandFactory) error {
	file, err := validateMediaFile(root, configured)
	if err != nil {
		ready(err)
		return err
	}
	if width < 16 || width > 1920 || width%2 != 0 || height < 16 || height > 1080 || height%2 != 0 || fps < 1 || fps > 30 {
		err = errors.New("invalid configured output dimensions")
		ready(err)
		return err
	}

	// Probe only whether an audio stream exists; media parsing remains FFmpeg's
	// responsibility. This selects a silent source when the file has no audio.
	videoInfo, probeErr := probeMediaStream(ctx, file, "v:0", "codec_name,width,height,r_frame_rate")
	if probeErr != nil {
		err := safeMediaError("video file could not be probed; check the file format and FFmpeg codec support")
		ready(err)
		return err
	}
	audioInfo, audioErr := probeMediaStream(ctx, file, "a:0", "codec_name,sample_rate,channels")
	if audioErr != nil && !errors.Is(audioErr, errNoMediaStream) {
		err := safeMediaError("video file could not be probed; check the file format and FFmpeg codec support")
		ready(err)
		return err
	}
	hasAudio := audioErr == nil
	copyVideo := hasNormalizedVideo(videoInfo, width, height, fps)
	copyAudio := hasAudio && hasNormalizedAudio(audioInfo)

	// FFmpeg writes the existing IVF/VP8 frame format to stdout and raw PCMU to
	// fd 3. Keeping both outputs in one real-time FFmpeg process preserves their
	// source clock; IVF PTS is intentionally converted to monotonic Pion sample
	// durations below, so looping never resets RTP timestamps or sequence state.
	audioRead, audioWrite, err := os.Pipe()
	if err != nil {
		ready(errors.New("media source unavailable"))
		return errors.New("media source unavailable")
	}
	defer audioRead.Close()
	defer audioWrite.Close()

	filter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,fps=%d,format=yuv420p", width, height, width, height, fps)
	args := []string{"-hide_banner", "-loglevel", "error", "-re", "-stream_loop", "-1", "-i", file}
	audioInput := "0:a:0?"
	if !hasAudio {
		args = append(args, "-re", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono")
		audioInput = "1:a:0"
	}
	args = append(args, "-map", "0:v:0")
	if copyVideo {
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args, "-vf", filter, "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-threads", "2")
	}
	args = append(args, "-an", "-f", "ivf", "pipe:1", "-map", audioInput, "-vn")
	if copyAudio {
		args = append(args, "-c:a", "copy")
	} else {
		args = append(args, "-af", "aresample=async=1:first_pts=0", "-ar", "8000", "-ac", "1", "-c:a", "pcm_mulaw")
	}
	args = append(args, "-f", "mulaw", "pipe:3")
	cmd := ffmpegcmd.New(ctx, command, "ffmpeg", args...)
	cmd.Stderr = io.Discard
	cmd.ExtraFiles = []*os.File{audioWrite}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		ready(errors.New("media source unavailable"))
		return errors.New("media source unavailable")
	}
	if err = cmd.Start(); err != nil {
		ready(errors.New("media source unavailable"))
		return errors.New("media source unavailable")
	}
	_ = audioWrite.Close() // only the child retains fd 3

	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	format := videoFormat{Codec: videoCodecVP8, Profile: "0", ClockRate: 90000, Width: width, Height: height, NominalDuration: time.Second / time.Duration(fps)}
	videoSource := newIVFReaderSource(stdout, format)
	if err = videoSource.Open(ctx); err != nil {
		err = safeMediaError("video file has no supported video stream")
		ready(err)
		return err
	}
	defer videoSource.Close()
	clock := videoSampleClock{}
	var firstVideo *encodedAccessUnit
	var firstVideoSample media.Sample
	for firstVideo == nil {
		unit, readErr := videoSource.Read(ctx)
		if readErr != nil {
			if unit != nil {
				unit.Release()
			}
			err = safeMediaError("video file did not produce frames; check that it is not corrupt")
			ready(err)
			return err
		}
		sample, emit, sampleErr := clock.Sample(format, unit)
		if sampleErr != nil {
			unit.Release()
			err = safeMediaError("video file timestamps are invalid")
			ready(err)
			return err
		}
		if emit {
			firstVideo, firstVideoSample = unit, sample
		} else {
			unit.Release()
		}
	}
	firstAudio := make([]byte, 160)
	if _, err = io.ReadFull(audioRead, firstAudio); err != nil {
		firstVideo.Release()
		err = safeMediaError("video audio could not be decoded; check the source audio codec")
		ready(err)
		return err
	}
	if err = video.WriteSample(firstVideoSample); err != nil {
		firstVideo.Release()
		err = errors.New("video transport unavailable")
		ready(err)
		return err
	}
	firstVideo.Release()
	if err = audio.WriteSample(media.Sample{Data: firstAudio, Duration: 20 * time.Millisecond}); err != nil {
		err = errors.New("audio transport unavailable")
		ready(err)
		return err
	}
	ready(nil)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// The parent context is attached to the process through CommandContext. A
	// child context lets either media reader stop the producer on an unexpected
	// EOF or transport error.
	stopOnError := make(chan error, 2)
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		for {
			unit, readErr := videoSource.Read(runCtx)
			if readErr != nil {
				if unit != nil {
					unit.Release()
				}
				if runCtx.Err() == nil {
					stopOnError <- errors.New("media file video stream ended unexpectedly")
					cancel()
				}
				return
			}
			if runCtx.Err() != nil {
				unit.Release()
				return
			}
			sample, emit, sampleErr := clock.Sample(format, unit)
			if sampleErr != nil {
				unit.Release()
				stopOnError <- errors.New("media file video timestamps are invalid")
				cancel()
				return
			}
			if !emit {
				unit.Release()
				continue
			}
			writeErr := video.WriteSample(sample)
			unit.Release()
			if writeErr != nil {
				stopOnError <- errors.New("video transport failed")
				cancel()
				return
			}
		}
	}()
	go func() {
		defer readers.Done()
		frame := make([]byte, 160)
		for {
			if _, readErr := io.ReadFull(audioRead, frame); readErr != nil {
				if runCtx.Err() == nil {
					stopOnError <- errors.New("media file audio stream ended unexpectedly")
					cancel()
				}
				return
			}
			if runCtx.Err() != nil {
				return
			}
			chunk := append([]byte(nil), frame...)
			if writeErr := audio.WriteSample(media.Sample{Data: chunk, Duration: 20 * time.Millisecond}); writeErr != nil {
				stopOnError <- errors.New("audio transport failed")
				cancel()
				return
			}
		}
	}()

	<-runCtx.Done()
	// CommandContext observes ctx, not runCtx, so explicitly kill FFmpeg if a
	// reader reports a failure. Normal stop uses the same cancellation path.
	if ctx.Err() == nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	waited = true
	readers.Wait()
	if ctx.Err() != nil {
		return nil
	}
	select {
	case streamErr := <-stopOnError:
		return streamErr
	default:
	}
	if waitErr != nil {
		return errors.New("media source process exited unexpectedly")
	}
	return errors.New("media source ended unexpectedly")
}

var errNoMediaStream = errors.New("requested media stream is absent")

func probeMediaStream(ctx context.Context, path, selector, entries string) ([]string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := ffmpegcmd.CommandContext(probeCtx, "ffprobe", "-v", "error", "-select_streams", selector, "-show_entries", "stream="+entries, "-of", "csv=p=0", path)
	cmd.Stderr = io.Discard
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if selector == "a:0" && len(strings.TrimSpace(string(output))) == 0 {
			return nil, errNoMediaStream
		}
		return nil, errors.New("media stream probe failed")
	}
	line := strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0])
	if line == "" {
		if selector == "a:0" {
			return nil, errNoMediaStream
		}
		return nil, errors.New("video stream is missing")
	}
	return strings.Split(line, ","), nil
}

func hasNormalizedVideo(info []string, width, height, fps int) bool {
	if len(info) < 4 || strings.ToLower(info[0]) != "vp8" {
		return false
	}
	w, e1 := strconv.Atoi(info[1])
	h, e2 := strconv.Atoi(info[2])
	if e1 != nil || e2 != nil || w != width || h != height {
		return false
	}
	return rateMatches(info[3], fps)
}

func hasNormalizedAudio(info []string) bool {
	if len(info) < 3 || strings.ToLower(info[0]) != "pcm_mulaw" || info[1] != "8000" {
		return false
	}
	channels, err := strconv.Atoi(info[2])
	return err == nil && channels == 1
}

func rateMatches(value string, fps int) bool {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return false
	}
	n, e1 := strconv.ParseFloat(parts[0], 64)
	d, e2 := strconv.ParseFloat(parts[1], 64)
	return e1 == nil && e2 == nil && d != 0 && n/d == float64(fps)
}
