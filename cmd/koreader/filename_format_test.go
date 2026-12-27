package main

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func formatFixture(t *testing.T, filename string) {
	t.Helper()
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	entries := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`,
		"OPS/book.opf":           `<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>A Test - A Subtitle</dc:title><dc:creator id="author">Example Writer</dc:creator><dc:creator id="editor">Example Editor</dc:creator><meta refines="#editor" property="role">edt</meta></metadata></package>`,
	}
	for name, data := range entries {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTitleFirstNamesAndMetadata(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	book := Book{Title: "A Test - A Subtitle (Retail)", Author: "Example Writer"}
	if got := filenameForBook(book); got != "A Test - A Subtitle - Example Writer.epub" {
		t.Fatal(got)
	}
	if got := filenameForBookOrder(book, true, false); got != "Example Writer - A Test - A Subtitle.epub" {
		t.Fatal(got)
	}
	if got := filenameForBook(Book{Title: "Title only"}); got != "Title only.epub" {
		t.Fatal(got)
	}
	p := filepath.Join(dir, "Example Writer - A Test - A Subtitle.epub")
	formatFixture(t, p)
	want := "A Test - A Subtitle - Example Writer.epub"
	if got := suggestBookFilename(p, nil); got != want {
		t.Fatal(got)
	}
	numbered := filepath.Join(dir, "Example Writer - A Test - A Subtitle (2).epub")
	formatFixture(t, numbered)
	if got := suggestBookFilename(numbered, nil); got != "A Test - A Subtitle - Example Writer (2).epub" {
		t.Fatal(got)
	}
	c := renameChange(dir, filepath.Base(p))
	if c.Reason != "" || c.To != want {
		t.Fatal(c)
	}
	if err := renameOne(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if got := suggestBookFilename(c.Destination, nil); got != want {
		t.Fatal("not idempotent", got)
	}
	if c := renameChange(dir, want); c.Reason == "" {
		t.Fatal("second rename unexpectedly offered")
	}
	formatFixture(t, p)
	if c := renameChange(dir, filepath.Base(p)); c.Reason == "" {
		t.Fatal("collision accepted")
	}
}

func TestTitleFirstHistoryAndUnknownMetadata(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	p := filepath.Join(dir, "Example Writer - Known Book.epub")
	if err := os.WriteFile(p, []byte("not an EPUB"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := suggestBookFilename(p, nil); got != filepath.Base(p) {
		t.Fatal("guessed unknown filename", got)
	}
	h := []HistoryRecord{{Path: p, Title: "Known Book", Author: "Example Writer", Status: "success"}}
	if err := saveFeatureJSON("history.json", h); err != nil {
		t.Fatal(err)
	}
	c := renameChange(dir, filepath.Base(p))
	if c.To != "Known Book - Example Writer.epub" || c.Reason != "" {
		t.Fatal(c)
	}
	if err := renameOne(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	got, err := readHistory()
	if err != nil || got[0].Path != c.Destination {
		t.Fatal(got, err)
	}
	if got := suggestBookFilename(c.Destination, filenameHistory()); got != c.To {
		t.Fatal(got)
	}
}

func TestTitleFirstReusesLegacyDownload(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "fixture.epub")
	formatFixture(t, src)
	book := Book{Title: "A Test", Author: "Example Writer"}
	contents, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "Example Writer - A Test.epub")
	if err = os.WriteFile(legacy, contents, 0600); err != nil {
		t.Fatal(err)
	}
	d, err := commitEPUB(context.Background(), src, dir, book)
	if err != nil || !d.Existing || d.Path != legacy {
		t.Fatal(d, err)
	}
}
