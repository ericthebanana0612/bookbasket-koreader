package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type ManagedBook struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	CleanName string `json:"clean_name"`
}
type ManagedLibrary struct {
	Directory string        `json:"directory"`
	Books     []ManagedBook `json:"books"`
}
type LibraryCopy struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	SHA256      string `json:"sha256"`
	Warning     string `json:"warning,omitempty"`
}
type LibraryMoveRequest struct {
	Name      string `json:"name"`
	Directory string `json:"directory"`
	NewName   string `json:"new_name,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

// Existing directories only; no traversal through symlinks or KOReader's app
// tree. The device's configured HOME may be the root of /mnt/us.
func existingLibraryDirectory(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("choose an absolute folder path")
	}
	dir = filepath.Clean(dir)
	root := "/mnt/us"
	if dir != root && !strings.HasPrefix(dir, root+"/") {
		return "", fmt.Errorf("choose a folder on Kindle user storage")
	}
	if dir == root+"/koreader" || strings.HasPrefix(dir, root+"/koreader/") {
		return "", fmt.Errorf("cannot move books into KOReader's installation")
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return "", err
	}
	current := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("folder contains a non-directory or symlink")
		}
	}
	return dir, nil
}
func safeLibraryName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name &&
		!strings.ContainsAny(name, "/\\\x00\r\n") && supportedBookName(name)
}

func listManagedLibrary() (ManagedLibrary, error) {
	s, err := loadSettings()
	if err != nil {
		return ManagedLibrary{}, err
	}
	dir, err := safeDownloadsDirectory(s.DownloadDirectory)
	if err != nil {
		return ManagedLibrary{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ManagedLibrary{}, err
	}
	history := filenameHistory()
	result := ManagedLibrary{Directory: dir, Books: []ManagedBook{}}
	for _, item := range entries {
		if !item.Type().IsRegular() || !safeLibraryName(item.Name()) {
			continue
		}
		path := filepath.Join(dir, item.Name())
		result.Books = append(result.Books, ManagedBook{Name: item.Name(), Path: path, CleanName: suggestBookFilename(path, history)})
	}
	return result, nil
}

func libraryDestination(input io.Reader) (map[string]string, error) {
	var req struct {
		Directory string `json:"directory"`
	}
	if err := decodeRequest(input, &req); err != nil {
		return nil, err
	}
	dir, err := existingLibraryDirectory(req.Directory)
	if err != nil {
		return nil, err
	}
	return map[string]string{"directory": dir}, nil
}
func libraryPaths(req LibraryMoveRequest) (string, string, error) {
	if !safeLibraryName(req.Name) {
		return "", "", fmt.Errorf("invalid book filename")
	}
	name := req.NewName
	if name == "" {
		name = req.Name
	}
	if !safeLibraryName(name) || !strings.EqualFold(filepath.Ext(req.Name), filepath.Ext(name)) {
		return "", "", fmt.Errorf("invalid destination filename")
	}
	s, err := loadSettings()
	if err != nil {
		return "", "", err
	}
	dir, err := safeDownloadsDirectory(s.DownloadDirectory)
	if err != nil {
		return "", "", err
	}
	dest, err := existingLibraryDirectory(req.Directory)
	if err != nil {
		return "", "", err
	}
	src := filepath.Join(dir, req.Name)
	dst := filepath.Join(dest, name)
	if src == dst {
		return "", "", fmt.Errorf("book is already in that location")
	}
	// Never allow case-only rename on the Kindle FAT filesystem.
	if strings.EqualFold(src, dst) {
		return "", "", fmt.Errorf("case-only rename is not supported")
	}
	return src, dst, nil
}
func regularBook(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	return info, nil
}

// Stage a complete copy; O_EXCL forbids replacing an existing file, even if
// its contents are identical. The source stays intact until a separate commit.
func verifiedLibraryCopy(ctx context.Context, src, dst string) (LibraryCopy, error) {
	result := LibraryCopy{Source: src, Destination: dst}
	info, err := regularBook(src)
	if err != nil {
		return result, err
	}
	if hasLocalSidecar(dst) {
		return result, fmt.Errorf("destination has existing reading metadata")
	}
	in, err := os.Open(src)
	if err != nil {
		return result, err
	}
	defer in.Close()
	opened, err := in.Stat()
	if err != nil {
		return result, err
	}
	if !os.SameFile(info, opened) {
		return result, fmt.Errorf("source changed")
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return result, fmt.Errorf("destination unavailable: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(dst)
		}
	}()
	progress := &progressWriter{phase: "Copying book", total: info.Size()}
	count, err := io.Copy(io.MultiWriter(out, progress), contextReader{ctx, in})
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return result, err
	}
	if count != info.Size() {
		return result, fmt.Errorf("copy size mismatch")
	}
	publishProgress(JobProgress{Phase: "Verifying copied bytes"})
	from, err := fileHash(ctx, src)
	if err != nil {
		return result, err
	}
	to, err := fileHash(ctx, dst)
	if err != nil {
		return result, err
	}
	if from != to {
		return result, fmt.Errorf("copy verification failed")
	}
	if err := os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.SHA256 = hex.EncodeToString(from[:])
	keep = true
	return result, nil
}

func updateLibraryHistory(src, dst string, deleted bool) error {
	entries, err := readHistory()
	if err != nil {
		return err
	}
	changed := false
	for i := range entries {
		if filepath.Clean(entries[i].Path) != src {
			continue
		}
		changed = true
		if deleted {
			entries[i].Path = ""
			entries[i].Status = "deleted"
			entries[i].Error = "Removed from device"
		} else {
			entries[i].Path = dst
		}
	}
	if changed {
		return saveFeatureJSON("history.json", entries)
	}
	return nil
}

// Only commit a move if both ordinary files still match the exact digest
// returned by the copy phase. If validation fails, neither copy is removed.
func commitLibraryCopy(ctx context.Context, src, dst, digest string) (LibraryCopy, error) {
	result := LibraryCopy{Source: src, Destination: dst, SHA256: digest}
	expected, err := hex.DecodeString(digest)
	if err != nil || len(expected) != 32 {
		return result, fmt.Errorf("invalid verification digest")
	}
	if src == dst || strings.EqualFold(src, dst) {
		return result, fmt.Errorf("source and destination are identical")
	}
	a, err := regularBook(src)
	if err != nil {
		return result, err
	}
	b, err := regularBook(dst)
	if err != nil {
		return result, err
	}
	if os.SameFile(a, b) || a.Size() != b.Size() {
		return result, fmt.Errorf("book copies are not distinct matching files")
	}
	publishProgress(JobProgress{Phase: "Confirming both book copies"})
	from, err := fileHash(ctx, src)
	if err != nil {
		return result, err
	}
	to, err := fileHash(ctx, dst)
	if err != nil {
		return result, err
	}
	if from != to || hex.EncodeToString(from[:]) != strings.ToLower(digest) {
		return result, fmt.Errorf("book changed since copy; both files retained")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	newest, err := regularBook(src)
	if err != nil || !os.SameFile(a, newest) || a.Size() != newest.Size() || a.ModTime() != newest.ModTime() {
		return result, fmt.Errorf("source changed; both files retained")
	}
	target, err := regularBook(dst)
	if err != nil || !os.SameFile(b, target) || b.Size() != target.Size() || b.ModTime() != target.ModTime() {
		return result, fmt.Errorf("destination changed; both files retained")
	}
	if err := os.Remove(src); err != nil {
		return result, fmt.Errorf("could not remove original; verified copy retained: %w", err)
	}
	if err := updateLibraryHistory(src, dst, false); err != nil {
		result.Warning = "Book moved, but transfer history could not be updated: " + err.Error()
	}
	return result, nil
}
func libraryCopy(input io.Reader, commit bool) (LibraryCopy, error) {
	var req LibraryMoveRequest
	if err := decodeRequest(input, &req); err != nil {
		return LibraryCopy{}, err
	}
	src, dst, err := libraryPaths(req)
	if err != nil {
		return LibraryCopy{}, err
	}
	s, err := loadSettings()
	if err != nil {
		return LibraryCopy{}, err
	}
	ctx, cancel := jobContext(s.DownloadTimeout)
	defer cancel()
	if commit {
		return commitLibraryCopy(ctx, src, dst, req.SHA256)
	}
	if req.SHA256 != "" {
		return LibraryCopy{}, fmt.Errorf("unexpected digest")
	}
	return verifiedLibraryCopy(ctx, src, dst)
}
func recordLibraryDeletion(input io.Reader) (map[string]bool, error) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeRequest(input, &req); err != nil {
		return nil, err
	}
	if !safeLibraryName(req.Name) {
		return nil, fmt.Errorf("invalid book filename")
	}
	s, err := loadSettings()
	if err != nil {
		return nil, err
	}
	dir, err := safeDownloadsDirectory(s.DownloadDirectory)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, req.Name)
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return nil, fmt.Errorf("book still exists or cannot be verified")
	}
	if err := updateLibraryHistory(path, "", true); err != nil {
		return nil, err
	}
	return map[string]bool{"recorded": true}, nil
}
