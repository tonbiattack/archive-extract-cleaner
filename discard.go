package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tonbiattack/archive-extract-cleaner/internal/model"
	"github.com/tonbiattack/archive-extract-cleaner/internal/oplog"
	"github.com/tonbiattack/archive-extract-cleaner/internal/removal"
	"github.com/tonbiattack/archive-extract-cleaner/internal/winpath"
)

type DiscardPreview struct {
	Token       string           `json:"token"`
	Paths       []string         `json:"paths"`
	ItemCount   int              `json:"itemCount"`
	TargetCount int              `json:"targetCount"`
	Bytes       int64            `json:"bytes"`
	FileCount   int              `json:"fileCount"`
	FolderCount int              `json:"folderCount"`
	Targets     []DiscardTarget  `json:"targets"`
	Covered     []DiscardCovered `json:"covered,omitempty"`
}
type DiscardTarget struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	ItemID string `json:"itemId"`
}

// DiscardCovered は、親フォルダと一緒にごみ箱へ入るため個別には移動しない
// パスを表す。CoveredBy はその親にあたる、実際に移動するパス。
type DiscardCovered struct {
	Path      string `json:"path"`
	ItemID    string `json:"itemId"`
	CoveredBy string `json:"coveredBy"`
}

type discardSnapshot struct {
	token        string
	ids          []string
	paths        []string
	fingerprints map[string]string
	targetHashes map[string]string
	owners       map[string]string
	covered      []DiscardCovered
}
type DiscardResult struct {
	Path    string `json:"path"`
	Success bool   `json:"success"`
	Reason  string `json:"reason"`
}

type discardCandidate struct {
	path  string
	owner string
	hash  string
	size  int64
}

