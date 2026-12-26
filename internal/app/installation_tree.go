package app

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
)

// installationTree identifies the exact files produced before publishing an
// install. Recovery preserves the whole tree when later user changes appear.
func installationTree(base string) (map[string]string, error) {
	return installationTreeWithSocket(base, nil)
}

func installationTreeWithSocket(base string, staleSocket fs.FileInfo) (map[string]string, error) {
	root, err := openTreeRoot(base, "")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return inspectTree(root, removalIdentity(staleSocket), nil)
}

// OpenRoot follows a symlink in its argument. Check the actual handle and
// the named directory before walking any contents.
func openTreeRoot(dir, expected string) (*os.Root, error) {
	named, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !named.IsDir() || expected != "" && removalIdentity(named) != expected {
		return nil, generationChanged()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(info, named) {
		root.Close()
		return nil, errors.Join(err, generationChanged())
	}
	return root, nil
}

func inspectTree(root *os.Root, socket string, observed map[string]fs.FileInfo) (map[string]string, error) {
	tree := make(map[string]string)
	err := fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := root.Lstat(rel)
		if err != nil {
			return err
		}
		if entry.Type() != info.Mode().Type() {
			return generationChanged()
		}
		if observed != nil {
			observed[rel] = info
		}
		switch {
		case info.IsDir():
			tree[rel] = "directory"
		case info.Mode()&os.ModeSymlink != 0:
			if rel != "current" {
				return diag.New("diagnostic.installation.unexpectedSymlink", "installation contains an unexpected symbolic link")
			}
			target, err := root.Readlink(rel)
			if err != nil {
				return err
			}
			if !generationName.MatchString(target) {
				return diag.New("diagnostic.installation.currentTarget", "installation current target is invalid")
			}
			tree[rel] = "symlink:" + target
		case info.Mode().IsRegular():
			if info.Size() > 256<<20 {
				return diag.New("diagnostic.installation.fileSize", "installation file exceeds size limit")
			}
			f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			defer f.Close()
			if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
				return errors.Join(err, generationChanged())
			}
			hash, err := hashContents(io.LimitReader(f, info.Size()+1))
			if err != nil {
				return err
			}
			if after, err := f.Stat(); err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
				return errors.Join(err, generationChanged())
			}
			tree[rel] = "file:" + hash
		case socket != "" && rel == filepath.Join("runtime", mihomo.ControlSocketName) && info.Mode()&os.ModeSocket != 0:
			if removalIdentity(info) != socket {
				return diag.New("diagnostic.settings.socketOccupied", "the Unix socket path already exists and does not belong to this listener")
			}
			tree[rel] = "control socket"
		default:
			return diag.New("diagnostic.installation.regularFiles", "installation contains a non-regular file")
		}
		return nil
	})
	return tree, err
}

func generationRecipeSourceInTree(tree map[string]string, dir, prefix string, m manifest, retainOrphan bool) bool {
	file := filepath.Join(prefix, generationRecipeSourceFile)
	if err := readGenerationRecipeSource(dir, &m, false); err != nil {
		return false
	}
	if m.Build == nil || m.Build.Recipe == nil {
		// Only rollback guards may retain an orphan pin without trusting it.
		// Uninstall cannot prove it owns a file without a manifest digest.
		return tree[file] == "" || (retainOrphan && m.Build == nil && profile.ValidID(m.Applied))
	}
	return tree[file] == "file:"+m.Build.Recipe.Revision
}

// Read and remove through the same directory handle. Verify every entry
// before the first unlink, then reject replacements during child-first cleanup.
func removeVerifiedFiles(dir, identity, socket string, verify func(map[string]string) error) error {
	root, err := openTreeRoot(dir, identity)
	if err != nil {
		return err
	}
	defer root.Close()
	observed := make(map[string]fs.FileInfo)
	tree, err := inspectTree(root, socket, observed)
	if err != nil {
		return err
	}
	if err := verify(tree); err != nil {
		return err
	}
	return removeObservedFiles(root, dir, observed)
}

func removeObservedFiles(root *os.Root, dir string, observed map[string]fs.FileInfo) error {
	checkRoot := func() error {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !os.SameFile(info, observed["."]) {
			return errors.Join(err, removalFilesChanged())
		}
		return nil
	}
	if err := checkRoot(); err != nil {
		return err
	}
	for _, name := range slices.Backward(slices.Sorted(maps.Keys(observed))) {
		if name == "." {
			continue
		}
		before := observed[name]
		now, err := root.Lstat(name)
		if err != nil || !os.SameFile(before, now) || before.Mode() != now.Mode() ||
			!now.IsDir() && (before.Size() != now.Size() || !before.ModTime().Equal(now.ModTime())) {
			return errors.Join(err, removalFilesChanged())
		}
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	if err := checkRoot(); err != nil {
		return err
	}
	// Never unlink a symlink if the final name changes after the check.
	return syscall.Rmdir(dir)
}
