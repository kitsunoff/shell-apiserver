// Package shell provides script execution for shell-apiserver providers.
package shell

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"syscall"
)

// ExitCode represents script exit codes mapped to HTTP semantics.
type ExitCode int

const (
	// ExitSuccess indicates successful operation (HTTP 200/201).
	ExitSuccess ExitCode = 0
	// ExitError indicates generic error (HTTP 500).
	ExitError ExitCode = 1
	// ExitNotFound indicates resource not found (HTTP 404).
	ExitNotFound ExitCode = 2
	// ExitConflict indicates conflict (HTTP 409).
	ExitConflict ExitCode = 3
	// ExitInvalid indicates invalid input (HTTP 422).
	ExitInvalid ExitCode = 4
)

// Result holds the output of a script execution.
type Result struct {
	// Stdout contains the script's standard output (JSON).
	Stdout []byte
	// Stderr contains debug output (not parsed).
	Stderr []byte
	// ExitCode is the script's exit code.
	ExitCode ExitCode
}

// IsSuccess returns true if the script exited with code 0.
func (r *Result) IsSuccess() bool {
	return r.ExitCode == ExitSuccess
}

// Executor runs shell scripts for a provider.
type Executor struct {
	// ProviderDir is the directory containing provider scripts.
	ProviderDir string
}

// NewExecutor creates a new Executor for the given provider directory.
func NewExecutor(providerDir string) *Executor {
	return &Executor{
		ProviderDir: providerDir,
	}
}

// ExecOptions configures script execution.
type ExecOptions struct {
	// Args are command-line arguments passed to the script.
	Args []string
	// Stdin is the input to pass to the script (e.g., JSON for create/update).
	Stdin []byte
	// Env are additional environment variables (e.g., NAMESPACE).
	Env map[string]string
}

// Exec runs a script and returns its output.
func (e *Executor) Exec(ctx context.Context, script string, opts ExecOptions) (*Result, error) {
	scriptPath := e.scriptPath(script)

	cmd := exec.CommandContext(ctx, scriptPath, opts.Args...)
	cmd.Dir = e.ProviderDir

	// Set environment variables
	cmd.Env = make([]string, 0, len(opts.Env))
	for k, v := range opts.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	// Set up stdin if provided
	if len(opts.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}

	// Capture stdout and stderr
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Run the script
	err := cmd.Run()

	result := &Result{
		Stdout:   stdout.Bytes(),
		Stderr:   stderr.Bytes(),
		ExitCode: ExitSuccess,
	}

	// Extract exit code
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if status, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				result.ExitCode = ExitCode(status.ExitStatus())
			} else {
				result.ExitCode = ExitError
			}
		} else {
			// Non-exit error (e.g., script not found)
			return nil, fmt.Errorf("failed to execute script %s: %w", script, err)
		}
	}

	return result, nil
}

// ExecStream runs a long-running script and streams its output line by line.
// Used for watch.sh which outputs newline-delimited JSON events.
func (e *Executor) ExecStream(ctx context.Context, script string, opts ExecOptions) (<-chan []byte, <-chan error, error) {
	scriptPath := e.scriptPath(script)

	cmd := exec.CommandContext(ctx, scriptPath, opts.Args...)
	cmd.Dir = e.ProviderDir

	// Set environment variables
	cmd.Env = make([]string, 0, len(opts.Env))
	for k, v := range opts.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("failed to start script %s: %w", script, err)
	}

	lines := make(chan []byte, 100)
	errs := make(chan error, 1)

	go func() {
		defer close(lines)
		defer close(errs)

		scanner := bufio.NewScanner(stdout)
		// Increase buffer size for large JSON objects
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)

		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return
			case lines <- append([]byte(nil), scanner.Bytes()...):
			}
		}

		if err := scanner.Err(); err != nil && err != io.EOF {
			select {
			case errs <- err:
			default:
			}
		}

		// Wait for process to finish and send any error
		if err := cmd.Wait(); err != nil {
			select {
			case errs <- err:
			default:
			}
		}
	}()

	return lines, errs, nil
}

// HasScript checks if a script exists in the provider directory.
func (e *Executor) HasScript(script string) bool {
	scriptPath := e.scriptPath(script)
	cmd := exec.Command("test", "-x", scriptPath)
	return cmd.Run() == nil
}

func (e *Executor) scriptPath(script string) string {
	return fmt.Sprintf("%s/%s", e.ProviderDir, script)
}
