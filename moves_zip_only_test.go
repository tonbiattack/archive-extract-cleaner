package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonbiattack/archive-extract-cleaner/internal/model"
	"github.com/tonbiattack/archive-extract-cleaner/internal/testutil"
)

// nestedZipOnlyApp は「外側のアーカイブと展開フォルダ」＋「展開フォルダの
// 中にあるアーカイブと展開フォルダ」という形を作る。移動直前の再検証は
// 「アーカイブとフォルダの内容一致」を見るため、実データと同じく
// 外側の zip にも内側の zip とフォルダを含めて一致させる。
func nestedZipOnlyApp(t *testing.T) (app *App, outerZip, outerFolder, innerZip, innerFolder string) {
	t.Helper()
	root := t.TempDir()
	outerZip = filepath.Join(root, "夏祭り.zip")
	outerFolder = filepath.Join(root, "夏祭り")
	innerZip = filepath.Join(outerFolder, "夏祭り.zip")
	innerFolder = filepath.Join(outerFolder, "夏祭り")

	if err := testutil.WriteZip(innerZip, []testutil.Entry{{Name: "photo.jpg", Content: "inner"}}); err != nil {
		t.Fatal(err)
	}
	innerBytes, err := os.ReadFile(innerZip)
	if err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(innerFolder, "photo.jpg", "inner"); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(outerFolder, "photo.jpg", "outer"); err != nil {
		t.Fatal(err)
	}
	entries := []testutil.Entry{
		{Name: "photo.jpg", Content: "outer"},
		{Name: "夏祭り.zip", Content: string(innerBytes)},
		{Name: "夏祭り/photo.jpg", Content: "inner"},
	}
	if err := testutil.WriteZip(outerZip, entries); err != nil {
		t.Fatal(err)
	}

	app = newTestApp(t)
	app.items = []model.Item{
		{ID: "outer", ZipPath: outerZip, FolderPath: outerFolder, Verdict: model.VerdictDeleteCandidate},
		{ID: "inner", ZipPath: innerZip, FolderPath: innerFolder, Verdict: model.VerdictDeleteCandidate},
	}
	app.index = map[string]int{"outer": 0, "inner": 1}
	app.roots = []string{root}
	return app, outerZip, outerFolder, innerZip, innerFolder
}

// 入れ子のアーカイブ（解凍済みフォルダの中に別の zip とフォルダがある）でも、
// アーカイブだけをごみ箱へ移せる。仕分けは不要（ごみ箱から戻せるため）。フォルダは残す。
func TestZipOnlyMoveMovesArchiveAndKeepsFolder(t *testing.T) {
	app, outerZip, outerFolder, innerZip, innerFolder := nestedZipOnlyApp(t)
	response, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true)
	if err != nil {
		t.Fatalf("zip only move must be allowed without a triage decision: %v", err)
	}
	if len(response.Results) != 1 {
		t.Fatalf("want 1 result, got %d", len(response.Results))
	}
	result := response.Results[0]
	if result.Skipped || !result.Success {
		t.Fatalf("want success, got %+v", result)
	}
	if response.Succeeded != 1 {
		t.Fatalf("want 1 succeeded, got %d", response.Succeeded)
	}
	if _, err := os.Stat(outerZip); !os.IsNotExist(err) {
		t.Fatalf("archive should be gone, stat err = %v", err)
	}
	for _, path := range []string{outerFolder, innerZip, innerFolder} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s must remain after a zip only move: %v", path, err)
		}
	}
	if !app.items[0].ZipMoved || app.items[0].FolderMoved {
		t.Fatalf("item flags after zip only move: %+v", app.items[0])
	}
}

// 仕分けの状態に関係なく、内容が一致しているアーカイブは動かせる。
func TestZipOnlyMoveAllowsSavedItem(t *testing.T) {
	app, outerZip, _, _, _ := nestedZipOnlyApp(t)
	if _, err := app.SetTriageDetailed("outer", "save"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true); err != nil {
		t.Fatalf("zip only move for a saved item must be allowed: %v", err)
	}
	if _, statErr := os.Stat(outerZip); !os.IsNotExist(statErr) {
		t.Fatalf("archive should be gone, stat err = %v", statErr)
	}
}

// 内容が変わったアーカイブは、安全のため移動しない。
func TestZipOnlyMoveRefusesChangedContents(t *testing.T) {
	app, outerZip, outerFolder, _, _ := nestedZipOnlyApp(t)
	if err := os.WriteFile(filepath.Join(outerFolder, "extra.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	response, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 1 || response.Results[0].Success {
		t.Fatalf("want a refusal, got %+v", response.Results)
	}
	if _, statErr := os.Stat(outerZip); statErr != nil {
		t.Fatalf("archive must stay in place: %v", statErr)
	}
}

// ZIPとフォルダの両方は、破棄プレビュー（対象の集約と covered の表示）を経由させる。
func TestBothMethodStillRequiresDiscardPreview(t *testing.T) {
	app, _, _, _, _ := nestedZipOnlyApp(t)
	_, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodBoth}}, true)
	if err == nil || !strings.Contains(err.Error(), "破棄プレビュー") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// 選択肢は最初から ZIPのみ を選べる（仕分けを必須にしない）。
func TestZipOnlyOptionAvailableWithoutTriage(t *testing.T) {
	app, _, _, _, _ := nestedZipOnlyApp(t)
	options := app.GetMoveOptions([]string{"outer"})
	if len(options) != 1 {
		t.Fatalf("want 1 option, got %d", len(options))
	}
	if !options[0].CanZip {
		t.Fatalf("zip only must be selectable: %+v", options[0])
	}
	if !options[0].CanFolder || !options[0].CanBoth {
		t.Fatalf("other methods must stay available: %+v", options[0])
	}
}

// 移動済みのアーカイブは成功ではなくスキップとして返す。
func TestZipOnlyMoveSkipsAlreadyMovedArchive(t *testing.T) {
	app, _, _, _, _ := nestedZipOnlyApp(t)
	if _, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true); err != nil {
		t.Fatal(err)
	}
	response, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true)
	if err != nil {
		t.Fatalf("repeated zip only move must not fail the batch: %v", err)
	}
	if len(response.Results) != 1 || !response.Results[0].Skipped {
		t.Fatalf("want skipped result, got %+v", response.Results)
	}
	if !strings.Contains(response.Results[0].Reason, "既に移動済み") {
		t.Fatalf("unexpected reason: %q", response.Results[0].Reason)
	}
}
