package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// These receipts are optional evidence for retirement, never recovery inputs.
// A crash or failed write can leave a generation without a receipt. Do not
// manufacture one from files found during a later inventory.
const (
	generationHistoryFile = "generation-history.json"
	retiringGeneration    = ".retiring-generation"
)

type generationReceipt struct {
	Guard    string `json:"tree_sha256"`
	Stamp    string `json:"identity_sha256"`
	NoAssets bool   `json:"no_asset_paths,omitempty"`
}

type generationHistory struct {
	Current  string                       `json:"current"`
	Entries  map[string]generationReceipt `json:"entries"`
	Checksum string                       `json:"sha256"`
}

// Bind the original tree digest to this installation and to the files it
// actually created. Even replacing a file with identical bytes loses the stamp.
func generationStamp(dir, id, target string) string {
	if existingDir(dir) != nil {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) < 2 || len(entries) > 3 {
		return ""
	}
	hash := sha256.New()
	fmt.Fprintln(hash, id, target)
	names := []string{"."}
	for _, entry := range entries {
		switch entry.Name() {
		case "config.yaml", "manifest.json", generationRecipeSourceFile:
			names = append(names, entry.Name())
		default:
			return ""
		}
	}
	for _, name := range names {
		var st unix.Stat_t
		if unix.Lstat(filepath.Join(dir, name), &st) != nil || st.Ino == 0 || int(st.Uid) != os.Geteuid() ||
			st.Mode&0022 != 0 || name != "." && (st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1) {
			return ""
		}
		fmt.Fprintln(hash, name, st.Dev, st.Ino, st.Mode, st.Uid, st.Gid, st.Size, st.Ctim, st.Mtim)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func (h generationHistory) encode(owner service.InstanceRecord, name string) []byte {
	// A checksum detects accidental edits to this private file, including a
	// copy from a different installation. The receipts still need checking.
	h.Checksum = ""
	payload, _ := json.Marshal([]any{owner, name, h})
	h.Checksum = digest(payload)
	raw, _ := json.Marshal(h)
	return raw
}

func (a *App) readGenerationHistory(base string, owner service.InstanceRecord) (generationHistory, []byte, error) {
	path := filepath.Join(base, generationHistoryFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return generationHistory{Entries: make(map[string]generationReceipt)}, nil, nil
	}
	if err != nil || info.Mode() != 0600 {
		return generationHistory{}, nil, generationChanged()
	}
	stat := info.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != os.Geteuid() || stat.Nlink != 1 {
		return generationHistory{}, nil, generationChanged()
	}
	raw, err := store.ReadObserved(path, info, store.MaxReadSize)
	var saved generationHistory
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Entries[saved.Current].Stamp == "" || !bytes.Equal(raw, saved.encode(owner, a.Name)) {
		return generationHistory{}, nil, generationChanged()
	}
	for target, receipt := range saved.Entries {
		if !generationName.MatchString(target) || len(receipt.Guard) != 64 || len(receipt.Stamp) != 64 {
			return generationHistory{}, nil, generationChanged()
		}
	}
	return saved, raw, nil
}

func (a *App) generationSettled(base string, current generationFiles) bool {
	if pending, err := a.hasRecoveryJournal(); err != nil || pending {
		return false
	}
	pointer, err := os.Readlink(filepath.Join(base, "current"))
	if err != nil || pointer != current.target {
		return false
	}
	info, err := os.Lstat(filepath.Join(base, pointer))
	return err == nil && info.IsDir() && os.SameFile(info, current.info)
}

// Called under the instance lock, only after the outermost successful commit.
// The replaced pointer is the predecessor. Directory order and timestamps
// never establish which generation succeeded or authorize a deletion.
func (a *App) retainGenerations(previous string, current generationFiles) {
	base := filepath.Join(a.Home, "installation")
	root := filepath.Join(base, "generations")
	if current.Stamp == "" || !generationName.MatchString(current.target) ||
		existingDir(base) != nil || existingDir(root) != nil ||
		a.systemService() != nil && trustedRootAncestors(root) != nil || !a.generationSettled(base, current) {
		return
	}
	owner, err := service.ReadInstance(base)
	if err != nil || owner.Backend != a.backendName() ||
		generationStamp(filepath.Join(base, current.target), owner.ID, current.target) != current.Stamp {
		return
	}
	history, raw, err := a.readGenerationHistory(base, owner)
	if err != nil {
		return
	}
	references, err := a.library().LocalSourcePaths()
	if err != nil {
		return
	}
	// A missing receipt, interrupted commit or external pointer switch can
	// make the last known success differ from the replaced generation.
	history.Entries[current.target] = current.generationReceipt
	if previous != "" && history.Current == previous && len(history.Entries) > 2 {
		a.pruneHistory(base, owner, current, history, raw, references)
	}
	history.Current = current.target
	if a.generationSettled(base, current) {
		_ = store.ReplaceWithLimit(filepath.Join(base, generationHistoryFile), history.encode(owner, a.Name), raw, 0600, store.MaxReadSize)
	}
}

func (a *App) pruneHistory(base string, owner service.InstanceRecord, current generationFiles, history generationHistory, raw []byte, references []string) {
	previous := history.Current
	unchanged := func(target string) bool {
		return generationStamp(filepath.Join(base, target), owner.ID, target) == history.Entries[target].Stamp
	}
	if !unchanged(previous) {
		return
	}
	// Check paths by identity, including aliases. Also keep an ambiguous
	// direct mention in either config, even outside known native options.
	_, _, live := a.paths()
	var configs [2][]byte
	for i, target := range []string{current.target, previous} {
		cfg, err := store.Read(filepath.Join(base, target, "config.yaml"))
		if err != nil {
			return
		}
		configs[i] = cfg
		if history.Entries[target].NoAssets {
			continue
		}
		_, assets, err := mihomo.ValidationConfig(cfg, live)
		if err != nil {
			return
		}
		references = append(references, assets...)
	}
	// A path like link/../source still requires link's directory to exist.
	// Check each such directory before the kernel follows the parent step.
	for _, path := range references {
		if strings.Contains(path, "/..") {
			for i := range path {
				if strings.HasPrefix(path[i:], "/../") || path[i:] == "/.." {
					references = append(references, path[:i])
				}
			}
		}
	}
	canDetach := func() bool {
		data, err := store.Read(filepath.Join(base, generationHistoryFile))
		if err != nil || !bytes.Equal(data, raw) {
			return false
		}
		actual, err := service.ReadInstance(base)
		return err == nil && actual == owner && a.generationSettled(base, current) &&
			unchanged(current.target) && unchanged(previous)
	}
	for target, receipt := range history.Entries {
		name := []byte(filepath.Base(target))
		if target == current.target || target == previous || bytes.Contains(configs[0], name) || bytes.Contains(configs[1], name) {
			continue
		}
		removed, err := a.retireGeneration(owner, target, receipt, references, canDetach)
		if err != nil {
			return // Do not repeatedly hash a backlog on an unsupported filesystem.
		}
		if removed {
			delete(history.Entries, target)
		}
	}
}

// A busy or unverified candidate is skipped individually. Errors affecting
// the whole pass stop further work without reaching the committed operation.
func (a *App) retireGeneration(owner service.InstanceRecord, target string, receipt generationReceipt, references []string, canDetach func() bool) (bool, error) {
	dir := filepath.Join(a.Home, "installation", target)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil || !info.IsDir() || generationStamp(dir, owner.ID, target) != receipt.Stamp {
		return false, nil
	}
	// Work from the inspected handle through the last unlink, even across
	// the rename. A leftover slot is never adopted by another invocation.
	retired := filepath.Join(a.Home, retiringGeneration)
	if _, err := os.Lstat(retired); !errors.Is(err, os.ErrNotExist) {
		return false, generationChanged()
	}
	root, err := openTreeRoot(dir, removalIdentity(info))
	if err != nil {
		return false, nil
	}
	defer root.Close()
	observed := make(map[string]os.FileInfo)
	tree, err := inspectTree(root, "", observed)
	if err != nil || generationTreeDigest(tree) != receipt.Guard {
		return false, nil
	}
	source, pinned := tree[generationRecipeSourceFile]
	m, ok := a.generationManifest(dir, owner, pinned, strings.TrimPrefix(tree["manifest.json"], "file:"))
	if !ok || m.Build == nil || tree["config.yaml"] != "file:"+m.SHA || pinned && source != "file:"+m.Build.Recipe.Revision {
		return false, nil
	}
	for _, path := range references {
		file, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, before := range observed {
			if os.SameFile(before, file) {
				return false, nil
			}
		}
	}
	for name, before := range observed {
		if name == "." {
			continue
		}
		f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return false, nil
		}
		defer f.Close()
		if file, err := f.Stat(); err != nil || !os.SameFile(before, file) {
			return false, nil
		}
		if err := holdUnusedFile(f); err != nil {
			if errors.Is(err, unix.EAGAIN) {
				return false, nil // Only this generation is busy.
			}
			return false, err
		}
	}
	if !canDetach() || generationStamp(dir, owner.ID, target) != receipt.Stamp {
		return false, generationChanged()
	}
	// Never leave a partially unlinked generation in the installation. An
	// interruption after detach preserves the private slot for inspection.
	if err := detachGeneration(dir, retired); err != nil {
		return false, err
	}
	if err := errors.Join(store.SyncDir(filepath.Dir(dir)), store.SyncDir(a.Home)); err != nil {
		return false, err
	}
	err = removeObservedFiles(root, retired, observed)
	return err == nil, err
}
