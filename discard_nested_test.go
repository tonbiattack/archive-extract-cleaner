package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonbiattack/archive-extract-cleaner/internal/model"
	"github.com/tonbiattack/archive-extract-cleaner/internal/testutil"
)

// nestedDiscardApp は「外側のアーカイブと展開フォルダ」＋「展開フォルダの
// 中にあるアーカイブと展開フォルダ」という実データ（〇かん 夏祭り）の形を作る。
// 再帰スキャンでは内側の zip も独立した項目になるため、両者が選択され得る。
func nestedDiscardApp(t *testing.T) (app *App, outerZip, outerFolder, innerZip, innerFolder string) {
	t.Helper()
	root := t.TempDir()
	outerZip = filepath.Join(root, "夏祭り.zip")
	outerFolder = filepath.Join(root, "夏祭り")
	innerZip = filepath.Join(outerFolder, "夏祭り.zip")
	innerFolder = filepath.Join(outerFolder, "夏祭り")
	if err := testutil.WriteZip(outerZip, []testutil.Entry{{Name: "photo.jpg", Content: "outer"}}); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(outerFolder, "readme.txt", "outer"); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteZip(innerZip, []testutil.Entry{{Name: "photo.jpg", Content: "inner"}}); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(innerFolder, "photo.jpg", "inner"); err != nil {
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

// 内側の項目だけを破棄する場合、外側の項目は選択されていないので許可する。
func TestDiscardPreviewAllowsInnerItemWhenOuterNotSelected(t *testing.T) {
	app, _, _, innerZip, innerFolder := nestedDiscardApp(t)
	if _, err := app.SetTriageDetailed("inner", "discard"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PreviewDiscard([]string{"inner"})
	if err != nil {
		t.Fatalf("inner item must be discardable on its own: %v", err)
	}
	if preview.TargetCount != 2 || len(preview.Paths) != 2 {
		t.Fatalf("want 2 targets, got %d paths %v", preview.TargetCount, preview.Paths)
	}
	if preview.FileCount != 1 || preview.FolderCount != 1 {
		t.Fatalf("want 1 file / 1 folder, got %d / %d", preview.FileCount, preview.FolderCount)
	}
	if len(preview.Covered) != 0 {
		t.Fatalf("nothing is covered here, got %v", preview.Covered)
	}
	if preview.Paths[0] != innerZip || preview.Paths[1] != innerFolder {
		t.Fatalf("unexpected paths %v", preview.Paths)
	}
}

// 外側と内側を同時に選択したら、外側の1回に集約し、内側は「一緒に移動」として
// 報告する（paths と結果を実態と一致させる）。
func TestDiscardPreviewCollapsesSelectedNestedItems(t *testing.T) {
	app, outerZip, outerFolder, innerZip, innerFolder := nestedDiscardApp(t)
	for _, id := range []string{"outer", "inner"} {
		if _, err := app.SetTriageDetailed(id, "discard"); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := app.PreviewDiscard([]string{"outer", "inner"})
	if err != nil {
		t.Fatalf("nested selection must collapse instead of failing: %v", err)
	}
	if preview.ItemCount != 2 {
		t.Fatalf("want 2 items, got %d", preview.ItemCount)
	}
	if preview.TargetCount != 2 || len(preview.Paths) != 2 {
		t.Fatalf("want only the outer targets, got %d paths %v", preview.TargetCount, preview.Paths)
	}
	if preview.Paths[0] != outerZip || preview.Paths[1] != outerFolder {
		t.Fatalf("unexpected paths %v", preview.Paths)
	}
	if preview.FileCount != 1 || preview.FolderCount != 1 {
		t.Fatalf("counts must describe the moves only, got %d files / %d folders", preview.FileCount, preview.FolderCount)
	}
	if preview.Bytes <= 0 {
		t.Fatalf("bytes must stay positive, got %d", preview.Bytes)
	}
	if len(preview.Covered) != 2 {
		t.Fatalf("want 2 covered paths, got %v", preview.Covered)
	}
	want := map[string]string{innerZip: outerFolder, innerFolder: outerFolder}
	for _, cov := range preview.Covered {
		by, ok := want[cov.Path]
		if !ok {
			t.Fatalf("unexpected covered path %q", cov.Path)
		}
		if cov.CoveredBy != by {
			t.Fatalf("covered path %q: want coveredBy %q, got %q", cov.Path, by, cov.CoveredBy)
		}
		if cov.ItemID != "inner" {
			t.Fatalf("covered path %q: want item inner, got %q", cov.Path, cov.ItemID)
		}
	}
}

// 外側の項目は、移動済みの項目が中に残っていても破棄できる
// （二度目以降の破棄で「まだ中にある」と誤判定しない）。
func TestDiscardPreviewSkipsAlreadyMovedItems(t *testing.T) {
	app, _, _, innerZip, innerFolder := nestedDiscardApp(t)
	app.items[1].ZipMoved = true
	app.items[1].FolderMoved = true
	if err := os.RemoveAll(innerZip); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(innerFolder); err != nil {
		t.Fatal(err)
	}
	// 内側が消えると外側フォルダの中身が変わるため、判定は付け直す。
	if _, err := app.SetTriageDetailed("outer", "discard"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PreviewDiscard([]string{"outer"})
	if err != nil {
		t.Fatalf("already moved item must not block the outer folder: %v", err)
	}
	if preview.TargetCount != 2 {
		t.Fatalf("want 2 targets, got %d", preview.TargetCount)
	}
	if len(preview.Covered) != 0 {
		t.Fatalf("nothing is covered here, got %v", preview.Covered)
	}
}

// 集約した破棄は、親の移動1回で内側の項目も移動済みにし、成功として返す。
func TestRecycleDiscardMovesCoveredItemWithParent(t *testing.T) {
	app, outerZip, outerFolder, innerZip, innerFolder := nestedDiscardApp(t)
	for _, id := range []string{"outer", "inner"} {
		if _, err := app.SetTriageDetailed(id, "discard"); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := app.PreviewDiscard([]string{"outer", "inner"})
	if err != nil {
		t.Fatal(err)
	}
	var moved []string
	app.mover = func(p string) error {
		moved = append(moved, p)
		return os.RemoveAll(p)
	}
	result, err := app.RecycleDiscardDetailed(preview.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Warning != "" {
		t.Fatalf("unexpected warning: %s", result.Warning)
	}
	if len(moved) != 2 || moved[0] != outerZip || moved[1] != outerFolder {
		t.Fatalf("covered targets must not be moved on their own, moved %v", moved)
	}
	if len(result.Results) != 4 {
		t.Fatalf("want 4 results (2 moved + 2 covered), got %v", result.Results)
	}
	for _, r := range result.Results {
		if !r.Success {
			t.Fatalf("result %q failed: %s", r.Path, r.Reason)
		}
	}
	coveredReasons := 0
	for _, r := range result.Results {
		if r.Path == innerZip || r.Path == innerFolder {
			if !strings.Contains(r.Reason, "moved with") {
				t.Fatalf("covered result %q: unexpected reason %q", r.Path, r.Reason)
			}
			coveredReasons++
		}
	}
	if coveredReasons != 2 {
		t.Fatalf("want 2 covered results, got %d", coveredReasons)
	}
	inner := app.items[app.index["inner"]]
	if !inner.ZipMoved || !inner.FolderMoved {
		t.Fatalf("covered item must be marked moved, got %+v", inner)
	}
	decisions, err := readTriage(app.triageFile())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := decisions["inner"]; ok {
		t.Fatal("covered item must lose its decision")
	}
}
