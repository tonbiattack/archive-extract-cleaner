package main

import (
	"fmt"
	"path/filepath"

	"github.com/tonbiattack/archive-extract-cleaner/internal/archive"
	"github.com/tonbiattack/archive-extract-cleaner/internal/config"
	"github.com/tonbiattack/archive-extract-cleaner/internal/transfer"
)

// Settings は画面の設定ダイアログが扱う項目。
//
// Limits は保護のための上限なので画面からは変更しない（設定ファイルを直接編集する）。
// APIキーそのものは返さない。環境変数名だけを返す。
type Settings struct {
	ArchiveSearchEnabled      bool     `json:"archiveSearchEnabled"`
	ArchiveSearchDrives       []string `json:"archiveSearchDrives"`
	ArchiveSearchRelativePath string   `json:"archiveSearchRelativePath"`
	ArchiveSearchRecursive    bool     `json:"archiveSearchRecursive"`
	ArchiveSearchMaxDepth     int      `json:"archiveSearchMaxDepth"`
	ArchiveSearchMaxEntries   int      `json:"archiveSearchMaxEntries"`
	Workers                   int      `json:"workers"`
	ArchiveTool               string   `json:"archiveTool"`
	MultiDriveCopyScript      string   `json:"multiDriveCopyScript"`
	MultiDriveCopyPreset      string   `json:"multiDriveCopyPreset"`
	AIEnabled                 bool     `json:"aiEnabled"`
	AIModel                   string   `json:"aiModel"`
	AIEndpoint                string   `json:"aiEndpoint"`
	AIKeyEnv                  string   `json:"aiKeyEnv"`
	AIAllowInsecure           bool     `json:"aiAllowInsecure"`
	UIWorkflowMode            string   `json:"uiWorkflowMode"`
	ConfigPath                string   `json:"configPath"`
}

// GetSettings は保存済みの設定を返す。
func (a *App) GetSettings() Settings {
	cfg, path, err := config.Load(a.configPath)
	if err != nil {
		cfg = config.Default()
	}
	return settingsFromConfig(cfg, path)
}

// SaveSettings は設定を保存し、実行中の App にも反映する。
func (a *App) SaveSettings(s Settings) (Settings, error) {
	cfg, err := config.Update(a.configPath, func(cfg *config.Config) {
		cfg.ArchiveSearch.Enabled = s.ArchiveSearchEnabled
		cfg.ArchiveSearch.Drives = s.ArchiveSearchDrives
		cfg.ArchiveSearch.RelativePath = s.ArchiveSearchRelativePath
		cfg.ArchiveSearch.Recursive = s.ArchiveSearchRecursive
		cfg.ArchiveSearch.MaxDepth = s.ArchiveSearchMaxDepth
		cfg.ArchiveSearch.MaxEntries = s.ArchiveSearchMaxEntries
		cfg.Workers = s.Workers
		cfg.ArchiveTool = s.ArchiveTool
		cfg.MultiDriveCopy.ScriptPath = s.MultiDriveCopyScript
		cfg.MultiDriveCopy.Preset = s.MultiDriveCopyPreset
		cfg.AI.Enabled = s.AIEnabled
		cfg.AI.Model = s.AIModel
		cfg.AI.Endpoint = s.AIEndpoint
		cfg.AI.APIKeyEnv = s.AIKeyEnv
		cfg.AI.AllowInsecure = s.AIAllowInsecure
		cfg.UI.WorkflowMode = s.UIWorkflowMode
	})
	if err != nil {
		return Settings{}, fmt.Errorf("設定を保存できません: %w", err)
	}
	a.applyConfig(cfg)
	return settingsFromConfig(cfg, a.configPath), nil
}

func settingsFromConfig(cfg config.Config, path string) Settings {
	return Settings{
		ArchiveSearchEnabled:      cfg.ArchiveSearch.Enabled,
		ArchiveSearchDrives:       append([]string(nil), cfg.ArchiveSearch.Drives...),
		ArchiveSearchRelativePath: cfg.ArchiveSearch.RelativePath,
		ArchiveSearchRecursive:    cfg.ArchiveSearch.Recursive,
		ArchiveSearchMaxDepth:     cfg.ArchiveSearch.MaxDepth,
		ArchiveSearchMaxEntries:   cfg.ArchiveSearch.MaxEntries,
		Workers:                   cfg.Workers,
		ArchiveTool:               cfg.ArchiveTool,
		MultiDriveCopyScript:      cfg.MultiDriveCopy.ScriptPath,
		MultiDriveCopyPreset:      cfg.MultiDriveCopy.Preset,
		AIEnabled:                 cfg.AI.Enabled,
		AIModel:                   cfg.AI.Model,
		AIEndpoint:                cfg.AI.Endpoint,
		AIKeyEnv:                  cfg.AI.APIKeyEnv,
		AIAllowInsecure:           cfg.AI.AllowInsecure,
		UIWorkflowMode:            cfg.UI.WorkflowMode,
		ConfigPath:                path,
	}
}

// applyConfig は保存後の設定を実行中の App に反映する。
func (a *App) applyConfig(cfg config.Config) {
	archive.ConfigureTool(cfg.ArchiveTool)
	scriptPath := cfg.MultiDriveCopy.ScriptPath
	if scriptPath == "" {
		scriptPath = transfer.DefaultScriptPath()
	} else if abs, err := filepath.Abs(scriptPath); err == nil {
		scriptPath = abs
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.limits = cfg.Limits
	a.workers = cfg.Workers
	a.multiDriveCopyScript = scriptPath
	a.multiDriveCopyPreset = cfg.MultiDriveCopy.Preset
	a.duplicateSearch = cfg.ArchiveSearch
	a.aiEnabled = cfg.AI.Enabled
	a.aiModel = cfg.AI.Model
	a.aiKeyEnv = cfg.AI.APIKeyEnv
	a.aiEndpoint = cfg.AI.Endpoint
	a.aiAllowInsecure = cfg.AI.AllowInsecure
	a.workflowMode = cfg.UI.WorkflowMode
	a.advisor = aiConfigured(cfg.AI.Enabled, cfg.AI.Endpoint, cfg.AI.Model, cfg.AI.APIKeyEnv, cfg.AI.AllowInsecure)
	a.configWarning = ""
}
