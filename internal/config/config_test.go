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
	if err := Set(&cfg, "repeat", "all"); err != nil || cfg.Repeat != "all" {
		t.Fatalf("Set repeat = %v, cfg.Repeat = %q", err, cfg.Repeat)
	}
	if err := Set(&cfg, "shuffle", "on"); err != nil || !cfg.Shuffle {
		t.Fatalf("Set shuffle = %v, cfg.Shuffle = %v", err, cfg.Shuffle)
	}
	if err := Set(&cfg, "video_feel", "on"); err != nil || cfg.VideoFeel != "on" {
		t.Fatalf("Set video_feel = %v, cfg.VideoFeel = %q", err, cfg.VideoFeel)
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
