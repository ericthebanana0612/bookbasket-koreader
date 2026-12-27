package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderFiltersBeforeLimit(t *testing.T) {
	var rows strings.Builder
	for i := 0; i < maxResults+5; i++ {
		fmt.Fprintf(&rows, "!One Jane Austen - Book %d.epub\n", i)
	}
	rows.WriteString("!Two Jane Austen - Emma.epub\n!Two Jane Austen - Emma.epub\n")
	got := buildCatalog([]byte(rows.String()), true, ProviderPrefs{Mode: "selected", Selected: []string{"tWo"}})
	if got.Total != 1 || len(got.Books) != 1 || got.AllTotal != maxResults+6 || got.Truncated || got.Books[0].Server != "Two" {
		t.Fatalf("incorrect filtered results: total=%d all=%d shown=%d", got.Total, got.AllTotal, len(got.Books))
	}
	none := buildCatalog([]byte(rows.String()), true, ProviderPrefs{Mode: "selected"})
	if none.Total != 0 || len(none.Books) != 0 || none.AllTotal != got.AllTotal {
		t.Fatal("select none should show no books")
	}
	if got.Providers[0].Count != maxResults+5 || got.Providers[1].Count != 1 {
		t.Fatalf("incorrect counts: %+v", got.Providers)
	}
}
func TestProviderPersistenceAndCachedSearch(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	p, err := getProviderPrefs()
	if err != nil || p.Mode != "all" {
		t.Fatal(p, err)
	}
	content := []byte("!One Jane Austen - Emma.epub\n!Two Jane Austen - Persuasion.epub\n")
	got := rememberCatalogue(content, "Austen", s, p, channelProviderNames("@One +Two @Search @SearchOok Ordinary @+Three"))
	if got.Total != 2 || got.CacheWarning != "" {
		t.Fatal(got)
	}
	state, err := providerState()
	if err != nil || len(state.Providers) != 3 {
		t.Fatal(state, err)
	}
	state, err = updateProviders(strings.NewReader(`{"action":"toggle","name":"one"}`))
	if err != nil || state.Mode != "selected" {
		t.Fatal(state, err)
	}
	got, err = lastCatalogue()
	if err != nil || got.Total != 1 || got.AllTotal != 2 || got.Books[0].Server != "Two" {
		t.Fatal(got, err)
	}
	_, err = updateProviders(strings.NewReader(`{"action":"none"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err = lastCatalogue()
	if err != nil || got.Total != 0 {
		t.Fatal(got, err)
	}
	_, err = updateProviders(strings.NewReader(`{"action":"all"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err = lastCatalogue()
	if err != nil || got.Total != 2 {
		t.Fatal(got, err)
	}
}
func TestMultiBasketDedupAndValidation(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	input := `{"books":[{"id":1,"title":"One","author":"Author","source":"gutenberg"},{"id":1,"title":"One","author":"Author","source":"gutenberg"},{"id":2,"title":"Two","author":"Author","source":"gutenberg"}]}`
	got, err := addManyBasket(strings.NewReader(input))
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	invalid := `{"books":[{"id":3,"title":"Three","source":"gutenberg"},{"id":0,"title":"Invalid","source":"gutenberg"}]}`
	if _, err = addManyBasket(strings.NewReader(invalid)); err == nil {
		t.Fatal("invalid selection accepted")
	}
	got, err = readBasket()
	if err != nil || len(got) != 2 {
		t.Fatal("partial update", got, err)
	}
}
func TestCleanupAndLocalProtection(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	if got := cleanBookFilename("abcdef123456 | Jane Austen - Emma (Retail) [RETAIL].EPUB"); got != "Jane Austen - Emma.epub" {
		t.Fatal(got)
	}
	if got := filenameForBook(Book{Author: "Jane Austen", Title: "Emma (Retail)"}); got != "Emma - Jane Austen.epub" {
		t.Fatal(got)
	}
	put := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("Emma (Retail).epub")
	put("Other [Retail].epub")
	put("Other.epub")
	put("Read (Retail).epub")
	if err := os.Mkdir(filepath.Join(dir, "Read (Retail).sdr"), 0700); err != nil {
		t.Fatal(err)
	}
	put("Ignored (Retail).txt")
	if err := os.Symlink(filepath.Join(dir, "Emma (Retail).epub"), filepath.Join(dir, "Link (Retail).epub")); err != nil {
		t.Fatal(err)
	}
	plan, err := renamePlanIn(dir)
	if err != nil || len(plan) != 3 {
		t.Fatal(plan, err)
	}
	if renameChange(dir, "../test (Retail).epub").Reason == "" {
		t.Fatal("traversal accepted")
	}
	if renameChange(dir, "Other [Retail].epub").Reason == "" || renameChange(dir, "Read (Retail).epub").Reason == "" {
		t.Fatal("unsafe rename accepted")
	}
	c := renameChange(dir, "Emma (Retail).epub")
	if c.Reason != "" {
		t.Fatal(c)
	}
	if err := saveFeatureJSON("history.json", []HistoryRecord{{Title: "Emma", Path: c.Path, Status: "success"}}); err != nil {
		t.Fatal(err)
	}
	if err := renameOne(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(c.Destination)
	if err != nil || string(content) != "test data" {
		t.Fatal("destination mismatch", err)
	}
	if _, err := os.Stat(c.Path); !os.IsNotExist(err) {
		t.Fatal("original still present")
	}
	history, err := readHistory()
	if err != nil || history[0].Path != c.Destination {
		t.Fatal(history, err)
	}
}
