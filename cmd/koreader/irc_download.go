package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type DownloadResult struct {
	Title    string `json:"title"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Existing bool   `json:"existing"`
	Warning  string `json:"warning,omitempty"`
}

type HistoryRecord struct {
	At     time.Time `json:"at"`
	Title  string    `json:"title"`
	Author string    `json:"author"`
	Key    string    `json:"key"`
	Path   string    `json:"path,omitempty"`
	Status string    `json:"status"`
	Error  string    `json:"error,omitempty"`
}

func historyPath() string { return filepath.Join(dataDirectory(), "history.json") }

func readHistory() ([]HistoryRecord, error) {
	entries := []HistoryRecord{}
	b, err := os.ReadFile(historyPath())
	if os.IsNotExist(err) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, err
	}
	if entries == nil {
		entries = []HistoryRecord{}
	}
	return entries, nil
}

func writeHistory(record HistoryRecord) error {
	entries, err := readHistory()
	if err != nil {
		return err
	}
	entries = append(entries, record)
	if len(entries) > 1000 {
		entries = entries[len(entries)-1000:]
	}
	f, err := os.CreateTemp(dataDirectory(), ".history-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := json.NewEncoder(f).Encode(entries); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), historyPath())
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// Support raw EPUBs and ordinary ZIP wrappers containing exactly one EPUB.
// Other wrapper formats are intentionally not extracted by the Kindle backend yet.
func unwrapEPUB(ctx context.Context, path, filename, stage string) (string, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".epub":
		return path, nil
	case ".zip":
		z, err := zip.OpenReader(path)
		if err != nil {
			return "", err
		}
		defer z.Close()
		var book *zip.File
		for _, f := range z.File {
			if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Ext(f.Name), ".epub") {
				continue
			}
			if book != nil {
				return "", fmt.Errorf("archive contains multiple EPUBs")
			}
			book = f
		}
		if book == nil || book.UncompressedSize64 > maxBook {
			return "", fmt.Errorf("no suitable EPUB in archive")
		}
		r, err := book.Open()
		if err != nil {
			return "", err
		}
		defer r.Close()
		f, err := os.CreateTemp(stage, "epub-*")
		if err != nil {
			return "", err
		}
		defer f.Close()
		n, err := io.Copy(f, io.LimitReader(contextReader{ctx, r}, maxBook+1))
		if err != nil {
			return "", err
		}
		if n > maxBook || uint64(n) != book.UncompressedSize64 {
			return "", fmt.Errorf("invalid EPUB size")
		}
		if err := f.Close(); err != nil {
			return "", err
		}
		return f.Name(), nil
	default:
		return "", fmt.Errorf("unsupported EPUB wrapper: %s", filepath.Ext(filename))
	}
}

// Check the expected EPUB ZIP structure and entry CRCs with an upper bound on
// decompressed bytes. No archive paths are written to disk.
func validateEPUB(ctx context.Context, path string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("invalid EPUB ZIP: %w", err)
	}
	defer z.Close()
	if len(z.File) > 10000 {
		return fmt.Errorf("EPUB has too many entries")
	}
	const maxExpanded uint64 = 192 * 1024 * 1024
	var total uint64
	mime, container := false, false
	for _, entry := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.UncompressedSize64 > maxExpanded-total {
			return fmt.Errorf("oversized EPUB contents")
		}
		total += entry.UncompressedSize64
		r, err := entry.Open()
		if err != nil {
			return err
		}
		if entry.Name == "mimetype" {
			content, e := io.ReadAll(io.LimitReader(contextReader{ctx, r}, 1025))
			if e != nil {
				r.Close()
				return e
			}
			mime = string(content) == "application/epub+zip"
			if !mime {
				r.Close()
				return fmt.Errorf("invalid EPUB mimetype")
			}
		} else {
			n, e := io.Copy(io.Discard, io.LimitReader(contextReader{ctx, r}, int64(entry.UncompressedSize64)+1))
			if e != nil {
				r.Close()
				return e
			}
			if uint64(n) != entry.UncompressedSize64 {
				r.Close()
				return fmt.Errorf("EPUB entry size mismatch")
			}
			if entry.Name == "META-INF/container.xml" && n > 0 {
				container = true
			}
		}
		if err := r.Close(); err != nil {
			return err
		}
	}
	if !mime || !container {
		return fmt.Errorf("missing EPUB structure")
	}
	return nil
}

func filenameForBook(book Book) string {
	return filenameForBookWithCleanup(book, true)
}
func filenameForBookWithCleanup(book Book, cleanup bool) string {
	return filenameForBookOrder(book, cleanup, true)
}
func filenameForBookOrder(book Book, cleanup, titleFirst bool) string {
	name := strings.TrimSpace(book.Title)
	if strings.TrimSpace(book.Author) != "" {
		if name == "" {
			name = strings.TrimSpace(book.Author)
		} else if titleFirst {
			name = name + " - " + strings.TrimSpace(book.Author)
		} else {
			name = strings.TrimSpace(book.Author) + " - " + name
		}
	}
	if cleanup {
		name = cleanBookStem(name)
	}
	var out strings.Builder
	for _, r := range name {
		if r < 32 || r == 127 || strings.ContainsRune("/\\:*?\"<>|", r) {
			r = '_'
		}
		if out.Len()+len(string(r)) > 150 {
			break
		}
		out.WriteRune(r)
	}
	cleaned := strings.Trim(out.String(), " .")
	if cleaned == "" {
		cleaned = "BookBasket"
	}
	return cleaned + ".epub"
}

func fileHash(ctx context.Context, path string) ([32]byte, error) {
	var result [32]byte
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, contextReader{ctx, f}); err != nil {
		return result, err
	}
	copy(result[:], h.Sum(nil))
	return result, nil
}

func safeDownloadsDirectory(dir string) (string, error) {
	dir = filepath.Clean(dir)
	within := func(p string) bool {
		return strings.HasPrefix(p, "/mnt/us/") &&
			p != "/mnt/us/koreader" && !strings.HasPrefix(p, "/mnt/us/koreader/")
	}
	if !within(dir) {
		return "", fmt.Errorf("choose a book folder below /mnt/us outside the KOReader installation")
	}
	// Walk the requested path without following directory symlinks.
	rel, err := filepath.Rel("/mnt/us", dir)
	if err != nil {
		return "", err
	}
	current := "/mnt/us"
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			if err = os.Mkdir(current, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
			info, err = os.Lstat(current)
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("download path contains a non-directory or symlink")
		}
	}
	return dir, nil
}

// Commit a complete, checked EPUB. O_EXCL prevents replacement of any existing
// file; if the suggested filename already holds identical bytes, reuse it.
func commitEPUB(ctx context.Context, src, dir string, book Book) (DownloadResult, error) {
	result := DownloadResult{Title: book.Title}
	info, err := os.Stat(src)
	if err != nil {
		return result, err
	}
	result.Bytes = info.Size()
	digest, err := fileHash(ctx, src)
	if err != nil {
		return result, err
	}
	name := filenameForBook(book)
	// Keep recognising files saved by earlier author-first versions.
	for _, legacy := range []string{
		filenameForBookWithCleanup(book, false),
		filenameForBookOrder(book, true, false),
		filenameForBookOrder(book, false, false),
	} {
		if legacy == name {
			continue
		}
		path := filepath.Join(dir, legacy)
		if oldInfo, e := os.Lstat(path); e == nil && oldInfo.Mode().IsRegular() && oldInfo.Size() == result.Bytes {
			if old, e := fileHash(ctx, path); e == nil && old == digest {
				result.Path = path
				result.Existing = true
				return result, nil
			}
		}
	}
	stem := strings.TrimSuffix(name, ".epub")
	for i := 0; i < 100; i++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		candidate := name
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d).epub", stem, i+1)
		}
		dst := filepath.Join(dir, candidate)
		if info, err := os.Lstat(dst); err == nil {
			if info.Mode().IsRegular() && info.Size() == result.Bytes {
				old, e := fileHash(ctx, dst)
				if e == nil && old == digest {
					result.Path = dst
					result.Existing = true
					return result, nil
				}
			}
			continue
		} else if !os.IsNotExist(err) {
			return result, err
		}
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return result, err
		}
		in, err := os.Open(src)
		if err == nil {
			_, err = io.Copy(out, contextReader{ctx, in})
			in.Close()
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = out.Sync()
		}
		closeErr := out.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(dst)
			return result, err
		}
		result.Path = dst
		return result, nil
	}
	return result, fmt.Errorf("could not choose an unused filename")
}

func downloadIRC(input io.Reader) (result DownloadResult, err error) {
	var req struct {
		Key        string `json:"key"`
		Authorized bool   `json:"authorized"`
	}
	if err = decodeRequest(input, &req); err != nil {
		return
	}
	if !req.Authorized {
		err = fmt.Errorf("confirm that you are authorised to download this EPUB")
		return
	}
	books, e := readBasket()
	if e != nil {
		err = e
		return
	}
	var book Book
	for _, b := range books {
		if b.Source == "irc" && b.Key == req.Key {
			book = b
			break
		}
	}
	if !validBook(book) || book.Format != "epub" {
		err = fmt.Errorf("select an IRC EPUB in your basket")
		return
	}
	s, e := loadSettings()
	if e != nil {
		err = e
		return
	}
	dir, e := safeDownloadsDirectory(s.DownloadDirectory)
	if e != nil {
		err = e
		return
	}
	ctx, cancel := jobContext(s.DownloadTimeout)
	defer cancel()
	defer func() {
		h := HistoryRecord{At: time.Now().UTC(), Title: book.Title, Author: book.Author, Key: book.Key, Path: result.Path, Status: "success"}
		if err != nil {
			h.Status = "failed"
			h.Error = err.Error()
		}
		if e := writeHistory(h); e != nil && err == nil {
			result.Warning = "File saved, but history could not be updated: " + e.Error()
		}
	}()
	stage, e := os.MkdirTemp(dataDirectory(), ".download-*")
	if e != nil {
		err = e
		return
	}
	defer os.RemoveAll(stage)
	sess, e := openIRCSession(ctx, s, true)
	if e != nil {
		err = e
		return
	}
	defer sess.close()
	if e = waitIRCReady(ctx); e != nil {
		err = e
		return
	}
	if e = sess.write("PRIVMSG #ebooks :" + book.Full); e != nil {
		err = e
		return
	}
	publishProgress(JobProgress{Phase: "Waiting for authorised EPUB transfer"})
	for {
		m, e := sess.next()
		if e != nil {
			err = e
			return
		}
		if !m.target(sess.conn.CurrentNick()) || !strings.EqualFold(m.sender(), book.Server) {
			continue
		}
		if m.command == "NOTICE" && strings.Contains(strings.ToLower(m.trailing), "try another server") {
			err = fmt.Errorf("selected provider is unavailable")
			return
		}
		if m.command != "PRIVMSG" || !strings.HasPrefix(strings.Trim(m.trailing, "\x01"), "DCC SEND ") {
			continue
		}
		d, e := safeOffer(m, maxBook)
		if e != nil {
			err = e
			return
		}
		path, e := receiveDCC(ctx, d, stage, "Downloading EPUB")
		if e != nil {
			err = e
			return
		}
		publishProgress(JobProgress{Phase: "Checking EPUB structure"})
		path, e = unwrapEPUB(ctx, path, d.Filename, stage)
		if e != nil {
			err = jobError(ctx, e)
			return
		}
		if e = validateEPUB(ctx, path); e != nil {
			err = jobError(ctx, e)
			return
		}
		publishProgress(JobProgress{Phase: "Saving EPUB"})
		result, err = commitEPUB(ctx, path, dir, book)
		if err != nil {
			err = jobError(ctx, err)
		}
		return
	}
}
