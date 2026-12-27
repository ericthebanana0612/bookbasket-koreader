package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type ProviderPrefs struct {
	Mode     string   `json:"mode"`
	Selected []string `json:"selected"`
}
type ProviderCount struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Enabled bool   `json:"enabled"`
}
type ProviderState struct {
	Mode      string          `json:"mode"`
	Providers []ProviderCount `json:"providers"`
	Query     string          `json:"query,omitempty"`
	Updated   string          `json:"updated,omitempty"`
}
type SearchSnapshot struct {
	Query   string `json:"query"`
	At      string `json:"at"`
	Content []byte `json:"content"`
}

func saveFeatureJSON(name string, value any) error {
	dir := dataDirectory()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = json.NewEncoder(f).Encode(value); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func readFeatureJSON(name string, value any, limit int64) error {
	f, err := os.Open(filepath.Join(dataDirectory(), name))
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("saved %s is too large", name)
	}
	return json.Unmarshal(data, value)
}

func validProviderName(name string) bool {
	if !validIRCProvider(name) {
		return false
	}
	switch strings.ToLower(name) {
	case "search", "searchook", "searchbot", "chanserv", "nickserv", "operserv", "memoserv", "hostserv", "botserv":
		return false
	}
	return true
}
func mergeProviderNames(groups ...[]string) []string {
	names := map[string]string{}
	for _, group := range groups {
		for _, name := range group {
			if validProviderName(name) {
				names[strings.ToLower(name)] = name
			}
		}
	}
	result := []string{}
	for _, name := range names {
		result = append(result, name)
	}
	sort.Slice(result, func(i, j int) bool { return strings.ToLower(result[i]) < strings.ToLower(result[j]) })
	return result
}
func channelProviderNames(text string) []string {
	names := []string{}
	for _, word := range strings.Fields(text) {
		name := strings.TrimLeft(word, "~&@%+")
		if name != word && validProviderName(name) {
			names = append(names, name)
		}
	}
	return names
}
func getProviderPrefs() (ProviderPrefs, error) {
	p := ProviderPrefs{Mode: "all", Selected: []string{}}
	err := readFeatureJSON("provider-prefs.json", &p, 256*1024)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if p.Mode != "all" && p.Mode != "selected" {
		return p, fmt.Errorf("invalid saved provider mode")
	}
	p.Selected = mergeProviderNames(p.Selected)
	return p, nil
}
func (p ProviderPrefs) enabled(name string) bool {
	if p.Mode == "all" {
		return true
	}
	for _, n := range p.Selected {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}
func getSnapshot() (SearchSnapshot, error) {
	var s SearchSnapshot
	err := readFeatureJSON("last-catalogue.json", &s, 24*1024*1024)
	return s, err
}
func rememberCatalogue(content []byte, query string, s Settings, p ProviderPrefs, names []string) Catalog {
	result := buildCatalog(content, s.EPUBOnly, p)
	result.Query = query
	snapshot := SearchSnapshot{Query: query, At: time.Now().UTC().Format(time.RFC3339), Content: content}
	if err := saveFeatureJSON("last-catalogue.json", snapshot); err != nil {
		result.CacheWarning = "Could not save last search: " + err.Error()
	}
	if err := saveFeatureJSON("provider-names.json", mergeProviderNames(names)); err != nil {
		result.CacheWarning = strings.TrimSpace(result.CacheWarning + " Could not save channel providers: " + err.Error())
	}
	return result
}
func lastCatalogue() (Catalog, error) {
	s, err := loadSettings()
	if err != nil {
		return Catalog{}, err
	}
	p, err := getProviderPrefs()
	if err != nil {
		return Catalog{}, err
	}
	snapshot, err := getSnapshot()
	if os.IsNotExist(err) {
		return Catalog{}, fmt.Errorf("No saved search yet")
	}
	if err != nil {
		return Catalog{}, err
	}
	result := buildCatalog(snapshot.Content, s.EPUBOnly, p)
	result.Query = snapshot.Query
	return result, nil
}
func providerState() (ProviderState, error) {
	p, err := getProviderPrefs()
	if err != nil {
		return ProviderState{}, err
	}
	s, err := loadSettings()
	if err != nil {
		return ProviderState{}, err
	}
	var known []string
	if err = readFeatureJSON("provider-names.json", &known, 256*1024); err != nil && !os.IsNotExist(err) {
		return ProviderState{}, err
	}
	snapshot, err := getSnapshot()
	if err != nil && !os.IsNotExist(err) {
		return ProviderState{}, err
	}
	counts := map[string]int{}
	results := []string{}
	if err == nil {
		catalog := buildCatalog(snapshot.Content, s.EPUBOnly, ProviderPrefs{Mode: "all"})
		for _, n := range catalog.Providers {
			counts[strings.ToLower(n.Name)] = n.Count
			results = append(results, n.Name)
		}
	}
	state := ProviderState{Mode: p.Mode, Providers: []ProviderCount{}, Query: snapshot.Query, Updated: snapshot.At}
	for _, name := range mergeProviderNames(known, results, p.Selected) {
		state.Providers = append(state.Providers, ProviderCount{Name: name, Count: counts[strings.ToLower(name)], Enabled: p.enabled(name)})
	}
	return state, nil
}
func updateProviders(input io.Reader) (ProviderState, error) {
	var req struct {
		Action string `json:"action"`
		Name   string `json:"name"`
	}
	if err := decodeRequest(input, &req); err != nil {
		return ProviderState{}, err
	}
	p, err := getProviderPrefs()
	if err != nil {
		return ProviderState{}, err
	}
	state, err := providerState()
	if err != nil {
		return ProviderState{}, err
	}
	switch req.Action {
	case "all":
		p = ProviderPrefs{Mode: "all", Selected: []string{}}
	case "none":
		p = ProviderPrefs{Mode: "selected", Selected: []string{}}
	case "toggle":
		found := false
		names := []string{}
		for _, item := range state.Providers {
			enabled := item.Enabled
			if strings.EqualFold(item.Name, req.Name) {
				enabled = !enabled
				found = true
			}
			if enabled {
				names = append(names, item.Name)
			}
		}
		if !found {
			return ProviderState{}, fmt.Errorf("unknown provider")
		}
		p = ProviderPrefs{Mode: "selected", Selected: names}
	default:
		return ProviderState{}, fmt.Errorf("unknown provider action")
	}
	if err := saveFeatureJSON("provider-prefs.json", p); err != nil {
		return ProviderState{}, err
	}
	return providerState()
}
func refreshProviders() (ProviderState, error) {
	s, err := loadSettings()
	if err != nil {
		return ProviderState{}, err
	}
	ctx, cancel := jobContext(s.SearchTimeout)
	defer cancel()
	sess, err := openIRCSession(ctx, s, true)
	if err != nil {
		return ProviderState{}, err
	}
	defer sess.close()
	if err := saveFeatureJSON("provider-names.json", mergeProviderNames(sess.providers)); err != nil {
		return ProviderState{}, err
	}
	return providerState()
}

func addManyBasket(input io.Reader) ([]Book, error) {
	var req struct {
		Books []Book `json:"books"`
	}
	if err := decodeRequest(input, &req); err != nil {
		return nil, err
	}
	if len(req.Books) < 1 || len(req.Books) > 30 {
		return nil, fmt.Errorf("select 1-30 books")
	}
	books, err := readBasket()
	if err != nil {
		return nil, err
	}
	for _, book := range req.Books {
		if !validBook(book) {
			return nil, fmt.Errorf("invalid book selection")
		}
		found := false
		for _, old := range books {
			if sameBook(old, book) {
				found = true
				break
			}
		}
		if !found {
			books = append(books, book)
		}
	}
	if len(books) > 1000 {
		return nil, fmt.Errorf("basket limit reached")
	}
	return books, saveBasket(books)
}

var cleanupID = regexp.MustCompile(`(?i)^[a-f0-9]{12}\s*\|\s*`)
var cleanupRetail = regexp.MustCompile(`(?i)\s*(\(retail\)|\[retail\])\s*`)
var cleanupSpaces = regexp.MustCompile(`\s+`)

func cleanBookStem(stem string) string {
	return strings.Trim(cleanupSpaces.ReplaceAllString(cleanupRetail.ReplaceAllString(cleanupID.ReplaceAllString(stem, ""), " "), " "), " .")
}
func cleanBookFilename(name string) string {
	ext := filepath.Ext(name)
	stem := cleanBookStem(strings.TrimSuffix(name, ext))
	if stem == "" {
		return name
	}
	return stem + strings.ToLower(ext)
}
func supportedBookName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".epub", ".mobi", ".azw", ".azw3", ".pdf", ".fb2":
		return true
	}
	return false
}