func (a *App) PreviewDiscard(ids []string) (DiscardPreview, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.discardPreview = nil
	if a.scanning || a.deleting {
		return DiscardPreview{}, errors.New("operation in progress")
	}
	if len(ids) == 0 {
		return DiscardPreview{}, errors.New("no items selected")
	}
	decisions, err := readTriage(a.triageFile())
	if err != nil {
		return DiscardPreview{}, err
	}
	snapshot := &discardSnapshot{fingerprints: map[string]string{}, targetHashes: map[string]string{}, owners: map[string]string{}}
	seen := map[string]bool{}
	pathSeen := map[string]bool{}
	var candidates []discardCandidate
	for _, id := range ids {
		if seen[id] {
			return DiscardPreview{}, fmt.Errorf("item %s: selected more than once; remove the duplicate", id)
		}
		seen[id] = true
		idx, ok := a.index[id]
		if !ok {
			return DiscardPreview{}, fmt.Errorf("item %s: not found; refresh the selection", id)
		}
		item := a.items[idx]
		if len(item.RelatedFolders) > 0 {
			return DiscardPreview{}, fmt.Errorf("item %s (archive %s, folder %s, related folders %s): ambiguous; resolve the related folders before recycling", id, item.ZipPath, item.FolderPath, item.RelatedFolders)
		}
		if triageState(item, a.roots, decisions) != "discard" {
			return DiscardPreview{}, fmt.Errorf("item %s (archive %s, folder %s): not currently discarded or changed; review and mark discard again", id, item.ZipPath, item.FolderPath)
		}
		snapshot.ids = append(snapshot.ids, id)
		snapshot.fingerprints[id] = decisions[id].Fingerprint
		zipPath, folderPath := item.ZipPath, item.FolderPath
		if item.ZipMoved {
			zipPath = ""
		}
		if item.FolderMoved {
			folderPath = ""
		}
		for _, p := range []string{zipPath, folderPath} {
			if p == "" {
				continue
			}
			abs, err := winpath.CleanAbs(p)
			if err != nil {
				return DiscardPreview{}, fmt.Errorf("item %s path %s: invalid target: %w", id, p, err)
			}
			key := winpath.Key(abs)
			if pathSeen[key] {
				return DiscardPreview{}, fmt.Errorf("item %s path %s: duplicate target; remove the duplicate selection", id, abs)
			}
			pathSeen[key] = true
			fp, size, err := triageFingerprintSize(model.Item{ID: "target", ZipPath: abs}, a.roots)
			if err != nil {
				return DiscardPreview{}, fmt.Errorf("item %s path %s: cannot inspect target: %w", id, abs, err)
			}
			candidates = append(candidates, discardCandidate{path: abs, owner: id, hash: fp, size: size})
		}
	}
	if len(candidates) == 0 {
		return DiscardPreview{}, errors.New("no paths")
	}
	// A target inside another selected target is not moved on its own: the
	// parent directory already takes it. Keep the outermost target and report
	// the inner ones as covered, so the confirmation, the counts, and the
	// results all describe what actually moves.
	insideAnother := make([]bool, len(candidates))
	for i, c := range candidates {
		for j, other := range candidates {
			if i != j && winpath.IsWithin(other.path, c.path) {
				insideAnother[i] = true
				break
			}
		}
	}
	kept := make([]discardCandidate, 0, len(candidates))
	for i, c := range candidates {
		if !insideAnother[i] {
			kept = append(kept, c)
		}
	}
	var covered []DiscardCovered
	for i, c := range candidates {
		if !insideAnother[i] {
			continue
		}
		coveredBy := ""
		for _, k := range kept {
			if winpath.IsWithin(k.path, c.path) && (coveredBy == "" || len(k.path) < len(coveredBy)) {
				coveredBy = k.path
			}
		}
		covered = append(covered, DiscardCovered{Path: c.path, ItemID: c.owner, CoveredBy: coveredBy})
	}
	var total int64
	snapshot.paths = make([]string, 0, len(kept))
	for _, c := range kept {
		if c.size > int64(^uint64(0)>>1)-total {
			return DiscardPreview{}, fmt.Errorf("item %s path %s: total size exceeds supported range", c.owner, c.path)
		}
		total += c.size
		snapshot.paths = append(snapshot.paths, c.path)
		snapshot.targetHashes[c.path] = c.hash
		snapshot.owners[c.path] = c.owner
	}
	snapshot.covered = covered
	selected := make(map[string]bool, len(snapshot.ids))
	for _, id := range snapshot.ids {
		selected[id] = true
	}
	// A directory target must not take another scanned item with it, unless
	// that item is part of this same batch (its own target then collapses into
	// this one). A target that merely sits inside another item's folder is
	// fine: the outer item keeps its own target, and its decision is dropped by
	// the usual content check once the folder changes.
	targets := make([]DiscardTarget, 0, len(kept))
	fileCount, folderCount := 0, 0
	for _, target := range kept {
		info, err := os.Lstat(target.path)
		if err != nil {
			return DiscardPreview{}, fmt.Errorf("item %s path %s: cannot inspect target: %w", target.owner, target.path, err)
		}
		kind := "file"
		if info.IsDir() {
			kind = "folder"
			folderCount++
		} else if info.Mode().IsRegular() {
			fileCount++
		} else {
			return DiscardPreview{}, fmt.Errorf("item %s path %s: unsupported target type", target.owner, target.path)
		}
		targets = append(targets, DiscardTarget{Path: target.path, Kind: kind, Reason: "manual_discard", ItemID: target.owner})
		for _, item := range a.items {
			// AMBIGUOUS の RelatedFolders は「対応先」ではなく「候補」であり、
			// どれが実際に対応するか決まっていない。これを重複判定に使うと、
			// 候補に含まれるだけの無関係なフォルダ（例: 0 (1) (15).zip の候補に
			// 0 (1) (13) が入る）を破棄できなくなる。
			// 実際に対応が確定している項目だけを重複判定の対象にする。
			if item.Verdict == model.VerdictAmbiguous {
				continue
			}
			for _, other := range append([]string{item.ZipPath, item.FolderPath}, item.RelatedFolders...) {
				if other == "" {
					continue
				}
				// 移動済みのパスはもう存在しないので衝突しない。
				if item.ZipMoved && winpath.EqualPath(other, item.ZipPath) {
					continue
				}
				if item.FolderMoved && winpath.EqualPath(other, item.FolderPath) {
					continue
				}
				if winpath.EqualPath(target.path, other) {
					if item.ID != target.owner {
						return DiscardPreview{}, fmt.Errorf("item %s path %s overlaps item %s path %s; resolve the overlap before recycling", target.owner, target.path, item.ID, other)
					}
					continue
				}
				if winpath.IsWithin(target.path, other) {
					if selected[item.ID] {
						continue
					}
					return DiscardPreview{}, fmt.Errorf("item %s path %s contains item %s path %s; extract or move that item first", target.owner, target.path, item.ID, other)
				}
			}
		}
	}
	token := make([]byte, 32)
	if _, err = rand.Read(token); err != nil {
		return DiscardPreview{}, err
	}
	snapshot.token = hex.EncodeToString(token)
	a.discardPreview = snapshot
	return DiscardPreview{Token: snapshot.token, Paths: append([]string(nil), snapshot.paths...), ItemCount: len(snapshot.ids), TargetCount: len(snapshot.paths), Bytes: total, FileCount: fileCount, FolderCount: folderCount, Targets: targets, Covered: append([]DiscardCovered(nil), covered...)}, nil
}

type DiscardDetailedResult struct {
	Results []DiscardResult `json:"results"`
	Warning string          `json:"warning"`
}

