package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type deviceStorage struct {
	Device, Root, Data, DefaultDownload string
}

func layoutFor(device string) deviceStorage {
	if device == "kobo" {
		return deviceStorage{"kobo", "/mnt/onboard", "/mnt/onboard/.adds/koreader/settings/bookbasket", "/mnt/onboard/BookBasket"}
	}
	return deviceStorage{"kindle", "/mnt/us", "/mnt/us/koreader/settings/bookbasket", "/mnt/us/documents/BookBasket"}
}

func storageLayout() deviceStorage {
	switch os.Getenv("BOOKBASKET_DEVICE") {
	case "kindle":
		return layoutFor("kindle")
	case "kobo":
		return layoutFor("kobo")
	}
	// The binary lives on user storage. Prefer its location to testing for
	// /mnt/us, which earlier builds may have accidentally created on Kobo.
	if exe, err := os.Executable(); err == nil {
		if strings.HasPrefix(filepath.Clean(exe), "/mnt/onboard/") {
			return layoutFor("kobo")
		}
	}
	return layoutFor("kindle")
}

func dataDirectory() string {
	if dir := os.Getenv("BOOKBASKET_DATA_DIR"); dir != "" {
		return dir
	}
	return storageLayout().Data
}

// Check the entire path below the known user-storage root; do not traverse
// symlinks, use protected application/system folders, or create the root itself.
func bookDirectory(layout deviceStorage, dir string, allowRoot, create bool) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("choose an absolute folder path")
	}
	dir = filepath.Clean(dir)
	root := layout.Root
	if dir == root && !allowRoot {
		return "", fmt.Errorf("choose a book subfolder below %s", root)
	}
	if dir != root && !strings.HasPrefix(dir, root+"/") {
		return "", fmt.Errorf("choose a folder on %s user storage (%s)", layout.Device, root)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return "", err
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for i, part := range parts {
		if part == "." {
			continue
		}
		if strings.HasPrefix(part, ".") || (i == 0 && (strings.EqualFold(part, "koreader") || strings.EqualFold(part, "system"))) {
			return "", fmt.Errorf("choose a book folder outside application and system directories")
		}
	}
	current := root
	info, err := os.Lstat(current)
	if err != nil {
		return "", fmt.Errorf("user storage is not available: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("user storage is not a regular directory")
	}
	for _, part := range parts {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err = os.Lstat(current)
		if os.IsNotExist(err) && create {
			if err = os.Mkdir(current, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
			info, err = os.Lstat(current)
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("folder contains a non-directory or symlink")
		}
	}
	return dir, nil
}

func safeDownloadsDirectory(dir string) (string, error) {
	return bookDirectory(storageLayout(), dir, false, true)
}

func existingLibraryDirectory(dir string) (string, error) {
	return bookDirectory(storageLayout(), dir, true, false)
}

func deviceDownloadDirectory(layout deviceStorage, dir string) string {
	clean := filepath.Clean(dir)
	if layout.Device == "kobo" && (clean == "/mnt/us" || strings.HasPrefix(clean, "/mnt/us/")) {
		return layout.DefaultDownload
	}
	return dir
}

// Copy only known JSON state, once, from beta.3's Kindle-only path. Never move
// books, rewrite history paths, merge existing state, or copy an unapproved key
// observation. Existing files remain untouched. The new directory is committed
// as one operation, so interrupted copying cannot create a half-migrated state.
func copyLegacyState(old, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	info, err := os.Lstat(old)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("legacy state is not a real directory")
	}
	// No migration without a settings file: this may be an unrelated directory.
	info, err = os.Lstat(filepath.Join(old, "settings.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("legacy settings is not a regular file")
	}

	if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".bookbasket-migrate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range []string{"settings.json", "basket.json", "history.json", "provider-prefs.json", "provider-names.json", "last-catalogue.json"} {
		p := filepath.Join(old, name)
		info, err = os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 32*1024*1024 {
			return fmt.Errorf("legacy state file is not a supported regular JSON file: %s", name)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			return fmt.Errorf("invalid legacy JSON: %s", name)
		}
		if err = os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(dst); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(stage, dst)
}

func migrateDeviceState() error {
	if os.Getenv("BOOKBASKET_DATA_DIR") != "" || storageLayout().Device != "kobo" {
		return nil
	}
	layout := storageLayout()
	info, err := os.Lstat(layout.Root)
	if err != nil {
		return fmt.Errorf("Kobo user storage unavailable: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("Kobo user storage is not a regular directory")
	}
	return copyLegacyState(layoutFor("kindle").Data, dataDirectory())
}

func storageInfo() map[string]string {
	layout := storageLayout()
	return map[string]string{"device": layout.Device, "root": layout.Root, "data_directory": dataDirectory(), "default_download_directory": layout.DefaultDownload}
}
