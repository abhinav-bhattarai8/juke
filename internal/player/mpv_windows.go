package player

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type State string

const (
	StateNotRunning State = "not_running"
	StateIdle       State = "idle"
	StatePlaying    State = "playing"
	StatePaused     State = "paused"
)

func DefaultPipeName() string {
	user := strings.TrimSpace(os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	return `\\.\pipe\juke-mpv-` + user
}

func debugLogPath() string {
	return filepath.Join(".", "mpv-debug.log")
}

func pidFilePath() string {
	return filepath.Join(os.TempDir(), "juke-mpv-"+sanitizeUser()+".pid")
}

func sanitizeUser() string {
	user := strings.TrimSpace(os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	var b strings.Builder
	for _, r := range user {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func isPipeBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "all pipe instances are busy") ||
		strings.Contains(msg, "pipe busy")
}

type Client struct {
	pipePath string
}

func New(pipePath string) *Client {
	if strings.TrimSpace(pipePath) == "" {
		pipePath = DefaultPipeName()
	}
	return &Client{pipePath: pipePath}
}

func (c *Client) dialOnce() (*os.File, error) {
	deadline := time.Now().Add(3 * time.Second)
	for {
		f, err := os.OpenFile(c.pipePath, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		if !isPipeBusy(err) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *Client) writePID(pid int) {
	if pid <= 0 {
		return
	}
	_ = os.WriteFile(pidFilePath(), []byte(strconv.Itoa(pid)), 0600)
}

func (c *Client) killTrackedProcess() {
	data, err := os.ReadFile(pidFilePath())
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err == nil && pid > 0 {
		_ = exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid)).Run()
	}
	_ = os.Remove(pidFilePath())
}

func (c *Client) pipeAlive() bool {
	conn, err := os.OpenFile(c.pipePath, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (c *Client) waitPipeClosed(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !c.pipeAlive() {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return !c.pipeAlive()
}

func (c *Client) Reset() {
	_ = c.Quit()
	if c.waitPipeClosed(600 * time.Millisecond) {
		_ = os.Remove(pidFilePath())
		return
	}
	c.killTrackedProcess()
	c.waitPipeClosed(600 * time.Millisecond)
}

func (c *Client) ensureRunning() error {
	if conn, err := c.dialOnce(); err == nil {
		_ = conn.Close()
		return nil
	}

	c.killTrackedProcess()

	logFile, logErr := os.OpenFile(
		debugLogPath(),
		os.O_CREATE|os.O_WRONLY|os.O_TRUNC,
		0644,
	)

	cmd := exec.Command(
		"mpv",
		"--no-video",
		"--no-config",
		"--ytdl=no",
		"--idle=yes",
		"--network-timeout=10",
		"--cache=yes",
		"--demuxer-max-bytes=16M",
		"--msg-level=all=v",
		"--input-ipc-server="+c.pipePath,
	)
	cmd.Stdin = nil
	if logErr == nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	} else {
		cmd.Stdout = nil
		cmd.Stderr = nil
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return fmt.Errorf("start mpv (is mpv installed and on PATH?): %w", err)
	}

	if logFile != nil {
		_ = logFile.Close()
	}

	if cmd.Process != nil {
		c.writePID(cmd.Process.Pid)
		_ = cmd.Process.Release()
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := c.dialOnce(); err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}

	return errors.New("timed out waiting for mpv IPC named pipe (check mpv-debug.log)")
}

func (c *Client) sendCommand(args ...any) (map[string]any, error) {
	if err := c.ensureRunning(); err != nil {
		return nil, err
	}

	conn, err := c.dialOnce()
	if err != nil {
		c.killTrackedProcess()
		if err := c.ensureRunning(); err != nil {
			return nil, err
		}
		conn, err = c.dialOnce()
		if err != nil {
			return nil, fmt.Errorf("connect to mpv pipe: %w", err)
		}
	}
	defer func() {
		_ = conn.Close()
	}()

	payload, err := json.Marshal(map[string]any{"command": args})
	if err != nil {
		return nil, fmt.Errorf("marshal mpv command: %w", err)
	}
	payload = append(payload, '\n')

	if _, err := conn.Write(payload); err != nil {
		return nil, fmt.Errorf("write to mpv pipe: %w", err)
	}

	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return nil, fmt.Errorf("read mpv response: %w", err)
		}

		var msg map[string]any
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		// Ignore unsolicited events (e.g. end-file carries its own "error" key).
		if _, isEvent := msg["event"]; isEvent {
			continue
		}

		if _, hasError := msg["error"]; hasError {
			if errStr, ok := msg["error"].(string); ok && errStr != "success" && errStr != "" {
				return msg, fmt.Errorf("mpv error: %s", errStr)
			}
			return msg, nil
		}
	}
}

func (c *Client) Status() (State, error) {
	conn, err := c.dialOnce()
	if err != nil {
		return StateNotRunning, err
	}
	_ = conn.Close()

	idleResp, err := c.sendCommand("get_property", "idle-active")
	if err != nil {
		return StateIdle, err
	}
	idle, _ := idleResp["data"].(bool)
	if idle {
		return StateIdle, nil
	}

	pauseResp, err := c.sendCommand("get_property", "pause")
	if err != nil {
		return StatePlaying, nil
	}
	paused, _ := pauseResp["data"].(bool)
	if paused {
		return StatePaused, nil
	}
	return StatePlaying, nil
}

func (c *Client) PlayURL(streamURL string, headers map[string]string) error {
	if strings.TrimSpace(streamURL) == "" {
		return errors.New("stream URL cannot be empty")
	}

	if err := c.ensureRunning(); err != nil {
		return err
	}

	// Always set both properties so headers from a previous track never leak
	// into the next one.
	ua := ""
	fields := make([]string, 0, len(headers))
	for k, v := range headers {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		if strings.EqualFold(k, "User-Agent") {
			ua = v
			continue
		}
		// Let mpv/libcurl manage these transport headers itself.
		if strings.EqualFold(k, "Host") ||
			strings.EqualFold(k, "Content-Length") ||
			strings.EqualFold(k, "Connection") ||
			strings.EqualFold(k, "Accept-Encoding") {
			continue
		}
		fields = append(fields, k+": "+v)
	}
	sort.Strings(fields)

	if _, err := c.sendCommand("set_property", "user-agent", ua); err != nil {
		return err
	}
	if len(fields) > 0 {
		if _, err := c.sendCommand("set_property", "http-header-fields", fields); err != nil {
			return err
		}
	} else {
		if _, err := c.sendCommand("set_property", "http-header-fields", []string{}); err != nil {
			return err
		}
	}

	return c.loadWithRetry(streamURL)
}

type loadError struct {
	msg string
}

func (e *loadError) Error() string {
	return e.msg
}

// googlevideo URLs can return a transient HTTP 403 for a second or two right
// after yt-dlp extracts them (yt-dlp itself waits before downloading). Retry
// the same URL briefly instead of failing the request.
func (c *Client) loadWithRetry(streamURL string) error {
	delays := []time.Duration{0, 700 * time.Millisecond, 1000 * time.Millisecond, 1500 * time.Millisecond, 1500 * time.Millisecond}
	var lastErr error
	for i, delay := range delays {
		if delay > 0 {
			time.Sleep(delay)
		}
		if i > 0 {
			if err := c.ensureRunning(); err != nil {
				return err
			}
		}
		err := c.loadAndWait(streamURL)
		if err == nil {
			return nil
		}
		lastErr = err
		if _, ok := err.(*loadError); !ok {
			return err
		}
	}
	return lastErr
}

func (c *Client) loadAndWait(streamURL string) error {
	conn, err := c.dialOnce()
	if err != nil {
		return fmt.Errorf("connect to mpv pipe: %w", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	payload, err := json.Marshal(map[string]any{"command": []any{"loadfile", streamURL, "replace"}})
	if err != nil {
		return fmt.Errorf("marshal mpv command: %w", err)
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return fmt.Errorf("write to mpv pipe: %w", err)
	}

	type lineResult struct {
		line []byte
		err  error
	}
	lines := make(chan lineResult, 16)
	go func() {
		reader := bufio.NewReader(conn)
		for {
			line, readErr := reader.ReadBytes('\n')
			if readErr != nil {
				select {
				case lines <- lineResult{err: readErr}:
				default:
				}
				return
			}
			select {
			case lines <- lineResult{line: line}:
			default:
			}
		}
	}()

	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()

	acked := false
	started := false
	for {
		select {
		case <-timer.C:
			return errors.New("timed out waiting for stream to start in mpv (check mpv-debug.log)")
		case res := <-lines:
			if res.err != nil {
				if !acked {
					return fmt.Errorf("read mpv response: %w", res.err)
				}
				return fmt.Errorf("mpv connection lost while loading stream (check mpv-debug.log): %w", res.err)
			}
			var msg map[string]any
			if err := json.Unmarshal(res.line, &msg); err != nil {
				continue
			}
			if ev, ok := msg["event"].(string); ok {
				switch ev {
				case "start-file":
					started = true
				case "file-loaded":
					return nil
				case "end-file":
					// Ignore the end-file emitted while replacing the previous
					// file; only failures after our load started matter.
					if started {
						reason, _ := msg["reason"].(string)
						if reason == "error" {
							errStr, _ := msg["error"].(string)
							if errStr == "" {
								errStr = "unknown error"
							}
							return &loadError{msg: fmt.Sprintf("stream failed to load in mpv: %s (check mpv-debug.log)", errStr)}
						}
						started = false
					}
				}
				continue
			}
			if _, hasError := msg["error"]; hasError {
				errStr, _ := msg["error"].(string)
				acked = true
				if errStr != "" && errStr != "success" {
					return &loadError{msg: fmt.Sprintf("mpv loadfile error: %s", errStr)}
				}
			}
		}
	}
}

func (c *Client) TogglePause() error {
	_, err := c.sendCommand("cycle", "pause")
	return err
}

// Seek moves the playback position. A positive duration seeks forward relative
// to the current position, a negative duration seeks backward, and a zero
// duration is treated as "absolute" when absolute is true. This backs the TUI
// progress-bar scrub keys and the optional CLI seek command.
func (c *Client) Seek(delta time.Duration, absolute bool) error {
	if absolute {
		seconds := delta.Seconds()
		if seconds < 0 {
			seconds = 0
		}
		_, err := c.sendCommand("seek", seconds, "absolute")
		return err
	}
	_, err := c.sendCommand("seek", delta.Seconds(), "relative")
	return err
}

// Progress returns mpv's current playback position and track duration.
// Callers should only invoke it while a file is loaded (playing/paused);
// otherwise mpv returns null/errors for these properties.
func (c *Client) Progress() (position, duration time.Duration, err error) {
	posResp, err := c.sendCommand("get_property", "time-pos")
	if err != nil {
		return 0, 0, err
	}
	posSec, ok := toFloat(posResp["data"])
	if !ok {
		return 0, 0, errors.New("playback position unavailable")
	}
	position = time.Duration(posSec * float64(time.Second))

	durResp, err := c.sendCommand("get_property", "duration")
	if err != nil {
		return position, 0, nil
	}
	if durSec, ok := toFloat(durResp["data"]); ok && durSec > 0 {
		duration = time.Duration(durSec * float64(time.Second))
	}
	return position, duration, nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func (c *Client) Stop() error {
	_, err := c.sendCommand("stop")
	return err
}

func (c *Client) IsPaused() (bool, error) {
	resp, err := c.sendCommand("get_property", "pause")
	if err != nil {
		return false, err
	}
	paused, _ := resp["data"].(bool)
	return paused, nil
}

// VideoOutputSequence expands a video_output preference into mpv vo names to
// try in order. "auto" tries terminal tct first and falls back to a normal
// gpu window (tct is not usable in every Windows terminal). An explicit vo
// like "gpu" or "kitty" is tried once.
func VideoOutputSequence(vo string) []string {
	switch strings.ToLower(strings.TrimSpace(vo)) {
	case "", "auto":
		return []string{"tct", "gpu"}
	case "window":
		return []string{"gpu"}
	default:
		return []string{strings.TrimSpace(vo)}
	}
}

// TerminalVideoArgs builds mpv arguments for foreground video playback. The
// default vo is mpv's tct true-color terminal output; a normal window uses vo
// "gpu". The stream URL and filtered HTTP headers used by the audio player are
// included so googlevideo URLs behave consistently.
func TerminalVideoArgs(streamURL string, headers map[string]string, vo string) []string {
	return TerminalVideoArgsWithAudio(streamURL, headers, "", nil, vo)
}

// TerminalVideoArgsWithAudio builds video args including an optional separate
// audio URL (used for YouTube's DASH video-only + audio-only streams).
func TerminalVideoArgsWithAudio(videoURL string, videoHeaders map[string]string, audioURL string, audioHeaders map[string]string, vo string) []string {
	if strings.TrimSpace(vo) == "" {
		vo = "tct"
	}
	args := []string{
		"--no-config",
		"--ytdl=no",
		"--vo=" + vo,
		"--force-window=yes",
		"--input-terminal=yes",
		"--really-quiet",
	}

	headers := videoHeaders
	if len(headers) == 0 {
		headers = audioHeaders
	}
	ua := ""
	fields := make([]string, 0, len(headers))
	for k, v := range headers {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			continue
		}
		if strings.EqualFold(k, "User-Agent") {
			ua = v
			continue
		}
		if strings.EqualFold(k, "Host") ||
			strings.EqualFold(k, "Content-Length") ||
			strings.EqualFold(k, "Connection") ||
			strings.EqualFold(k, "Accept-Encoding") {
			continue
		}
		// Complex header values (commas/backslashes/quotes) can be mangled by
		// Windows command-line quoting and mpv's comma-separated list option;
		// mpv/libcurl provides sensible defaults for those instead.
		if strings.ContainsAny(v, ",\\\"") {
			continue
		}
		fields = append(fields, k+": "+v)
	}
	sort.Strings(fields)

	if ua != "" {
		args = append(args, "--user-agent="+ua)
	}
	if len(fields) > 0 {
		escaped := make([]string, len(fields))
		for i, field := range fields {
			escaped[i] = escapeMpvListValue(field)
		}
		args = append(args, "--http-header-fields="+strings.Join(escaped, ","))
	}
	if strings.TrimSpace(audioURL) != "" {
		args = append(args, "--audio-file="+audioURL)
	}
	return append(args, videoURL)
}

func escapeMpvListValue(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, ",", `\,`)
	return s
}

func (c *Client) Quit() error {
	conn, err := c.dialOnce()
	if err != nil {
		_ = os.Remove(pidFilePath())
		return nil
	}
	payload, _ := json.Marshal(map[string]any{"command": []any{"quit"}})
	payload = append(payload, '\n')
	_, _ = conn.Write(payload)
	_ = conn.Close()
	return nil
}