type RenameChange struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Path        string `json:"path"`
	Destination string `json:"destination"`
	Reason      string `json:"reason,omitempty"`
}
type RenameResult struct {
	Renamed []RenameChange `json:"renamed"`
	Skipped []RenameChange `json:"skipped"`
}

func hasLocalSidecar(path string) bool {
	for _, candidate := range []string{path + ".sdr", strings.TrimSuffix(path, filepath.Ext(path)) + ".sdr"} {
		if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

func renameChange(dir, name string) RenameChange {
	return renameChangeWithHistory(dir, name, filenameHistory())
}
func renameChangeWithHistory(dir, name string, history map[string]Book) RenameChange {
	c := RenameChange{From: name, To: name}
	if !safeLibraryName(name) {
		c.Reason = "Invalid or already clean filename"
		return c
	}
	c.Path = filepath.Join(dir, name)
	info, err := os.Lstat(c.Path)
	if err != nil || !info.Mode().IsRegular() {
		c.Reason = "Not a regular file"
		return c
	}
	c.To = suggestBookFilename(c.Path, history)
	if c.To == name || !safeLibraryName(c.To) {
		c.Reason = "Invalid or already clean filename"
		return c
	}
	c.Destination = filepath.Join(dir, c.To)
	if hasLocalSidecar(c.Path) || hasLocalSidecar(c.Destination) {
		c.Reason = "Reading metadata exists"
		return c
	}
	if strings.EqualFold(c.Path, c.Destination) {
		c.Reason = "Case-only rename is not supported"
		return c
	}
	if _, err := os.Lstat(c.Destination); !os.IsNotExist(err) {
		c.Reason = "Destination exists or unavailable"
	}
	return c
}
func renamePlanIn(dir string) ([]RenameChange, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	history := filenameHistory()
	result := []RenameChange{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !safeLibraryName(name) {
			continue
		}
		c := renameChangeWithHistory(dir, name, history)
		if c.To == c.From {
			continue
		}
		result = append(result, c)
	}
	return result, nil
}

func renamePlan() ([]RenameChange, error) {
	s, err := loadSettings()
	if err != nil {
		return nil, err
	}
	dir, err := safeDownloadsDirectory(s.DownloadDirectory)
	if err != nil {
		return nil, err
	}
	return renamePlanIn(dir)
}

// Copy exclusively, verify complete bytes, update BookBasket history, and only
// then unlink the old name. A failure never intentionally overwrites a book.
func renameOne(ctx context.Context, c RenameChange) error {
	info, err := os.Lstat(c.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular file")
	}
	hash, err := fileHash(ctx, c.Path)
	if err != nil {
		return err
	}
	in, err := os.Open(c.Path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(c.Destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(c.Destination)
		}
	}()
	n, err := io.Copy(out, contextReader{ctx, in})
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if n != info.Size() {
		return fmt.Errorf("size mismatch")
	}
	got, err := fileHash(ctx, c.Destination)
	if err != nil {
		return err
	}
	if got != hash {
		return fmt.Errorf("copied bytes did not verify")
	}
	if err := os.Chtimes(c.Destination, info.ModTime(), info.ModTime()); err != nil {
		return err
	}
	if err := in.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	original, err := fileHash(ctx, c.Path)
	if err != nil {
		return err
	}
	if original != hash || hasLocalSidecar(c.Path) || hasLocalSidecar(c.Destination) {
		return fmt.Errorf("source changed")
	}
	history, err := readHistory()
	if err != nil {
		return err
	}
	changed := false
	for i := range history {
		if history[i].Path == c.Path {
			history[i].Path = c.Destination
			changed = true
		}
	}
	if changed {
		if err := saveFeatureJSON("history.json", history); err != nil {
			return err
		}
	}
	keep = true
	if err := os.Remove(c.Path); err != nil {
		return fmt.Errorf("verified copy kept; original could not be removed: %w", err)
	}
	return nil
}
func applyRenames(input io.Reader) (RenameResult, error) {
	var req struct {
		Names []string `json:"names"`
	}
	result := RenameResult{Renamed: []RenameChange{}, Skipped: []RenameChange{}}
	if err := decodeRequest(input, &req); err != nil {
		return result, err
	}
	if len(req.Names) < 1 || len(req.Names) > 30 {
		return result, fmt.Errorf("select 1-30 filenames")
	}
	s, err := loadSettings()
	if err != nil {
		return result, err
	}
	dir, err := safeDownloadsDirectory(s.DownloadDirectory)
	if err != nil {
		return result, err
	}
	ctx, cancel := jobContext(s.DownloadTimeout)
	defer cancel()
	for i, name := range req.Names {
		c := renameChange(dir, name)
		if ctx.Err() != nil {
			c.Reason = "Batch stopped"
			result.Skipped = append(result.Skipped, c)
			continue
		}
		publishProgress(JobProgress{Phase: fmt.Sprintf("Cleaning filename %d of %d", i+1, len(req.Names))})
		if c.Reason == "" {
			if err := renameOne(ctx, c); err != nil {
				c.Reason = err.Error()
			}
		}
		if c.Reason != "" {
			result.Skipped = append(result.Skipped, c)
		} else {
			result.Renamed = append(result.Renamed, c)
		}
	}
	return result, nil
}