// RecycleDiscardDetailed keeps completed target results in the resolved response,
// including when audit logging fails after moves have started.
func (a *App) RecycleDiscardDetailed(token string, confirmed bool) (DiscardDetailedResult, error) {
	results, err := a.recycleDiscard(token, confirmed)
	if err != nil && results == nil {
		return DiscardDetailedResult{}, err
	}
	result := DiscardDetailedResult{Results: results}
	if err != nil {
		result.Warning = err.Error()
	}
	return result, nil
}

// RecycleDiscard is deprecated: use RecycleDiscardDetailed to receive all outcomes.
func (a *App) RecycleDiscard(token string, confirmed bool) ([]DiscardResult, error) {
	return nil, errors.New("RecycleDiscard is deprecated; use RecycleDiscardDetailed")
}

func (a *App) recycleDiscard(token string, confirmed bool) ([]DiscardResult, error) {
	if !confirmed {
		return nil, errors.New("explicit confirmation required")
	}
	a.mu.Lock()
	if a.scanning || a.deleting {
		a.mu.Unlock()
		return nil, errors.New("operation in progress")
	}
	snap := a.discardPreview
	a.discardPreview = nil
	if snap == nil || token == "" || snap.token != token {
		a.mu.Unlock()
		return nil, errors.New("preview missing or expired")
	}
	unlock, err := lockTriage(a.triageFile())
	if err != nil {
		a.mu.Unlock()
		return nil, err
	}
	defer unlock()
	decisions, err := readTriage(a.triageFile())
	if err != nil {
		a.mu.Unlock()
		return nil, err
	}
	for _, id := range snap.ids {
		idx, ok := a.index[id]
		if !ok || triageState(a.items[idx], a.roots, decisions) != "discard" || decisions[id].Fingerprint != snap.fingerprints[id] {
			a.mu.Unlock()
			return nil, errors.New("preview is stale; review again")
		}
	}
	roots := append([]string(nil), a.roots...)
	mover := a.mover
	a.deleting = true
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.deleting = false; a.mu.Unlock() }()
	results := make([]DiscardResult, 0, len(snap.paths)+len(snap.covered))
	var auditErr error
	logResult := func(owner string, r DiscardResult) {
		if err := a.appendManualAudit(oplog.Entry{Action: "recycle", ID: owner, Path: r.Path, Reason: "manual_discard", Success: r.Success, Error: r.Reason}); err != nil {
			auditErr = errors.Join(auditErr, fmt.Errorf("%s: %w", r.Path, err))
		}
	}
	handledCovered := make(map[string]bool, len(snap.covered))
	coveredOwners := make(map[string]string, len(snap.covered))
	for _, cov := range snap.covered {
		coveredOwners[cov.Path] = cov.ItemID
	}
	for _, p := range snap.paths {
		fp, err := triageFingerprint(model.Item{ID: "target", ZipPath: p}, roots)
		if err != nil || fp != snap.targetHashes[p] {
			results = append(results, DiscardResult{Path: p, Reason: "target changed since preview"})
			logResult(snap.owners[p], results[len(results)-1])
			continue
		}
		info, err := os.Lstat(p)
		if err != nil {
			results = append(results, DiscardResult{Path: p, Reason: err.Error()})
			logResult(snap.owners[p], results[len(results)-1])
			continue
		}
		kind := removal.KindFile
		if info.IsDir() {
			kind = removal.KindFolder
		}
		// The OS recycle API takes a path, not a verified file handle. An external
		// process can still replace it between this final check and the OS call.
		r := removal.Move(context.Background(), p, roots, kind, mover)
		results = append(results, DiscardResult{Path: p, Success: r.Success, Reason: r.Reason})
		var coveredHere []DiscardResult
		if r.Success {
			a.mu.Lock()
			idx := a.index[snap.owners[p]]
			a.triageDisplay = nil
			item := &a.items[idx]
			if winpath.EqualPath(item.ZipPath, p) {
				item.ZipMoved = true
			}
			if winpath.EqualPath(item.FolderPath, p) {
				item.FolderMoved = true
			}
			item.Size = remainingSize(*item)
			// このディレクトリの内側にある対象は一緒に移動している。個別には
			// 移動していないので、成功として報告しつつ項目の状態を更新する。
			for _, cov := range snap.covered {
				if handledCovered[cov.Path] || !winpath.EqualPath(cov.CoveredBy, p) {
					continue
				}
				handledCovered[cov.Path] = true
				if ci, ok := a.index[cov.ItemID]; ok {
					citem := &a.items[ci]
					if winpath.EqualPath(citem.ZipPath, cov.Path) {
						citem.ZipMoved = true
					}
					if winpath.EqualPath(citem.FolderPath, cov.Path) {
						citem.FolderMoved = true
					}
					citem.Size = remainingSize(*citem)
				}
				// 中身はもう無いので、この項目の判定は無効になる。
				delete(decisions, cov.ItemID)
				coveredHere = append(coveredHere, DiscardResult{Path: cov.Path, Success: true, Reason: "moved with " + p})
			}
			// Preserve authorization only if the remaining targets still match the
			// preview; never bless changed content after a partial move.
			safe := true
			for _, remaining := range snap.paths {
				if snap.owners[remaining] != item.ID || winpath.EqualPath(remaining, p) {
					continue
				}
				if (item.ZipMoved && winpath.EqualPath(remaining, item.ZipPath)) || (item.FolderMoved && winpath.EqualPath(remaining, item.FolderPath)) {
					continue
				}
				fp, e := triageFingerprint(model.Item{ID: "target", ZipPath: remaining}, roots)
				if e != nil || fp != snap.targetHashes[remaining] {
					safe = false
					break
				}
			}
			if safe && ((!item.ZipMoved && item.ZipPath != "") || (!item.FolderMoved && item.FolderPath != "")) {
				fp, e := triageFingerprint(*item, roots)
				if e == nil {
					decisions[item.ID] = triageDecision{State: "discard", Fingerprint: fp}
				} else {
					delete(decisions, item.ID)
				}
			} else {
				delete(decisions, item.ID)
			}
			if e := writeTriage(a.triageFile(), decisions); e != nil {
				delete(decisions, item.ID)
				r.Reason = "moved, but could not save updated decision: " + e.Error()
				results[len(results)-1].Reason = r.Reason
			}
			a.mu.Unlock()
		}
		logResult(snap.owners[p], results[len(results)-1])
		results = append(results, coveredHere...)
		for _, cr := range coveredHere {
			logResult(coveredOwners[cr.Path], cr)
		}
	}
	for _, cov := range snap.covered {
		if handledCovered[cov.Path] {
			continue
		}
		cr := DiscardResult{Path: cov.Path, Reason: "parent target was not moved; nothing to recycle"}
		results = append(results, cr)
		logResult(cov.ItemID, cr)
	}
	// 対象を移した結果、空になった親フォルダは残さない。ここが失敗しても
	// 破棄そのものは完了しているので、監査ログに残すだけにする。
	for _, pruned := range a.pruneEmptiedParents(results, roots, mover) {
		results = append(results, pruned)
		if err := a.appendManualAudit(oplog.Entry{Action: "recycle", Path: pruned.Path, Reason: "prune_empty_parent", Success: true, Error: pruned.Reason}); err != nil {
			auditErr = errors.Join(auditErr, fmt.Errorf("%s: %w", pruned.Path, err))
		}
	}
	if auditErr != nil {
		return results, fmt.Errorf("recycle completed; audit failed (do not retry without a new preview): %w", auditErr)
	}
	return results, nil
}

