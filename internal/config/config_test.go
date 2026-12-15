package config

import "testing"

func TestNormalizeAndSet(t *testing.T) {
	cfg := Defaults()
	if cfg.Theme != "neon" || !cfg.Color || cfg.DefaultSource != "auto" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	cfg.Theme = "bogus"
	cfg.Visualizer = ""
	cfg.DownloadDir = "  "
	cfg = Normalize(cfg)
	if cfg.Theme != "neon" || cfg.Visualizer != "bars" || cfg.DownloadDir == "" {
		t.Fatalf("normalize failed: %+v", cfg)
	}

	if err := Set(&cfg, "theme", "Ocean"); err != nil || cfg.Theme != "ocean" {
		t.Fatalf("Set theme = %v, cfg.Theme = %q", err, cfg.Theme)
	}
	if err := Set(&cfg, "visualizer", "blocks"); err != nil || cfg.Visualizer != "blocks" {
		t.Fatalf("Set visualizer = %v, cfg.Visualizer = %q", err, cfg.Visualizer)
	}
	if err := Set(&cfg, "default_source", "soundcloud"); err != nil || cfg.DefaultSource != "soundcloud" {
		t.Fatalf("Set source = %v, cfg.DefaultSource = %q", err, cfg.DefaultSource)
	}
	if err := Set(&cfg, "color", "false"); err != nil || cfg.Color {
		t.Fatalf("Set color = %v, cfg.Color = %v", err, cfg.Color)
	}
	if err := Set(&cfg, "download_format", "mp3"); err != nil || cfg.DownloadFormat != "mp3" {
		t.Fatalf("Set download_format = %v", err)
	}
	if err := Set(&cfg, "video_output", "gpu"); err != nil || cfg.VideoOutput != "gpu" {
		t.Fatalf("Set video_output = %v, cfg.VideoOutput = %q", err, cfg.VideoOutput)
	}
	if err := Set(&cfg, "ui_style", "glass"); err != nil || cfg.UiStyle != "glass" {
		t.Fatalf("Set ui_style = %v, cfg.UiStyle = %q", err, cfg.UiStyle)
	}
	if err := Set(&cfg, "background", "aurora"); err != nil || cfg.Background != "aurora" {
		t.Fatalf("Set background = %v, cfg.Background = %q", err, cfg.Background)
	}
	if err := Set(&cfg, "accent", "#ff00aa"); err != nil || cfg.Accent != "#FF00AA" {
		t.Fatalf("Set accent = %v, cfg.Accent = %q", err, cfg.Accent)
	}
	if err := Set(&cfg, "accent", "default"); err != nil || cfg.Accent != "" {
		t.Fatalf("clear accent = %v, cfg.Accent = %q", err, cfg.Accent)
	}
	if err := Set(&cfg, "accent", "red"); err == nil {
		t.Fatal("expected error for invalid accent")
	}
	if err := Set(&cfg, "ui_style", "double"); err != nil || cfg.UiStyle != "double" {
		t.Fatalf("Set ui_style double = %v, got %q", err, cfg.UiStyle)
	}
	if err := Set(&cfg, "background", "synthwave"); err != nil || cfg.Background != "synthwave" {
		t.Fatalf("Set background = %v, got %q", err, cfg.Background)
	}
	if err := Set(&cfg, "hue_shift", "400"); err != nil || cfg.HueShift != 40 {
		t.Fatalf("Set hue_shift = %v, got %d", err, cfg.HueShift)
	}
	if err := Set(&cfg, "saturation", "80"); err != nil || cfg.Saturation != 80 {
		t.Fatalf("Set saturation = %v, got %d", err, cfg.Saturation)
	}
	if err := Set(&cfg, "brightness", "120"); err != nil || cfg.Brightness != 120 {
		t.Fatalf("Set brightness = %v, got %d", err, cfg.Brightness)
	}
	if err := Set(&cfg, "saturation", "999"); err == nil {
		t.Fatal("expected error for saturation out of range")
	}
	if err := Set(&cfg, "repeat", "all"); err != nil || cfg.Repeat != "all" {
		t.Fatalf("Set repeat = %v, cfg.Repeat = %q", err, cfg.Repeat)
	}
	if err := Set(&cfg, "shuffle", "on"); err != nil || !cfg.Shuffle {
		t.Fatalf("Set shuffle = %v, cfg.Shuffle = %v", err, cfg.Shuffle)
	}
	if err := Set(&cfg, "repeat", "sometimes"); err == nil {
		t.Fatal("expected error for invalid repeat")
	}
	if err := Set(&cfg, "theme", "nope"); err == nil {
		t.Fatal("expected error for invalid theme")
	}
	if err := Set(&cfg, "color", "maybe"); err == nil {
		t.Fatal("expected error for invalid color")
	}
	if err := Set(&cfg, "unknown", "x"); err == nil {
		t.Fatal("expected error for unknown key")
	}
}

func TestLoadSaveRoundTrip(t *testing.T) {
	t.Setenv("JUKE_DATA_DIR", t.TempDir())

	cfg := Defaults()
	if err := Set(&cfg, "theme", "sunset"); err != nil {
		t.Fatal(err)
	}
	if err := Set(&cfg, "spinner", "dots"); err != nil {
		t.Fatal(err)
	}
	if err := Set(&cfg, "download_dir", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}

	loaded := Load()
	if loaded.Theme != "sunset" || loaded.Spinner != "dots" || loaded.DownloadDir != cfg.DownloadDir {
		t.Fatalf("round trip mismatch: %+v vs %+v", loaded, cfg)
	}
}
