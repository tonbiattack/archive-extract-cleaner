package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonbiattack/archive-extract-cleaner/internal/config"
)

// 設定はファイルへ書かれ、実行中の App にもすぐ反映される。
func TestSaveSettingsWritesFileAndAppliesToRunningApp(t *testing.T) {
	app := newTestApp(t)
	app.configPath = filepath.Join(t.TempDir(), "config.json")

	saved, err := app.SaveSettings(Settings{
		ArchiveSearchEnabled:      true,
		ArchiveSearchDrives:       []string{"e", "f"},
		ArchiveSearchRelativePath: " save ",
		ArchiveSearchRecursive:    true,
		ArchiveSearchMaxDepth:     4,
		ArchiveSearchMaxEntries:   1000,
		Workers:                   8,
		ArchiveTool:               ` C:\tools\7z.exe `,
		MultiDriveCopyScript:      ` C:\tools\copy.ps1 `,
		MultiDriveCopyPreset:      " daily ",
		AIEnabled:                 true,
		AIModel:                   " gpt-4o-mini ",
		AIEndpoint:                " https://api.example.com/v1 ",
		AIKeyEnv:                  " MY_KEY ",
		AIAllowInsecure:           true,
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if !saved.ArchiveSearchEnabled || saved.Workers != 8 {
		t.Fatalf("saved settings not applied: %+v", saved)
	}
	if saved.ArchiveSearchRelativePath != "save" || saved.AIModel != "gpt-4o-mini" {
		t.Fatalf("values must be normalized: %+v", saved)
	}

	// 実行中の App に反映される（再起動を要求しない）。
	if state := app.GetDuplicateState(); !state.Enabled || len(state.Drives) != 2 || state.Drives[0] != "E" {
		t.Fatalf("duplicate search not applied: %+v", state)
	}
	if app.workers != 8 {
		t.Fatalf("workers not applied: %d", app.workers)
	}
	if app.aiModel != "gpt-4o-mini" || !app.aiEnabled {
		t.Fatalf("ai settings not applied: %q %v", app.aiModel, app.aiEnabled)
	}

	// ファイルにも書かれている。
	data, err := os.ReadFile(app.configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(data)
	for _, fragment := range []string{`"archiveSearch"`, `"relativePath": "save"`, `"workers": 8`} {
		if !strings.Contains(text, fragment) {
			t.Fatalf("config file must contain %s:\n%s", fragment, text)
		}
	}

	// 読み直しても同じ値になる。
	loaded := app.GetSettings()
	if loaded.Workers != 8 || loaded.ArchiveSearchRelativePath != "save" || len(loaded.ArchiveSearchDrives) != 2 {
		t.Fatalf("GetSettings mismatch: %+v", loaded)
	}
}

// 手書きした未知のキーは保存で消さない。
func TestSaveSettingsKeepsHandWrittenKeys(t *testing.T) {
	app := newTestApp(t)
	app.configPath = filepath.Join(t.TempDir(), "config.json")
	original := "{\n  \"custom\": {\"note\": \"keep\"},\n  \"workers\": 4\n}\n"
	if err := os.WriteFile(app.configPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveSettings(Settings{Workers: 2}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	data, err := os.ReadFile(app.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"custom"`) || !strings.Contains(string(data), "keep") {
		t.Fatalf("unknown key was dropped:\n%s", data)
	}
	cfg, _, err := config.Load(app.configPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Workers != 2 {
		t.Fatalf("workers not saved: %d", cfg.Workers)
	}
}

// 画面の進め方（ui.workflowMode）も保存され、実行中の App に反映される。
func TestSaveSettingsStoresWorkflowMode(t *testing.T) {
	app := newTestApp(t)
	app.configPath = filepath.Join(t.TempDir(), "config.json")

	if got := app.GetSettings().UIWorkflowMode; got != "inline" {
		t.Fatalf("unset workflow mode = %q, want inline", got)
	}
	saved, err := app.SaveSettings(Settings{UIWorkflowMode: "batch"})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if saved.UIWorkflowMode != "batch" {
		t.Fatalf("saved workflow mode = %q", saved.UIWorkflowMode)
	}
	if app.workflowMode != "batch" {
		t.Fatalf("applied workflow mode = %q", app.workflowMode)
	}
	if got := app.GetSettings().UIWorkflowMode; got != "batch" {
		t.Fatalf("reloaded workflow mode = %q", got)
	}

	// 未知の値は inline に寄せる。
	saved, err = app.SaveSettings(Settings{UIWorkflowMode: "something"})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if saved.UIWorkflowMode != "inline" || app.workflowMode != "inline" {
		t.Fatalf("unknown mode not normalized: %+v / %q", saved.UIWorkflowMode, app.workflowMode)
	}
}
