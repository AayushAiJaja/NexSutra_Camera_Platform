package ffmpegcmd

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandEnvironmentIsEmptyForRealChild(t *testing.T) {
	t.Setenv("CAMERA_DEVICE_PROVISION_JSON", "synthetic-provision-sentinel")
	t.Setenv("CAMERA_AUTH_TOKEN", "synthetic-auth-sentinel")
	t.Setenv("UNEXPECTED_SECRET_SENTINEL", "synthetic-arbitrary-sentinel")

	factory := func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, os.Args[0], args...)
	}
	cmd := New(context.Background(), factory, "ignored-by-test-factory", "-test.run=^TestProcessEnvironmentHelper$")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("run child environment helper: %v", err)
	}
	line := strings.SplitN(string(output), "\n", 2)[0]
	const prefix = "FFMPEG_CHILD_ENV="
	if !strings.HasPrefix(line, prefix) {
		t.Fatalf("child environment helper returned no environment record")
	}
	var environment []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, prefix)), &environment); err != nil {
		t.Fatalf("decode child environment record: %v", err)
	}
	if len(environment) != 0 {
		names := make([]string, 0, len(environment))
		for _, entry := range environment {
			name, _, _ := strings.Cut(entry, "=")
			names = append(names, name)
		}
		t.Fatalf("child inherited %d environment variable(s): %v", len(environment), names)
	}
}

func TestCommandContextKeepsResolvedExecutableAndNonNilEmptyEnvironment(t *testing.T) {
	cmd := CommandContext(context.Background(), os.Args[0], "-test.run=^TestProcessEnvironmentHelper$")
	if !filepath.IsAbs(cmd.Path) {
		t.Fatalf("resolved executable path is not absolute: %q", cmd.Path)
	}
	if cmd.Env == nil || len(cmd.Env) != 0 {
		t.Fatalf("child environment must be non-nil and empty, got %#v", cmd.Env)
	}
}

func TestProcessEnvironmentHelper(t *testing.T) {
	for _, arg := range os.Args {
		if arg == "-test.run=^TestProcessEnvironmentHelper$" {
			encoded, err := json.Marshal(os.Environ())
			if err != nil {
				t.Fatalf("encode child environment: %v", err)
			}
			_, _ = os.Stdout.Write(append([]byte("FFMPEG_CHILD_ENV="), encoded...))
			_, _ = os.Stdout.Write([]byte("\n"))
			return
		}
	}
}
