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
// 「不要」と判定済みならアーカイブだけをごみ箱へ移せる。フォルダは残す。
func TestZipOnlyMoveMovesArchiveAndKeepsFolder(t *testing.T) {
	app, outerZip, outerFolder, innerZip, innerFolder := nestedZipOnlyApp(t)
	if _, err := app.SetTriageDetailed("outer", "discard"); err != nil {
		t.Fatal(err)
	}
	response, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true)
	if err != nil {
		t.Fatalf("zip only move must be allowed for a discarded item: %v", err)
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

// 未判定の項目は、破棄プレビューと同じく「ZIPのみ」でも拒否する。
func TestZipOnlyMoveRequiresDiscardDecision(t *testing.T) {
	app, outerZip, _, _, _ := nestedZipOnlyApp(t)
	_, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true)
	if err == nil {
		t.Fatal("zip only move without a discard decision must fail")
	}
	if !strings.Contains(err.Error(), "ZIPのみ") {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, statErr := os.Stat(outerZip); statErr != nil {
		t.Fatalf("archive must stay in place: %v", statErr)
	}
}

// 保存判定の項目は従来どおり拒否する。
func TestZipOnlyMoveRejectsSavedItem(t *testing.T) {
	app, outerZip, _, _, _ := nestedZipOnlyApp(t)
	if _, err := app.SetTriageDetailed("outer", "save"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodZip}}, true); err == nil {
		t.Fatal("zip only move for a saved item must fail")
	}
	if _, statErr := os.Stat(outerZip); statErr != nil {
		t.Fatalf("archive must stay in place: %v", statErr)
	}
}

// ZIPとフォルダの両方は、破棄プレビュー（対象の集約と covered の表示）を経由させる。
func TestBothMethodStillRequiresDiscardPreview(t *testing.T) {
	app, _, _, _, _ := nestedZipOnlyApp(t)
	if _, err := app.SetTriageDetailed("outer", "discard"); err != nil {
		t.Fatal(err)
	}
	_, err := app.DeleteSelected([]MoveRequest{{ID: "outer", Method: MoveMethodBoth}}, true)
	if err == nil || !strings.Contains(err.Error(), "破棄プレビュー") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// 選択肢の段階でも、未判定の項目は ZIPのみ を選べないようにする。
func TestZipOnlyOptionRequiresDiscardTriage(t *testing.T) {
	app, _, _, _, _ := nestedZipOnlyApp(t)
	options := app.GetMoveOptions([]string{"outer"})
	if len(options) != 1 {
		t.Fatalf("want 1 option, got %d", len(options))
	}
	if options[0].CanZip {
		t.Fatal("zip only must be unavailable before the item is judged 不要")
	}
	if !strings.Contains(options[0].Warning, "不要") {
		t.Fatalf("want a hint about the needed triage state, got %q", options[0].Warning)
	}
	if _, err := app.SetTriageDetailed("outer", "discard"); err != nil {
		t.Fatal(err)
	}
	options = app.GetMoveOptions([]string{"outer"})
	if !options[0].CanZip {
		t.Fatalf("zip only must be available after judging 不要: %+v", options[0])
	}
}

// 移動済みのアーカイブは成功ではなくスキップとして返す。
func TestZipOnlyMoveSkipsAlreadyMovedArchive(t *testing.T) {
	app, _, _, _, _ := nestedZipOnlyApp(t)
	if _, err := app.SetTriageDetailed("outer", "discard"); err != nil {
		t.Fatal(err)
	}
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
