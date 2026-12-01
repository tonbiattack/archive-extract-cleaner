package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Update は値を保存し、手書きの未知のキーは残す。
func TestUpdateWritesValuesAndKeepsHandWrittenKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	original := "{\n  \"custom\": {\"note\": \"keep\"},\n  \"workers\": 4,\n  \"archiveSearch\": {\"enabled\": false}\n}\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Update(path, func(cfg *Config) {
		cfg.Workers = 99
		cfg.ArchiveSearch.Enabled = true
		cfg.ArchiveSearch.Drives = []string{"e", "e", "f"}
		cfg.ArchiveSearch.RelativePath = "  save  "
		cfg.ArchiveTool = "  C:\\7z.exe  "
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if cfg.Workers != 16 {
		t.Fatalf("workers must be clamped: %d", cfg.Workers)
	}
	if got := strings.Join(cfg.ArchiveSearch.Drives, ","); got != "E,F" {
		t.Fatalf("drives must be normalized: %q", got)
	}
	if cfg.ArchiveSearch.RelativePath != "save" {
		t.Fatalf("relativePath must be trimmed: %q", cfg.ArchiveSearch.RelativePath)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, fragment := range []string{`"custom"`, "keep", `"workers": 16`, `"enabled": true`} {
		if !strings.Contains(text, fragment) {
			t.Fatalf("saved config must contain %s:\n%s", fragment, text)
		}
	}

	loaded, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.ArchiveTool != `C:\7z.exe` || !loaded.ArchiveSearch.Enabled {
		t.Fatalf("saved values not loaded: %+v", loaded)
	}
}

// AI を無効にしても接続先は残す（設定画面から再入力させない）。
func TestUpdateKeepsAIEndpointWhileDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	original := `{"ai":{"enabled":false,"endpoint":"https://api.example.com/v1"}}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Update(path, func(cfg *Config) { cfg.AI.Enabled = false })
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if cfg.AI.Endpoint != "https://api.example.com/v1" {
		t.Fatalf("endpoint must be kept while disabled: %q", cfg.AI.Endpoint)
	}
	loaded, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AI.Endpoint != "https://api.example.com/v1" {
		t.Fatalf("endpoint must survive a reload: %q", loaded.AI.Endpoint)
	}
}

// Update は設定ファイルが無くても既定値から作る。
func TestUpdateCreatesFileFromDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	cfg, err := Update(path, func(cfg *Config) { cfg.ArchiveSearch.Enabled = true })
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !cfg.ArchiveSearch.Enabled {
		t.Fatalf("patch not applied: %+v", cfg.ArchiveSearch)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config must be created: %v", err)
	}
	if !strings.Contains(string(data), `"limits"`) {
		t.Fatalf("defaults must be written:\n%s", data)
	}
}
