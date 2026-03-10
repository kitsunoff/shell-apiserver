package shell

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setupTestProvider(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()

	// Create a simple read.sh that echoes JSON
	readScript := `#!/bin/sh
echo "{\"name\": \"$1\", \"namespace\": \"$NAMESPACE\"}"
`
	if err := os.WriteFile(filepath.Join(dir, "read.sh"), []byte(readScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create a create.sh that reads stdin and echoes it back
	createScript := `#!/bin/sh
cat
`
	if err := os.WriteFile(filepath.Join(dir, "create.sh"), []byte(createScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create scripts with different exit codes
	notFoundScript := `#!/bin/sh
exit 2
`
	if err := os.WriteFile(filepath.Join(dir, "notfound.sh"), []byte(notFoundScript), 0755); err != nil {
		t.Fatal(err)
	}

	conflictScript := `#!/bin/sh
exit 3
`
	if err := os.WriteFile(filepath.Join(dir, "conflict.sh"), []byte(conflictScript), 0755); err != nil {
		t.Fatal(err)
	}

	invalidScript := `#!/bin/sh
exit 4
`
	if err := os.WriteFile(filepath.Join(dir, "invalid.sh"), []byte(invalidScript), 0755); err != nil {
		t.Fatal(err)
	}

	errorScript := `#!/bin/sh
echo "error details" >&2
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "error.sh"), []byte(errorScript), 0755); err != nil {
		t.Fatal(err)
	}

	// Create a watch.sh that outputs lines
	watchScript := `#!/bin/sh
echo '{"type": "ADDED", "object": {"name": "test1"}}'
echo '{"type": "MODIFIED", "object": {"name": "test1"}}'
echo '{"type": "DELETED", "object": {"name": "test1"}}'
`
	if err := os.WriteFile(filepath.Join(dir, "watch.sh"), []byte(watchScript), 0755); err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestExecutor_Exec_Success(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	ctx := context.Background()
	result, err := exec.Exec(ctx, "read.sh", ExecOptions{
		Args: []string{"my-resource"},
		Env:  map[string]string{"NAMESPACE": "default"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !result.IsSuccess() {
		t.Errorf("expected success, got exit code %d", result.ExitCode)
	}

	expected := `{"name": "my-resource", "namespace": "default"}`
	got := string(result.Stdout)
	// Remove trailing newline
	got = got[:len(got)-1]
	if got != expected {
		t.Errorf("expected stdout %q, got %q", expected, got)
	}
}

func TestExecutor_Exec_Stdin(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	ctx := context.Background()
	input := []byte(`{"spec": {"image": "nginx"}}`)
	result, err := exec.Exec(ctx, "create.sh", ExecOptions{
		Stdin: input,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !result.IsSuccess() {
		t.Errorf("expected success, got exit code %d", result.ExitCode)
	}

	if string(result.Stdout) != string(input) {
		t.Errorf("expected stdout %q, got %q", string(input), string(result.Stdout))
	}
}

func TestExecutor_Exec_ExitCodes(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	tests := []struct {
		script   string
		expected ExitCode
	}{
		{"notfound.sh", ExitNotFound},
		{"conflict.sh", ExitConflict},
		{"invalid.sh", ExitInvalid},
		{"error.sh", ExitError},
	}

	ctx := context.Background()
	for _, tt := range tests {
		t.Run(tt.script, func(t *testing.T) {
			result, err := exec.Exec(ctx, tt.script, ExecOptions{})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if result.ExitCode != tt.expected {
				t.Errorf("expected exit code %d, got %d", tt.expected, result.ExitCode)
			}
		})
	}
}

func TestExecutor_Exec_Stderr(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	ctx := context.Background()
	result, err := exec.Exec(ctx, "error.sh", ExecOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := "error details\n"
	if string(result.Stderr) != expected {
		t.Errorf("expected stderr %q, got %q", expected, string(result.Stderr))
	}
}

func TestExecutor_Exec_ScriptNotFound(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	ctx := context.Background()
	_, err := exec.Exec(ctx, "nonexistent.sh", ExecOptions{})

	if err == nil {
		t.Fatal("expected error for nonexistent script")
	}
}

func TestExecutor_Exec_ContextCanceled(t *testing.T) {
	dir := t.TempDir()

	// Create a slow script
	slowScript := `#!/bin/sh
sleep 10
`
	if err := os.WriteFile(filepath.Join(dir, "slow.sh"), []byte(slowScript), 0755); err != nil {
		t.Fatal(err)
	}

	exec := NewExecutor(dir)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	result, err := exec.Exec(ctx, "slow.sh", ExecOptions{})

	// Context cancellation can manifest as either:
	// 1. An error from cmd.Run() (script not found, etc.)
	// 2. A non-zero exit code (process killed by signal)
	if err == nil && result.IsSuccess() {
		t.Fatal("expected error or non-success exit code for canceled context")
	}
}

func TestExecutor_ExecStream(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	ctx := context.Background()
	lines, errs, err := exec.ExecStream(ctx, "watch.sh", ExecOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := []string{
		`{"type": "ADDED", "object": {"name": "test1"}}`,
		`{"type": "MODIFIED", "object": {"name": "test1"}}`,
		`{"type": "DELETED", "object": {"name": "test1"}}`,
	}

	var received []string
	for line := range lines {
		received = append(received, string(line))
	}

	// Check for errors
	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("unexpected stream error: %v", err)
		}
	default:
	}

	if len(received) != len(expected) {
		t.Fatalf("expected %d lines, got %d", len(expected), len(received))
	}

	for i, exp := range expected {
		if received[i] != exp {
			t.Errorf("line %d: expected %q, got %q", i, exp, received[i])
		}
	}
}

func TestExecutor_ExecStream_ContextCancel(t *testing.T) {
	dir := t.TempDir()

	// Create a script that runs forever
	foreverScript := `#!/bin/sh
while true; do
  echo '{"type": "HEARTBEAT"}'
  sleep 1
done
`
	if err := os.WriteFile(filepath.Join(dir, "forever.sh"), []byte(foreverScript), 0755); err != nil {
		t.Fatal(err)
	}

	exec := NewExecutor(dir)

	ctx, cancel := context.WithCancel(context.Background())
	lines, _, err := exec.ExecStream(ctx, "forever.sh", ExecOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Read first line
	select {
	case line := <-lines:
		if string(line) != `{"type": "HEARTBEAT"}` {
			t.Errorf("unexpected first line: %s", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for first line")
	}

	// Cancel context
	cancel()

	// Channel should close
	select {
	case _, ok := <-lines:
		if ok {
			// May receive one more line, that's ok
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for channel close")
	}
}

func TestExecutor_HasScript(t *testing.T) {
	dir := setupTestProvider(t)
	exec := NewExecutor(dir)

	if !exec.HasScript("read.sh") {
		t.Error("expected read.sh to exist")
	}

	if exec.HasScript("nonexistent.sh") {
		t.Error("expected nonexistent.sh to not exist")
	}
}

func TestResult_IsSuccess(t *testing.T) {
	tests := []struct {
		exitCode ExitCode
		expected bool
	}{
		{ExitSuccess, true},
		{ExitError, false},
		{ExitNotFound, false},
		{ExitConflict, false},
		{ExitInvalid, false},
	}

	for _, tt := range tests {
		r := &Result{ExitCode: tt.exitCode}
		if r.IsSuccess() != tt.expected {
			t.Errorf("ExitCode %d: expected IsSuccess=%v, got %v", tt.exitCode, tt.expected, r.IsSuccess())
		}
	}
}
