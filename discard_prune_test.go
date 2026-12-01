package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonbiattack/archive-extract-cleaner/internal/model"
	"github.com/tonbiattack/archive-extract-cleaner/internal/testutil"
)

// pruneApp は「親フォルダの中にアーカイブと展開フォルダがある」形を作る。
// 実データの C:\Users\...\Downloads\〇かん 夏祭り\夏祭り.zip に相当する。
func pruneApp(t *testing.T) (app *App, root, parent, zipPath, folderPath string) {
	t.Helper()
	root = t.TempDir()
	parent = filepath.Join(root, "container")
	zipPath = filepath.Join(parent, "x.zip")
	folderPath = filepath.Join(parent, "x")
	if err := testutil.WriteZip(zipPath, []testutil.Entry{{Name: "a.txt", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(folderPath, "a.txt", "x"); err != nil {
		t.Fatal(err)
	}

	app = newTestApp(t)
	app.items = []model.Item{
		{ID: "x", ZipPath: zipPath, FolderPath: folderPath, Verdict: model.VerdictDeleteCandidate},
	}
	app.index = map[string]int{"x": 0}
	app.roots = []string{root}
	return app, root, parent, zipPath, folderPath
}

func TestRecycleDiscardPrunesEmptiedParentFolder(t *testing.T) {
	app, root, parent, _, _ := pruneApp(t)
	if _, err := app.SetTriageDetailed("x", "discard"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PreviewDiscard([]string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.RecycleDiscardDetailed(preview.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatalf("emptied parent must be recycled, stat err = %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("scan root must stay: %v", err)
	}
	pruned := 0
	for _, r := range result.Results {
		if r.Path == parent && r.Success && strings.Contains(r.Reason, "空になった親フォルダ") {
			pruned++
		}
	}
	if pruned != 1 {
		t.Fatalf("want one prune result for %q, got %v", parent, result.Results)
	}
}

func TestRecycleDiscardKeepsParentWithOtherFiles(t *testing.T) {
	app, _, parent, _, _ := pruneApp(t)
	if err := testutil.WriteFile(parent, "keep.txt", "keep"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetTriageDetailed("x", "discard"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PreviewDiscard([]string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.RecycleDiscardDetailed(preview.Token, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "keep.txt")); err != nil {
		t.Fatalf("unrelated file must survive: %v", err)
	}
}

func TestRecycleDiscardKeepsParentOwnedByAnotherItem(t *testing.T) {
	root := t.TempDir()
	outer := filepath.Join(root, "outer")
	outerZip := filepath.Join(root, "outer.zip")
	innerZip := filepath.Join(outer, "x.zip")
	innerFolder := filepath.Join(outer, "x")
	if err := testutil.WriteZip(outerZip, []testutil.Entry{{Name: "x.zip", Content: "inner"}}); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteZip(innerZip, []testutil.Entry{{Name: "a.txt", Content: "x"}}); err != nil {
		t.Fatal(err)
	}
	if err := testutil.WriteFile(innerFolder, "a.txt", "x"); err != nil {
		t.Fatal(err)
	}

	app := newTestApp(t)
	app.items = []model.Item{
		{ID: "outer", ZipPath: outerZip, FolderPath: outer, Verdict: model.VerdictDeleteCandidate},
		{ID: "inner", ZipPath: innerZip, FolderPath: innerFolder, Verdict: model.VerdictDeleteCandidate},
	}
	app.index = map[string]int{"outer": 0, "inner": 1}
	app.roots = []string{root}
	if _, err := app.SetTriageDetailed("inner", "discard"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PreviewDiscard([]string{"inner"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.RecycleDiscardDetailed(preview.Token, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outer); err != nil {
		t.Fatalf("folder that is still a scanned item must stay: %v", err)
	}
}

func TestRecycleDiscardDoesNotPruneWhenNothingMoved(t *testing.T) {
	app, _, parent, _, _ := pruneApp(t)
	if _, err := app.SetTriageDetailed("x", "discard"); err != nil {
		t.Fatal(err)
	}
	preview, err := app.PreviewDiscard([]string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	// 移動が 1 件も成功しないなら、親フォルダにも手を出さない。
	app.mover = func(string) error { return errors.New("mover down") }
	if _, err := app.RecycleDiscardDetailed(preview.Token, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "x")); err != nil {
		t.Fatalf("folder must stay when the move failed: %v", err)
	}
}
