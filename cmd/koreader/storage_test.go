package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceLayouts(t *testing.T) {
	k := layoutFor("kindle")
	b := layoutFor("kobo")
	if k.Root != "/mnt/us" || k.DefaultDownload != "/mnt/us/documents/BookBasket" || b.Root != "/mnt/onboard" || b.Data != "/mnt/onboard/.adds/koreader/settings/bookbasket" {
		t.Fatal(k, b)
	}
	if deviceDownloadDirectory(b, k.DefaultDownload) != b.DefaultDownload || deviceDownloadDirectory(b, "/mnt/onboard/My Books") != "/mnt/onboard/My Books" || deviceDownloadDirectory(k, k.DefaultDownload) != k.DefaultDownload {
		t.Fatal("device-specific default migration")
	}
	t.Setenv("BOOKBASKET_DEVICE", "kobo")
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	s, err := defaultSettings()
	if err != nil || s.DownloadDirectory != b.DefaultDownload || !s.VerifyTLS || s.IRCMode != "strict" {
		t.Fatal(s, err)
	}
}

func TestDeviceFolderValidation(t *testing.T) {
	root := t.TempDir()
	layout := deviceStorage{Device: "test", Root: root}
	books := filepath.Join(root, "My Books")
	if got, err := bookDirectory(layout, books, false, true); err != nil || got != books {
		t.Fatal(got, err)
	}
	if got, err := bookDirectory(layout, books, true, false); err != nil || got != books {
		t.Fatal(got, err)
	}
	if got, err := bookDirectory(layout, root, true, false); err != nil || got != root {
		t.Fatal(got, err)
	}
	outside := t.TempDir()
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{root, "relative", outside, root + "-other/books", filepath.Join(root, ".adds", "koreader"), filepath.Join(root, ".kobo", "books"), filepath.Join(root, "KoReader", "books"), filepath.Join(root, "system"), filepath.Join(link, "books")} {
		if _, err := bookDirectory(layout, p, false, true); err == nil {
			t.Fatalf("unsafe directory accepted: %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "books")); !os.IsNotExist(err) {
		t.Fatal("created folder outside root")
	}
	if _, err := bookDirectory(layout, filepath.Join(root, "missing"), true, false); err == nil {
		t.Fatal("move destination should already exist")
	}
}
func TestLegacyStateCopiesOnce(t *testing.T) {
	old := t.TempDir()
	dst := filepath.Join(t.TempDir(), "data")
	for _, n := range []string{"settings.json", "basket.json", "history.json", "irc-key-observation.json", "a.epub"} {
		if err := os.WriteFile(filepath.Join(old, n), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyLegacyState(old, dst); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"settings.json", "basket.json", "history.json"} {
		if _, err := os.Stat(filepath.Join(dst, n)); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(old, n)); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"irc-key-observation.json", "a.epub"} {
		if _, err := os.Stat(filepath.Join(dst, n)); !os.IsNotExist(err) {
			t.Fatal("copied unexpected file", n)
		}
	}
	if err := os.WriteFile(filepath.Join(dst, "settings.json"), []byte("{\"updated\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyLegacyState(old, dst); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dst, "settings.json"))
	if string(b) != "{\"updated\":true}" {
		t.Fatal("overwrote updated state")
	}
}

func TestKoboSettingsRejectForeignDirectory(t *testing.T) {
	t.Setenv("BOOKBASKET_DEVICE", "kobo")
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	original, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{`{"download_directory":"/mnt/us/documents"}`, `{"download_directory":"/mnt/onboard/.kobo"}`, `{"download_directory":"/mnt/onboard"}`} {
		if _, err := updateSettings(strings.NewReader(p)); err == nil {
			t.Fatal("accepted invalid directory", p)
		}
	}
	after, err := loadSettings()
	if err != nil || after != original {
		t.Fatal("invalid update changed state", after, err)
	}
}
