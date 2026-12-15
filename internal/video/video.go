// Package video manages an mpv video window launched by the TUI. The mpv
// process has its own user-scoped named pipe so the app can control pause,
// seek and clean shutdown while keeping the TUI alive.
package video

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"juke/internal/player"
)

// Session is a running managed mpv video window.
type Session struct {
	client   *player.Client
	cmd      *exec.Cmd
	pipePath string
	done     chan error
	title    string
	started  time.Time
}

func sanitizeUser() string {
	user := strings.TrimSpace(os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	var b strings.Builder
	for _, r := range user {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func videoLogPath() string {
	return filepath.Join(".", "mpv-video-debug.log")
}

// Start launches mpv in a visible window for the resolved video/audio streams
// and waits until its IPC pipe is ready. The TUI keeps running while the
// window is open; use Stop/Quit to close it smoothly.
func Start(videoURL string, videoHeaders map[string]string, audioURL string, audioHeaders map[string]string, title string) (*Session, error) {
	if strings.TrimSpace(videoURL) == "" {
		return nil, errors.New("video URL is empty")
	}

	pipePath := `\\.\pipe\juke-video-` + sanitizeUser() + "-" +
		strconv.FormatInt(time.Now().UnixNano(), 36)

	args := player.TerminalVideoArgsWithAudio(videoURL, videoHeaders, audioURL, audioHeaders, "gpu")
	// Keep the mpv window non-focus-stealing so TUI keys keep working, and
	// replace the terminal-oriented options from the shared args builder.
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		switch {
		case a == "--really-quiet":
			continue
		case a == "--input-terminal=yes":
			continue
		default:
			filtered = append(filtered, a)
		}
	}
	// The last element is the video URL; insert options before it.
	videoArg := filtered[len(filtered)-1]
	opts := filtered[:len(filtered)-1]
	opts = append(opts,
		"--input-ipc-server="+pipePath,
		"--input-terminal=no",
		"--idle=no",
		"--keep-open=no",
		"--focus-on=never",
		"--autofit=960x540",
		"--force-window=yes",
	)
	if strings.TrimSpace(title) != "" {
		opts = append(opts, "--title=juke - "+title)
	}
	opts = append(opts, videoArg)

	cmd := exec.Command("mpv", opts...)
	logFile, logErr := os.OpenFile(videoLogPath(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if logErr == nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	cmd.Stdin = nil

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return nil, fmt.Errorf("start mpv video window: %w", err)
	}
	if logFile != nil {
		_ = logFile.Close()
	}

	s := &Session{
		client:   player.New(pipePath),
		cmd:      cmd,
		pipePath: pipePath,
		done:     make(chan error, 1),
		title:    title,
		started:  time.Now(),
	}
	go func() {
		err := cmd.Wait()
		s.done <- err
		close(s.done)
	}()

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if s.Exited() {
			return nil, errors.New("mpv video window exited early (check mpv-video-debug.log)")
		}
		if st, err := s.client.Status(); err == nil && st != player.StateNotRunning {
			return s, nil
		}
		time.Sleep(50 * time.Millisecond)
	}

	s.Stop()
	return nil, errors.New("timed out waiting for mpv video IPC (check mpv-video-debug.log)")
}

// Client exposes the IPC client for pause/seek/progress calls.
func (s *Session) Client() *player.Client {
	if s == nil {
		return nil
	}
	return s.client
}

// Title returns the window title passed to mpv.
func (s *Session) Title() string {
	if s == nil {
		return ""
	}
	return s.title
}

// ShortLived reports whether the session ended almost immediately after start,
// which usually means mpv failed to load the stream.
func (s *Session) ShortLived() bool {
	if s == nil {
		return false
	}
	return time.Since(s.started) < 2*time.Second
}

// Exited reports whether the mpv process has ended (finished or window closed).
func (s *Session) Exited() bool {
	if s == nil {
		return true
	}
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// Stop closes the video window gracefully via IPC and falls back to killing
// the process if it does not exit promptly. Safe to call multiple times.
func (s *Session) Stop() {
	if s == nil || s.Exited() {
		return
	}
	if s.client == nil && s.cmd == nil {
		return
	}
	if s.client != nil {
		_ = s.client.Quit()
	}
	select {
	case <-s.done:
		return
	case <-time.After(1500 * time.Millisecond):
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	select {
	case <-s.done:
	case <-time.After(500 * time.Millisecond):
	}
}
