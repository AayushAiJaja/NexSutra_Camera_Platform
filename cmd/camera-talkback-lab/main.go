package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"isp_management_abstraction/internal/camera/talkback"
)

type report struct {
	DurationSeconds         float64              `json:"duration_seconds"`
	ReceiverCleanupVerified bool                 `json:"receiver_cleanup_verified,omitempty"`
	Stats                   cameratalkback.Stats `json:"stats"`
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: camera-talkback-lab run|receive|observe|auth-check")
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = run(os.Args[2:])
	case "receive":
		err = receive(os.Args[2:])
	case "observe":
		err = observe(os.Args[2:])
	case "auth-check":
		err = authCheck(os.Args[2:])
	default:
		err = errors.New("unknown command")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func observe(args []string) error {
	flags := flag.NewFlagSet("observe", flag.ContinueOnError)
	duration := flags.Duration("duration", 30*time.Second, "bounded WHEP observation duration")
	interval := flags.Duration("interval", 100*time.Millisecond, "speaker snapshot interval")
	if err := flags.Parse(args); err != nil {
		return err
	}
	config, err := configFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sink := cameratalkback.NewMemorySpeaker(8000 * 60)
	started := time.Now()
	encoder := json.NewEncoder(os.Stdout)
	return cameratalkback.Observe(ctx, config, sink, *duration, *interval, func(stats cameratalkback.Stats) error {
		return encoder.Encode(map[string]any{
			"observer_elapsed_seconds": time.Since(started).Seconds(),
			"stats":                    stats,
		})
	})
}

func run(args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	duration := flags.Duration("duration", 5*time.Second, "bounded session duration")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *duration <= 0 || *duration > time.Minute {
		return errors.New("duration must be between 1ns and 1m")
	}
	config, err := configFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sink := cameratalkback.NewMemorySpeaker(10 * 8000)
	coordinator := cameratalkback.NewCoordinator()
	session, err := coordinator.Start(ctx, config, sink)
	if err != nil {
		return fmt.Errorf("start talkback PoC: %w", err)
	}
	timer := time.NewTimer(*duration)
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	result := report{DurationSeconds: session.Duration().Seconds(), Stats: session.Stats()}
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := session.Stop(stopCtx); err != nil {
		return fmt.Errorf("stop talkback session: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func authCheck(args []string) error {
	flags := flag.NewFlagSet("auth-check", flag.ContinueOnError)
	if err := flags.Parse(args); err != nil {
		return err
	}
	config, err := configFromEnv()
	if err != nil {
		return err
	}
	badPassword := config
	badPassword.Password = "deliberately-invalid-lab-password"
	if err := cameratalkback.TryPublisher(context.Background(), badPassword); !cameratalkback.IsAuthorizationRejected(err) {
		return errors.New("invalid publisher credential check did not produce HTTP 401/403")
	}
	wrongPath := config
	wrongPath.Path += "/unauthorized"
	if err := cameratalkback.TryReceiver(context.Background(), wrongPath); !cameratalkback.IsPathAccessRejected(err) {
		return fmt.Errorf("wrong-path read was not rejected: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"unauthorized_publish_rejected": true, "wrong_path_read_delivered_no_audio": true})
}

func receive(args []string) error {
	flags := flag.NewFlagSet("receive", flag.ContinueOnError)
	duration := flags.Duration("duration", 8*time.Second, "bounded audio capture duration")
	minimumRMS := flags.Float64("minimum-rms", 100, "minimum decoded PCM RMS required for non-silent input")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *duration <= 0 || *duration > time.Minute {
		return errors.New("duration must be between 1ns and 1m")
	}
	if *minimumRMS < 0 || *minimumRMS > 32768 {
		return errors.New("minimum-rms must be between 0 and 32768")
	}
	config, err := configFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sink := cameratalkback.NewMemorySpeaker(8000 * 60)
	started := time.Now()
	stats, err := cameratalkback.Receive(ctx, config, sink, *duration)
	if err != nil {
		return fmt.Errorf("receive browser talkback: %w", err)
	}
	if stats.Codec != cameratalkback.CodecPCMU || stats.SampleRate != cameratalkback.CodecClockRate || stats.Channels != 1 {
		return fmt.Errorf("unexpected decoded audio format: codec=%q sample_rate=%d channels=%d", stats.Codec, stats.SampleRate, stats.Channels)
	}
	if stats.MalformedPackets != 0 || stats.Speaker.Samples < 800 || stats.Speaker.RMS < *minimumRMS {
		return fmt.Errorf("decoded audio did not meet signal validation: packets=%d malformed=%d samples=%d rms=%.2f", stats.ReceiverPackets, stats.MalformedPackets, stats.Speaker.Samples, stats.Speaker.RMS)
	}
	return json.NewEncoder(os.Stdout).Encode(report{DurationSeconds: time.Since(started).Seconds(), ReceiverCleanupVerified: true, Stats: stats})
}

func configFromEnv() (cameratalkback.Config, error) {
	config := cameratalkback.Config{
		CameraID:       value("TALKBACK_CAMERA_ID", "TM-CAM-0004"),
		Path:           value("TALKBACK_PATH", "lab-talkback/TM-CAM-0004"),
		BaseURL:        value("TALKBACK_MEDIAMTX_URL", "http://mediamtx-talkback:8889"),
		Username:       value("TALKBACK_USERNAME", "talkback-publisher"),
		Password:       os.Getenv("TALKBACK_PASSWORD"),
		ReaderUsername: value("TALKBACK_READER_USERNAME", "talkback-camera"),
		ReaderPassword: os.Getenv("TALKBACK_READER_PASSWORD"),
		Timeout:        8 * time.Second,
	}
	if err := config.Validate(); err != nil {
		return cameratalkback.Config{}, err
	}
	return config, nil
}

func value(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
