//go:build !windows

package cli

import (
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// elevateHostsWatch elevates via sudo and launches the hidden `__hosts watch`
// helper as root. Credentials are refreshed synchronously up front (`sudo -v`
// prompts on the terminal, which is still ours because this runs before the TUI
// takes the screen); the watcher is then started non-interactively with
// `sudo -n`. Returns false when sudo is unavailable, the prompt is cancelled,
// or the helper didn't come up, so the caller falls back to running without
// aliases and says so.
//
// `sudo -n` must run on our controlling terminal: sudo's cached credentials are
// tied to it (timestamp_type=tty, the default on most distros), so without it
// `sudo -n` can't see the ticket `sudo -v` just created and fails with "a
// password is required".
//
// But sudo must NOT stay alive while the TUI runs: with use_pty (the default on
// modern sudo) it relays our terminal into a pty for its command, stealing
// keystrokes from the TUI and echoing them back as garbage (^[[A …). So sudo
// only runs the short-lived `__hosts spawn`, which starts the real watcher in
// its own session with no terminal and exits — sudo exits with it, before the
// TUI takes the screen.
func elevateHostsWatch(controlFile string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}

	auth := exec.Command("sudo", "-v")
	auth.Stdin, auth.Stdout, auth.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := auth.Run(); err != nil {
		return false
	}

	spawn := exec.Command("sudo", "-n", exe, "__hosts", "spawn", strconv.Itoa(os.Getpid()), controlFile)
	spawn.Stderr = os.Stderr // surface sudo's own error, if any, before the TUI starts
	if err := spawn.Start(); err != nil {
		return false
	}
	done := make(chan error, 1)
	go func() { done <- spawn.Wait() }()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(10 * time.Second):
		_ = spawn.Process.Kill()
		return false
	}
}

// spawnDetachedWatcher runs inside the elevated `__hosts spawn` helper. It
// starts `__hosts watch` as root in a new session with no terminal (stdio on
// /dev/null), so it outlives this process and sudo without touching the tty.
func spawnDetachedWatcher(parentPID, controlFile string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	watch := exec.Command(exe, "__hosts", "watch", parentPID, controlFile)
	watch.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := watch.Start(); err != nil {
		return err
	}
	return watch.Process.Release()
}

// detachHelper runs inside the elevated `__hosts watch` helper. It ignores
// terminal signals (and makes sure it has its own session), so a Ctrl-C or a
// closed terminal can't kill it before it removes the aliases; it exits on its
// own once the parent pf process is gone.
func detachHelper() {
	signal.Ignore(syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT)
	_, _ = syscall.Setsid()
}

// elevateHostsClear elevates via sudo to strip the managed alias block, used by
// `pf alias clear` when not running as root.
func elevateHostsClear() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	cmd := exec.Command("sudo", exe, "__hosts", "clear")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run() == nil
}

// parentAlive reports whether the process with the given pid is still running,
// probing with signal 0 (which only checks for existence).
func parentAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}
