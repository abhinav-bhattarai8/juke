// Package download saves audio for a track into the configured folder with
// yt-dlp. It also scans the folder so the TUI's Library can play downloaded
// files locally (mpv can loadfile a local path without any network stream).
package download

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"juke/internal/track"
)

// AudioExtensions lists extensions treated as downloaded playable audio.
var AudioExtensions = map[string]bool{
	".mp3":  true,
	".m4a":  true,
	".opus": true,
	".webm": true,
	".flac": true,
	".wav":  true,
	".ogg":  true,
	".aac":  true,
}

// normalizeFormat maps format names to yt-dlp behavior.
func normalizeFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "mp3", "m4a", "opus", "flac":
		return strings.ToLower(strings.TrimSpace(format))
	default:
		return "best"
	}
}

// Download fetches audio for trk into dir using yt-dlp and returns the saved
// file path. "best" keeps the original audio container (no ffmpeg needed);
// mp3/m4a/opus/flac extract/converter formats require ffmpeg on PATH.
func Download(ctx context.Context, trk track.Track, dir, format string) (string, error) {
	target := strings.TrimSpace(trk.Query)
	if target == "" {
		target = strings.TrimSpace(strings.TrimSpace(trk.Title) + " " + strings.TrimSpace(trk.Artist))
	}
	if target == "" {
		return "", errors.New("track has no query or URL to download")
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("download directory is empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create download directory %s: %w", dir, err)
	}

	format = normalizeFormat(format)
	outputTemplate := filepath.Join(
		dir,
		"%(artist,creator,uploader|Unknown Artist)s - %(title)s [%(id)s].%(ext)s",
	)

	args := []string{
		"--no-playlist",
		"--no-warnings",
		"--no-progress",
		"--socket-timeout", "15",
		"--retries", "3",
		"-o", outputTemplate,
		"--print", "after_move:filepath",
	}
	switch format {
	case "mp3", "m4a", "opus", "flac":
		args = append(args, "-f", "bestaudio/best", "-x", "--audio-format", format)
		if format == "mp3" {
			args = append(args, "--audio-quality", "0")
		}
	default:
		// Progressive audio preferred; mpv/ffmpeg can play m4a/webm/opus as-is.
		args = append(args, "-f", "bestaudio[ext=m4a]/bestaudio[ext=webm]/bestaudio/best")
	}
	args = append(args, target)

	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("yt-dlp download failed: %w (%s)", err, msg)
		}
		return "", fmt.Errorf("yt-dlp download failed: %w", err)
	}

	saved := ""
	for _, line := range strings.Split(stdout.String(), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			saved = trimmed
		}
	}
	if saved == "" {
		return dir, nil
	}
	if abs, err := filepath.Abs(saved); err == nil {
		saved = abs
	}
	return saved, nil
}

// List scans dir for playable audio files and returns them as local tracks
// whose Query is the absolute file path. Filenames produced by Download follow
// "Artist - Title [id].ext"; those are split back into metadata when possible.
func List(dir string) ([]track.Track, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type item struct {
		name string
		path string
	}
	var files []item
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if !AudioExtensions[ext] {
			continue
		}
		abs, absErr := filepath.Abs(filepath.Join(dir, entry.Name()))
		if absErr != nil {
			abs = filepath.Join(dir, entry.Name())
		}
		files = append(files, item{name: entry.Name(), path: abs})
	}
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i].name) < strings.ToLower(files[j].name)
	})

	tracks := make([]track.Track, 0, len(files))
	for _, f := range files {
		title, artist := parseFileName(f.name)
		tracks = append(tracks, track.Track{
			Title:  title,
			Artist: artist,
			Query:  f.path,
		})
	}
	return tracks, nil
}

func parseFileName(name string) (title, artist string) {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	// Remove a trailing " [videoID]" suffix added by the output template.
	if idx := strings.LastIndex(base, " ["); idx > 0 && strings.HasSuffix(base, "]") {
		base = strings.TrimSpace(base[:idx])
	}
	if parts := strings.SplitN(base, " - ", 2); len(parts) == 2 {
		artist = strings.TrimSpace(parts[0])
		title = strings.TrimSpace(parts[1])
	} else {
		title = strings.TrimSpace(base)
	}
	if title == "" {
		title = base
	}
	return title, artist
}
