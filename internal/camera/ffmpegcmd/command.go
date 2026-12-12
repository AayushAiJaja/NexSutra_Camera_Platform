// Package ffmpegcmd creates camera media subprocesses with an isolated
// environment. Executable lookup remains the responsibility of the supplied
// command factory; only the child process environment is replaced.
package ffmpegcmd

import (
	"context"
	"os/exec"
)

// New creates a command using factory and gives the child an explicitly empty
// environment. A nil factory uses exec.CommandContext. CommandContext resolves
// the executable before Env is assigned, preserving the existing PATH lookup
// while excluding PATH and all other parent variables from the child.
func New(ctx context.Context, factory func(context.Context, string, ...string) *exec.Cmd, name string, args ...string) *exec.Cmd {
	if factory == nil {
		factory = exec.CommandContext
	}
	cmd := factory(ctx, name, args...)
	cmd.Env = []string{}
	return cmd
}

// CommandContext creates a command using exec.CommandContext with an isolated
// child environment.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return New(ctx, exec.CommandContext, name, args...)
}
