package profile

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nelvko/lazyclash/internal/store"
)

const (
	sourceCandidateFile    = ".source-candidate.yaml"
	sourceCandidateReceipt = ".source-candidate.json"
	sourceCandidateVersion = 1
	sourceCandidateMode    = 0600
)

var sourceCandidateProcess = candidateNonce()

type candidateIdentity struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}

type sourceReceipt struct {
	Version  int               `json:"version"`
	Process  string            `json:"process"`
	Token    string            `json:"token"`
	Revision string            `json:"revision"`
	Size     int               `json:"size"`
	Identity candidateIdentity `json:"identity,omitzero"`
	Complete bool              `json:"complete,omitempty"`
}

func candidateNonce() string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

func candidateIdentityOf(info os.FileInfo) (candidateIdentity, error) {
	if !info.Mode().IsRegular() || info.Mode().Perm() != sourceCandidateMode {
		return candidateIdentity{}, documentConflict()
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Ino == 0 || stat.Nlink != 1 {
		return candidateIdentity{}, documentConflict()
	}
	return candidateIdentity{Device: uint64(stat.Dev), Inode: uint64(stat.Ino)}, nil
}

func (r Repository) candidatePaths(id string) (yaml, receipt string, err error) {
	key := documentKey{id, sourceDocument}
	if !key.valid() {
		return "", "", documentConflict()
	}
	dirs, source := r.documentPaths(key)
	if err := checkManagedDir(dirs...); err != nil {
		return "", "", err
	}
	dir := filepath.Dir(source)
	return filepath.Join(dir, sourceCandidateFile), filepath.Join(dir, sourceCandidateReceipt), nil
}

func readCandidateFile(path string, limit int) ([]byte, candidateIdentity, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, candidateIdentity{}, nil
	}
	if err != nil {
		return nil, candidateIdentity{}, err
	}
	id, err := candidateIdentityOf(info)
	if err != nil || info.Size() > int64(limit) {
		return nil, candidateIdentity{}, documentConflict()
	}
	file, err := store.Read(path)
	return file, id, err
}

func readSourceReceipt(path string) (sourceReceipt, []byte, error) {
	var receipt sourceReceipt
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return receipt, nil, nil
	}
	if err != nil {
		return receipt, nil, err
	}
	// A crash just after Store.Replace links a new receipt may leave an
	// extra link to its tiny metadata temporary. It contains no YAML.
	if !info.Mode().IsRegular() || info.Mode().Perm() != sourceCandidateMode || info.Size() > 1024 {
		return receipt, nil, documentConflict()
	}
	raw, err := store.Read(path)
	if err != nil {
		return receipt, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	validNonce := func(s string) bool {
		return len(s) == 32 && idPattern.MatchString(s[:16]) && idPattern.MatchString(s[16:])
	}
	if dec.Decode(&receipt) != nil || dec.Decode(new(any)) != io.EOF || receipt.Version != sourceCandidateVersion ||
		!validNonce(receipt.Process) || !validNonce(receipt.Token) || !revisionPattern.MatchString(receipt.Revision) ||
		receipt.Size <= 0 || receipt.Size > MaxDocumentSize || receipt.Complete && receipt.Identity.Inode == 0 ||
		receipt.Identity.Inode == 0 && receipt.Identity.Device != 0 {
		return sourceReceipt{}, nil, documentConflict()
	}
	return receipt, raw, nil
}

// StageSource returns the downloaded revision and a cleanup function. When the
// accepted revision is unchanged, no private copy is needed. Save still checks
// the accepted file against the index and compares it with the downloaded bytes.
func (r Repository) StageSource(id, acceptedRevision string, raw []byte) (string, func(), error) {
	if len(raw) == 0 || len(raw) > MaxDocumentSize {
		return "", nil, documentTooLarge()
	}
	path, sidecar, err := r.candidatePaths(id)
	if err != nil {
		return "", nil, err
	}
	if err := r.recoverSourceCandidate(id); err != nil {
		return "", nil, err
	}
	// Recovery leaves live reservations alone, including a receipt created
	// just before the YAML file. Neither path may be in use on either branch.
	for _, name := range []string{path, sidecar} {
		if _, err := os.Lstat(name); err == nil {
			return "", nil, documentConflict()
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", nil, err
		}
	}
	revision := Hash(raw)
	if revision == acceptedRevision {
		return revision, func() {}, nil
	}
	stage := sourceReceipt{
		Version: sourceCandidateVersion, Process: sourceCandidateProcess, Token: candidateNonce(),
		Revision: revision, Size: len(raw),
	}
	cleanup, err := r.writeSourceCandidate(id, path, sidecar, stage, raw)
	return revision, cleanup, err
}

// Record the identity of an exclusively reserved file before copying any
// downloaded bytes so a crash cannot leave an untracked temporary with YAML.
func (r Repository) writeSourceCandidate(id, path, sidecar string, stage sourceReceipt, raw []byte) (cleanup func(), err error) {
	var published []byte
	publish := func() error {
		next, err := json.Marshal(stage)
		if err != nil {
			return err
		}
		if err := store.Replace(sidecar, next, published, sourceCandidateMode); err != nil {
			return err
		}
		published = next
		return nil
	}
	retire := func() { _ = r.eraseSourceCandidate(id, stage.Token) }
	if err := publish(); err != nil {
		retire()
		return nil, err
	}
	defer func() {
		if err != nil {
			retire()
		}
	}()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, sourceCandidateMode)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if stage.Identity, err = candidateIdentityOf(info); err != nil {
		return nil, err
	}
	if err := publish(); err != nil {
		return nil, err
	}
	if _, err := f.Write(raw); err != nil {
		return nil, err
	}
	if err := f.Sync(); err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	candidate, identity, err := readCandidateFile(path, MaxDocumentSize)
	if err != nil || identity != stage.Identity || !bytes.Equal(raw, candidate) {
		return nil, errors.Join(err, documentConflict())
	}
	stage.Complete = true
	if err := publish(); err != nil {
		return nil, err
	}
	return retire, nil
}

func (r Repository) recoverSourceCandidate(id string) error {
	return r.eraseSourceCandidate(id, "")
}

// A token identifies normal owner-initiated cleanup. Without one, this is
// crash recovery: never interfere with an in-process candidate during an
// internal Load. Both branches verify the receipt and candidate ownership.
func (r Repository) eraseSourceCandidate(id, token string) error {
	path, sidecar, err := r.candidatePaths(id)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	receipt, metadata, err := readSourceReceipt(sidecar)
	if err != nil || metadata == nil {
		return err
	}
	if (token == "" && receipt.Process == sourceCandidateProcess) || (token != "" && token != receipt.Token) {
		return nil
	}
	raw, identity, err := readCandidateFile(path, MaxDocumentSize)
	if err != nil {
		return err
	}
	if raw != nil {
		switch {
		case receipt.Identity.Inode == 0:
			// Interrupted after exclusive reservation but before any bytes
			// were written or the file identity could be recorded.
			if len(raw) != 0 {
				return documentConflict()
			}
		case receipt.Identity != identity || len(raw) > receipt.Size:
			return documentConflict()
		case receipt.Complete && (len(raw) != receipt.Size || Hash(raw) != receipt.Revision):
			return documentConflict()
		}
		if err := store.Remove(path, raw); err != nil {
			return err
		}
	}
	return store.Remove(sidecar, metadata)
}
