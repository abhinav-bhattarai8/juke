// Package config stores user customization options in config.json under the
// juke data directory. Defaults are applied for missing or invalid values so
// the player keeps working even if the file is hand-edited or partially set.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"juke/internal/store"
)

// FileName is the JSON file under the juke data directory.
const FileName = "config.json"

// Options accepted by the config command and TUI.
var (
	ThemeChoices       = []string{"neon", "ocean", "sunset", "matrix", "retro", "dracula", "gruvbox", "nord", "midnight", "sakura", "ember", "mono"}
	VisualizerChoices  = []string{"bars", "blocks", "wave", "dots", "spectrum", "off"}
	SpinnerChoices     = []string{"vinyl", "dots", "tape", "off"}
	VideoOutputChoices = []string{"auto", "gpu"}
	UiStyleChoices     = []string{"classic", "glass", "double", "minimal"}
	BackgroundChoices  = []string{"off", "stars", "rain", "matrix", "aurora", "plasma", "synthwave", "snow", "fireflies", "nebula"}
	SourceChoices      = []string{"auto", "youtube-music", "youtube", "soundcloud"}
	FormatChoices      = []string{"best", "mp3", "m4a", "opus", "flac"}
	RepeatChoices      = []string{"off", "all", "one"}
)

// Config holds all user-tunable settings.
type Config struct {
	Theme          string `json:"theme"`
	Visualizer     string `json:"visualizer"`
	Spinner        string `json:"spinner"`
	VideoOutput    string `json:"video_output"`
	UiStyle        string `json:"ui_style"`
	Background     string `json:"background"`
	Accent         string `json:"accent"`
	HueShift       int    `json:"hue_shift"`
	Saturation     int    `json:"saturation"`
	Brightness     int    `json:"brightness"`
	DownloadDir    string `json:"download_dir"`
	DownloadFormat string `json:"download_format"`
	DefaultSource  string `json:"default_source"`
	Repeat         string `json:"repeat"`
	Shuffle        bool   `json:"shuffle"`
	Color          bool   `json:"color"`
}

// Defaults returns a Config with sensible out-of-the-box values.
func Defaults() Config {
	return Config{
		Theme:          "neon",
		Visualizer:     "bars",
		Spinner:        "vinyl",
		VideoOutput:    "auto",
		UiStyle:        "classic",
		Background:     "off",
		Accent:         "",
		HueShift:       0,
		Saturation:     100,
		Brightness:     100,
		DownloadDir:    DefaultDownloadDir(),
		DownloadFormat: "best",
		DefaultSource:  "auto",
		Repeat:         "off",
		Shuffle:        false,
		Color:          true,
	}
}

// DefaultDownloadDir returns %USERPROFILE%\Music\juke on Windows (or the
// equivalent Music folder elsewhere), falling back to the data directory.
func DefaultDownloadDir() string {
	home, err := os.UserHomeDir()
	if err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, "Music", "juke")
	}
	if dir, err := store.DataDir(); err == nil {
		return filepath.Join(dir, "downloads")
	}
	return "downloads"
}

// Load reads config.json over the defaults and normalizes invalid values.
func Load() Config {
	cfg := Defaults()
	_ = store.ReadJSON(FileName, &cfg)
	return Normalize(cfg)
}

// Save normalizes cfg and atomically writes config.json.
func Save(cfg Config) error {
	return store.WriteJSON(FileName, Normalize(cfg))
}

// Normalize clamps unknown option values back to defaults and trims paths.
func Normalize(cfg Config) Config {
	cfg.Theme = normalizeChoice(cfg.Theme, ThemeChoices, "neon")
	cfg.Visualizer = normalizeChoice(cfg.Visualizer, VisualizerChoices, "bars")
	cfg.Spinner = normalizeChoice(cfg.Spinner, SpinnerChoices, "vinyl")
	cfg.VideoOutput = normalizeChoice(cfg.VideoOutput, VideoOutputChoices, "auto")
	cfg.DownloadFormat = normalizeChoice(cfg.DownloadFormat, FormatChoices, "best")
	cfg.DefaultSource = normalizeChoice(cfg.DefaultSource, SourceChoices, "auto")
	cfg.Repeat = normalizeChoice(cfg.Repeat, RepeatChoices, "off")
	cfg.DownloadDir = strings.TrimSpace(cfg.DownloadDir)
	if cfg.DownloadDir == "" {
		cfg.DownloadDir = DefaultDownloadDir()
	}
	return cfg
}

func normalizeChoice(value string, allowed []string, fallback string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return fallback
}

// Keys returns the supported config keys in display order.
func Keys() []string {
	return []string{"theme", "visualizer", "spinner", "video_output", "ui_style", "background", "accent", "hue_shift", "saturation", "brightness", "download_dir", "download_format", "default_source", "repeat", "shuffle", "color"}
}

