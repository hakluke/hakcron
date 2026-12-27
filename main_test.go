package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var hakcronBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hakcron-test-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	hakcronBin = filepath.Join(dir, "hakcron")
	build := exec.Command("go", "build", "-o", hakcronBin, ".")
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

func TestInvalidScheduleExitsNonZero(t *testing.T) {
	cmd := exec.Command(hakcronBin, "-f", "montly", "-c", "echo hi")
	cmd.Stdin = nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stderr

	err := cmd.Run()
	if err == nil {
		t.Fatal("expected non-zero exit for invalid schedule")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("expected ExitError, got %T: %v", err, err)
	}
	if exitErr.ExitCode() == 0 {
		t.Fatal("expected non-zero exit code")
	}
	out := stderr.String()
	if !strings.Contains(strings.ToLower(out), "invalid schedule") {
		t.Fatalf("expected invalid schedule error, got %q", out)
	}
}

func TestClosedStdinKeepsRunningUntilSIGTERM(t *testing.T) {
	outfile := filepath.Join(t.TempDir(), "ticks")
	cmd := exec.Command(hakcronBin, "-f", "every 1s", "-c", "echo tick >> "+outfile)
	cmd.Stdin = nil
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(outfile); err == nil && bytes.Contains(data, []byte("tick")) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if data, err := os.ReadFile(outfile); err != nil || !bytes.Contains(data, []byte("tick")) {
		_ = cmd.Process.Kill()
		t.Fatalf("scheduled command did not run while stdin was closed; output=%q err=%v", output.String(), err)
	}

	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("process was not still running before SIGTERM: %v", err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean exit after SIGTERM, got %v; output=%q", err, output.String())
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("process did not exit after SIGTERM")
	}

	if !strings.Contains(output.String(), "Stopped scheduled task.") {
		t.Fatalf("expected stop message, got %q", output.String())
	}
}

func TestInteractiveEnterQuits(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for the interactive pty test")
	}

	script := `
import os, pty, select, sys, time
bin_path = sys.argv[1]
pid, fd = pty.fork()
if pid == 0:
    os.execv(bin_path, [bin_path, "-f", "every 1h", "-c", "echo hi"])
deadline = time.time() + 3
buf = b""
while time.time() < deadline:
    r, _, _ = select.select([fd], [], [], 0.1)
    if fd in r:
        try:
            chunk = os.read(fd, 1024)
        except OSError:
            break
        if not chunk:
            break
        buf += chunk
        if b"Press return to exit." in buf:
            break
os.write(fd, b"\n")
deadline = time.time() + 3
status = None
while time.time() < deadline:
    wpid, status = os.waitpid(pid, os.WNOHANG)
    if wpid == pid:
        break
    r, _, _ = select.select([fd], [], [], 0.1)
    if fd in r:
        try:
            chunk = os.read(fd, 1024)
        except OSError:
            chunk = b""
        buf += chunk
else:
    os.kill(pid, 9)
    os.waitpid(pid, 0)
    sys.stderr.write(buf.decode("utf-8", "replace"))
    sys.exit(2)
sys.stdout.buffer.write(buf)
if status is None or not os.WIFEXITED(status) or os.WEXITSTATUS(status) != 0:
    sys.exit(1)
`
	cmd := exec.Command("python3", "-c", script, hakcronBin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("interactive Enter-to-quit failed: %v\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("Stopped scheduled task.")) {
		t.Fatalf("expected stop message after Enter, got %q", out)
	}
}

func TestMissingFlagsStillShowsUsage(t *testing.T) {
	cmd := exec.Command(hakcronBin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected non-zero exit when flags are missing")
	}
	if !bytes.Contains(out, []byte("hakcron allows you to run a command")) {
		t.Fatalf("expected usage text, got %q", out)
	}
}
