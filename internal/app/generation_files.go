package app

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

type generationFiles struct {
	target, manifestSHA string
	info                fs.FileInfo
	generationReceipt
}

func (a *App) createGeneration(base string, m manifest, config []byte) (generationFiles, error) {
	target := "generations/g-" + randomID()
	dir := filepath.Join(base, target)
	if err := store.Dir(filepath.Join(base, "generations")); err != nil {
		return generationFiles{}, err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return generationFiles{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return generationFiles{}, err
	}
	// Remove only files we successfully created. A failed sync can leave
	// a file of uncertain ownership, which must not be swept up recursively.
	files := map[string][]byte{}
	complete := false
	defer func() {
		if complete {
			return
		}
		if now, err := os.Lstat(dir); err != nil || !os.SameFile(now, info) {
			return
		}
		for name, content := range files {
			_ = store.Remove(filepath.Join(dir, name), content)
		}
		_ = os.Remove(dir)
	}()
	write := func(name string, content []byte) error {
		if err := store.Replace(filepath.Join(dir, name), content, nil, 0600); err != nil {
			return err
		}
		files[name] = content
		return nil
	}
	m.SHA = digest(config)
	required, err := m.expectsRecipeSource()
	if err != nil {
		return generationFiles{}, err
	}
	if required {
		if !m.Build.Recipe.validSource() {
			return generationFiles{}, missingPinnedRecipe()
		}
		if err := write(generationRecipeSourceFile, []byte(m.Build.Recipe.Source)); err != nil {
			return generationFiles{}, err
		}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return generationFiles{}, err
	}
	if len(raw) > store.MaxReadSize {
		return generationFiles{}, diag.New("diagnostic.installation.buildRecordSize", "configuration build record exceeds the managed file size limit")
	}
	if err := write("config.yaml", config); err != nil {
		return generationFiles{}, err
	}
	if err := write("manifest.json", raw); err != nil {
		return generationFiles{}, err
	}
	for _, path := range []string{base, filepath.Join(base, "generations"), dir} {
		if err := a.systemDirectory(path); err != nil {
			return generationFiles{}, err
		}
	}
	if err := a.systemFile(filepath.Join(dir, "config.yaml"), 0640); err != nil {
		return generationFiles{}, err
	}
	// Persist the new directory entry before a journal/current pointer can
	// depend on it. Syncing the generation itself does not sync its parent.
	if err := store.SyncDir(filepath.Join(base, "generations")); err != nil {
		return generationFiles{}, err
	}
	complete = true
	sum := digest(raw)
	tree := map[string]string{".": "directory", "config.yaml": "file:" + m.SHA, "manifest.json": "file:" + sum}
	if required {
		tree[generationRecipeSourceFile] = "file:" + m.Build.Recipe.Revision
	}
	result := generationFiles{target: target, manifestSHA: sum, info: info}
	result.Guard = generationTreeDigest(tree)
	if m.Build != nil {
		result.Stamp = generationStamp(dir, m.ID, target)
	}
	return result, nil
}

// generationGuard protects both settings metadata and bytes. Recovery checks
// both generations before moving the pointer, preserving any later user edits.
func (a *App) generationGuard(target string) (string, error) {
	if !generationName.MatchString(target) {
		return "", diag.New("diagnostic.settings.generationInvalid", "invalid configuration generation")
	}
	dir := filepath.Join(a.Home, "installation", target)
	if err := existingDir(dir); err != nil {
		return "", err
	}
	raw, err := store.Read(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return "", err
	}
	config, err := store.Read(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return "", err
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Service != a.Name || digest(config) != m.SHA {
		return "", diag.New("diagnostic.settings.generationChanged", "configuration generation changed; preserving files for manual inspection")
	}
	return guardGenerationTree(dir, m, digest(raw))
}

// The caller has verified the configuration against m.SHA. Sample the
// directory again to catch replacements while reading or reviewing settings.
func guardGenerationTree(dir string, m manifest, manifestSHA string) (string, error) {
	tree, err := installationTree(dir)
	if err != nil {
		return "", err
	}
	if tree["manifest.json"] != "file:"+manifestSHA || tree["config.yaml"] != "file:"+m.SHA || !generationRecipeSourceInTree(tree, dir, "", m, true) {
		return "", diag.New("diagnostic.settings.generationCheckChanged", "configuration changed while checking its generation; review again")
	}
	return generationTreeDigest(tree), nil
}

func generationTreeDigest(tree map[string]string) string {
	identity, _ := json.Marshal(tree)
	return digest(identity)
}
