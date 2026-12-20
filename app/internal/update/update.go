// Package update replaces the running binary from an upload, with
// automatic rollback if the new version crash-loops.
//
// Flow:
//  1. Upload is written next to the binary as floorplay.new and
//     test-run with -version (must print a version and exit 0).
//  2. current -> floorplay.prev, new -> floorplay, a "pending" marker is
//     written, and the process restarts.
//  3. Each start with a pending marker counts an attempt. If the new
//     binary keeps dying (systemd restarts it) and reaches MaxAttempts,
//     the previous binary is restored.
//  4. After it has run healthily for ConfirmAfter, the marker is removed.
package update

import (
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	MaxAttempts  = 3
	ConfirmAfter = 45 * time.Second
)

type pending struct {
	Attempts int    `json:"attempts"`
	From     string `json:"from"`
	To       string `json:"to"`
	When     string `json:"when"`
}

// Manager handles one binary's update lifecycle.
type Manager struct {
	Exe        string // path of the running binary
	DataDir    string
	Version    string
	mu         sync.Mutex
	restarting bool
}

func New(dataDir, version string) (*Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	return &Manager{Exe: exe, DataDir: dataDir, Version: version}, nil
}

func (m *Manager) markerPath() string { return filepath.Join(m.DataDir, "update-pending.json") }
func (m *Manager) prevPath() string   { return m.Exe + ".prev" }

// HasPrevious reports whether a rollback target exists.
func (m *Manager) HasPrevious() bool {
	_, err := os.Stat(m.prevPath())
	return err == nil
}

// PreviousVersion asks the previous binary for its version.
func (m *Manager) PreviousVersion() string {
	if !m.HasPrevious() {
		return ""
	}
	v, _ := probeVersion(m.prevPath())
	return v
}

// Startup must be called early. If the new version has failed to start
// too many times it restores the previous binary and returns true: the
// caller should then Restart.
func (m *Manager) Startup() (rolledBack bool) {
	b, err := os.ReadFile(m.markerPath())
	if err != nil {
		return false
	}
	var p pending
	_ = json.Unmarshal(b, &p)
	p.Attempts++
	if p.Attempts > MaxAttempts {
		log.Printf("update: version %s failed %d starts, rolling back to %s", p.To, p.Attempts-1, p.From)
		if err := m.swapBack(); err != nil {
			log.Printf("update: rollback failed: %v", err)
			return false
		}
		os.Remove(m.markerPath())
		return true
	}
	nb, _ := json.Marshal(p)
	_ = os.WriteFile(m.markerPath(), nb, 0o644)
	log.Printf("update: running new version %s (start %d/%d), confirming after %s", m.Version, p.Attempts, MaxAttempts, ConfirmAfter)
	go func() {
		time.Sleep(ConfirmAfter)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.restarting {
			return
		}
		if err := os.Remove(m.markerPath()); err != nil {
			return
		}
		log.Printf("update: version %s confirmed healthy", m.Version)
	}()
	return false
}

func probeVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-version").Output()
	if err != nil {
		return "", fmt.Errorf("new binary failed to run: %w", err)
	}
	v := strings.TrimSpace(string(out))
	if !strings.HasPrefix(v, "floorplay ") {
		return "", fmt.Errorf("not a floorplay binary (printed %q)", v)
	}
	return strings.TrimPrefix(v, "floorplay "), nil
}

func elfMachine(path string) (elf.Machine, error) {
	f, err := elf.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return f.Machine, nil
}

// Install validates an uploaded binary and swaps it in. The caller
// should then call Restart.
func (m *Manager) Install(r io.Reader) (string, error) {
	if !m.mu.TryLock() {
		return "", errors.New("update in progress")
	}
	defer m.mu.Unlock()
	if m.restarting {
		return "", errors.New("restarting")
	}
	dir := filepath.Dir(m.Exe)
	newPath := m.Exe + ".new"
	f, err := os.OpenFile(newPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", fmt.Errorf("cannot write to %s: %w", dir, err)
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(newPath)
		return "", err
	}
	err = f.Sync()
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(newPath)
		return "", err
	}

	fail := func(err error) (string, error) { os.Remove(newPath); return "", err }
	want, err := elfMachine(m.Exe)
	if err != nil {
		return fail(err)
	}
	got, err := elfMachine(newPath)
	if err != nil {
		return fail(errors.New("upload is not a Linux executable"))
	}
	if got != want {
		return fail(fmt.Errorf("wrong architecture: upload is %s, this device needs %s (build with `make pi`)", got, want))
	}
	ver, err := probeVersion(newPath)
	if err != nil {
		return fail(err)
	}
	// swap
	os.Remove(m.prevPath())
	if err := os.Link(m.Exe, m.prevPath()); err != nil {
		if err := copyFile(m.Exe, m.prevPath()); err != nil {
			return fail(fmt.Errorf("backup current binary: %w", err))
		}
	}
	p := pending{From: m.Version, To: ver, When: time.Now().Format(time.RFC3339)}
	b, _ := json.Marshal(p)
	if err := os.WriteFile(m.markerPath(), b, 0o600); err != nil {
		return fail(fmt.Errorf("cannot record pending update: %w", err))
	}
	if err := os.Rename(newPath, m.Exe); err != nil {
		os.Remove(m.markerPath())
		return fail(err)
	}
	m.restarting = true
	syncDir(dir)
	log.Printf("update: installed %s (was %s)", ver, m.Version)
	return ver, nil
}

// Rollback restores the previous binary. The caller should Restart.
func (m *Manager) Rollback() error {
	if !m.mu.TryLock() {
		return errors.New("update in progress")
	}
	defer m.mu.Unlock()
	if m.restarting {
		return errors.New("restarting")
	}
	if !m.HasPrevious() {
		return errors.New("no previous version to roll back to")
	}
	if err := m.swapBack(); err != nil {
		return err
	}
	m.restarting = true
	os.Remove(m.markerPath())
	return nil
}

func (m *Manager) swapBack() error {
	cur := m.Exe + ".failed"
	os.Remove(cur)
	// Keep the service executable present even if power fails during rollback.
	if err := os.Link(m.Exe, cur); err != nil {
		if err := copyFile(m.Exe, cur); err != nil {
			return err
		}
	}
	if err := os.Rename(m.prevPath(), m.Exe); err != nil {
		_ = os.Remove(cur)
		return err
	}
	// keep the failed one as the new "previous" so you can flip back
	_ = os.Rename(cur, m.prevPath())
	syncDir(filepath.Dir(m.Exe))
	return nil
}

// Restart replaces this process with the (possibly new) binary. Under
// systemd we simply exit and let Restart=always bring us back, so
// crash-loop accounting stays with systemd.
func (m *Manager) Restart() {
	log.Printf("restarting")
	if os.Getenv("INVOCATION_ID") != "" { // running under systemd
		os.Exit(0)
	}
	if err := syscall.Exec(m.Exe, os.Args, os.Environ()); err != nil {
		log.Printf("exec failed: %v", err)
		os.Exit(1)
	}
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