// pruneEmptiedParents は、移動した対象の親フォルダが空になったときに
// ごみ箱へ移す。スキャンルート自身、ほかの項目が使っているパス、
// リンクを含むフォルダは removal.Move の検証で拒否される。
func (a *App) pruneEmptiedParents(results []DiscardResult, roots []string, mover removal.Mover) []DiscardResult {
	a.mu.Lock()
	protected := make(map[string]bool, len(a.items)*3)
	for _, item := range a.items {
		for _, p := range append([]string{item.ZipPath, item.FolderPath}, item.RelatedFolders...) {
			if p != "" {
				protected[pathKey(p)] = true
			}
		}
	}
	a.mu.Unlock()

	moved := make(map[string]bool, len(results))
	candidates := make([]string, 0, len(results))
	for _, r := range results {
		if !r.Success {
			continue
		}
		moved[pathKey(r.Path)] = true
		if parent := filepath.Dir(r.Path); parent != r.Path {
			candidates = append(candidates, parent)
		}
	}
	// 深い方から試す。親を消すとさらに上が空になることがあるので、消すたびに追加する。
	sort.Slice(candidates, func(i, j int) bool { return len(candidates[i]) > len(candidates[j]) })

	added := make([]DiscardResult, 0, 1)
	tried := make(map[string]bool, len(candidates))
	for len(candidates) > 0 {
		p := candidates[0]
		candidates = candidates[1:]
		key := pathKey(p)
		if tried[key] || moved[key] || protected[key] {
			continue
		}
		tried[key] = true
		entries, err := os.ReadDir(p)
		if err != nil || len(entries) > 0 {
			continue
		}
		if r := removal.Move(context.Background(), p, roots, removal.KindFolder, mover); !r.Success {
			continue
		}
		moved[key] = true
		added = append(added, DiscardResult{Path: p, Success: true, Reason: "空になった親フォルダをごみ箱へ移動しました"})
		if parent := filepath.Dir(p); parent != p {
			candidates = append(candidates, parent)
		}
	}
	return added
}

func pathKey(p string) string { return strings.ToLower(filepath.Clean(p)) }