// Value returns the printable value for key.
func Value(cfg Config, key string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "theme":
		return cfg.Theme, nil
	case "visualizer":
		return cfg.Visualizer, nil
	case "spinner":
		return cfg.Spinner, nil
	case "video_output":
		return cfg.VideoOutput, nil
	case "ui_style":
		return cfg.UiStyle, nil
	case "background":
		return cfg.Background, nil
	case "accent":
		if cfg.Accent == "" {
			return "theme default", nil
		}
		return cfg.Accent, nil
	case "hue_shift":
		return strconv.Itoa(cfg.HueShift), nil
	case "saturation":
		return strconv.Itoa(cfg.Saturation), nil
	case "brightness":
		return strconv.Itoa(cfg.Brightness), nil
	case "download_dir":
		return cfg.DownloadDir, nil
	case "download_format":
		return cfg.DownloadFormat, nil
	case "default_source":
		return cfg.DefaultSource, nil
	case "repeat":
		return cfg.Repeat, nil
	case "shuffle":
		return strconv.FormatBool(cfg.Shuffle), nil
	case "color":
		return strconv.FormatBool(cfg.Color), nil
	default:
		return "", fmt.Errorf("unknown config key %q (valid: %s)", key, strings.Join(Keys(), ", "))
	}
}

// Set validates and updates one config field.
func Set(cfg *Config, key, value string) error {
	v := strings.TrimSpace(value)
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "theme":
		choice := normalizeChoice(v, ThemeChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid theme %q (valid: %s)", value, strings.Join(ThemeChoices, ", "))
		}
		cfg.Theme = choice
	case "visualizer":
		choice := normalizeChoice(v, VisualizerChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid visualizer %q (valid: %s)", value, strings.Join(VisualizerChoices, ", "))
		}
		cfg.Visualizer = choice
	case "spinner":
		choice := normalizeChoice(v, SpinnerChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid spinner %q (valid: %s)", value, strings.Join(SpinnerChoices, ", "))
		}
		cfg.Spinner = choice
	case "video_output":
		choice := normalizeChoice(v, VideoOutputChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid video_output %q (valid: %s)", value, strings.Join(VideoOutputChoices, ", "))
		}
		cfg.VideoOutput = choice
	case "ui_style":
		choice := normalizeChoice(v, UiStyleChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid ui_style %q (valid: %s)", value, strings.Join(UiStyleChoices, ", "))
		}
		cfg.UiStyle = choice
	case "background":
		choice := normalizeChoice(v, BackgroundChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid background %q (valid: %s)", value, strings.Join(BackgroundChoices, ", "))
		}
		cfg.Background = choice
	case "accent":
		norm := normalizeAccent(v)
		if strings.TrimSpace(v) != "" && norm == "" {
			lower := strings.ToLower(strings.TrimSpace(v))
			if lower != "default" && lower != "none" && lower != "theme" {
				return fmt.Errorf("invalid accent color %q (use #RRGGBB or 'default')", value)
			}
		}
		cfg.Accent = norm
	case "hue_shift":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid hue_shift %q (use 0-359)", value)
		}
		cfg.HueShift = ((n % 360) + 360) % 360
	case "saturation":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 200 {
			return fmt.Errorf("invalid saturation %q (use 0-200 percent)", value)
		}
		cfg.Saturation = n
	case "brightness":
		n, err := strconv.Atoi(v)
		if err != nil || n < 40 || n > 200 {
			return fmt.Errorf("invalid brightness %q (use 40-200 percent)", value)
		}
		cfg.Brightness = n
	case "download_dir":
		if v == "" {
			return fmt.Errorf("download_dir cannot be empty")
		}
		cfg.DownloadDir = filepath.Clean(v)
	case "download_format":
		choice := normalizeChoice(v, FormatChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid download_format %q (valid: %s)", value, strings.Join(FormatChoices, ", "))
		}
		cfg.DownloadFormat = choice
	case "default_source":
		choice := normalizeChoice(v, SourceChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid default_source %q (valid: %s)", value, strings.Join(SourceChoices, ", "))
		}
		cfg.DefaultSource = choice
	case "repeat":
		choice := normalizeChoice(v, RepeatChoices, "")
		if choice == "" {
			return fmt.Errorf("invalid repeat %q (valid: %s)", value, strings.Join(RepeatChoices, ", "))
		}
		cfg.Repeat = choice
	case "shuffle":
		b, err := parseBool(v)
		if err != nil {
			return fmt.Errorf("invalid shuffle %q: %w", value, err)
		}
		cfg.Shuffle = b
	case "color":
		b, err := parseBool(v)
		if err != nil {
			return fmt.Errorf("invalid color %q: %w", value, err)
		}
		cfg.Color = b
	default:
		return fmt.Errorf("unknown config key %q (valid: %s)", key, strings.Join(Keys(), ", "))
	}
	return nil
}

// normalizeAccent validates an optional #RGB/#RRGGBB accent color. Empty,
// "default", "none" and "theme" all mean "use the theme's own accent".
func normalizeAccent(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "" || s == "default" || s == "none" || s == "theme" {
		return ""
	}
	if !strings.HasPrefix(s, "#") {
		return ""
	}
	hex := s[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return ""
	}
	for _, r := range hex {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return ""
		}
	}
	return "#" + strings.ToUpper(hex)
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return strconv.ParseBool(s)
	}
}
