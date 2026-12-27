package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryCopyCommitAndHistory(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	src := filepath.Join(dir, "source.epub")
	dst := filepath.Join(dir, "target.epub")
	if err := os.WriteFile(src, []byte("fixture book"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveFeatureJSON("history.json", []HistoryRecord{{Title: "Fixture", Path: src, Status: "success"}}); err != nil {
		t.Fatal(err)
	}
	c, err := verifiedLibraryCopy(context.Background(), src, dst)
	if err != nil || len(c.SHA256) != 64 {
		t.Fatal(c, err)
	}
	for _, path := range []string{src, dst} {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "fixture book" {
			t.Fatal(path, err)
		}
	}
	// Wrong digest must retain both copies.
	if _, err := commitLibraryCopy(context.Background(), src, dst, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Fatal("wrong digest accepted")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("source lost", err)
	}
	if _, err := commitLibraryCopy(context.Background(), src, dst, c.SHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source did not disappear", err)
	}
	h, err := readHistory()
	if err != nil || h[0].Path != dst || h[0].Status != "success" {
		t.Fatal(h, err)
	}
	if err := updateLibraryHistory(dst, "", true); err != nil {
		t.Fatal(err)
	}
	h, err = readHistory()
	if err != nil || h[0].Status != "deleted" || h[0].Path != "" {
		t.Fatal(h, err)
	}
}
func TestLibraryCopyNoOverwriteOrSymlinks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.epub")
	dst := filepath.Join(dir, "target.epub")
	if err := os.WriteFile(src, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("do not replace"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifiedLibraryCopy(context.Background(), src, dst); err == nil {
		t.Fatal("collision accepted")
	}
	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "do not replace" {
		t.Fatal("collision overwritten", err)
	}
	link := filepath.Join(dir, "link.epub")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if _, err := verifiedLibraryCopy(context.Background(), link, filepath.Join(dir, "other.epub")); err == nil {
		t.Fatal("symlink accepted")
	}
	if safeLibraryName("../escape.epub") || safeLibraryName("anything.txt") || safeLibraryName("some\\escape.epub") {
		t.Fatal("invalid filename accepted")
	}
}
func TestLibraryCopyChangedDestinationKeepsSource(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.epub")
	dst := filepath.Join(dir, "target.epub")
	if err := os.WriteFile(src, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := verifiedLibraryCopy(context.Background(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("changed!"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := commitLibraryCopy(context.Background(), src, dst, c.SHA256); err == nil {
		t.Fatal("changed copy accepted")
	}
	if b, err := os.ReadFile(src); err != nil || string(b) != "original" {
		t.Fatal("source changed", err)
	}
}
