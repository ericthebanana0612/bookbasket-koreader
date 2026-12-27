package main

import (
	"strings"
	"testing"
)

func TestSettingsUpdate(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())

	original, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}

	updated, err := updateSettings(
		strings.NewReader(
			`{"nickname":"BookBasketTest"}`,
		),
	)

	if err != nil {
		t.Fatal(err)
	}

	if updated.Nickname != "BookBasketTest" {
		t.Fatal("nickname was not updated")
	}

	if updated.DownloadDirectory != original.DownloadDirectory {
		t.Fatal("unrelated setting was changed")
	}

	saved, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}

	if saved != updated {
		t.Fatal("settings were not persisted")
	}
}

func TestInvalidSettingsUpdate(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())

	original, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}

	invalid := []string{
		`{"nickname":"123invalid"}`,
		`{"verify_tls":false}`,
		`{"irc_tls_mode":"compatibility"}`,
		`{"search_timeout_seconds":1}`,
		`{"download_timeout_seconds":1}`,
		`{"download_directory":"relative/path"}`,
		`{"unknown_setting":true}`,
		`{"nickname":"Valid"} {}`,
		`{"nickname":`,
	}

	for _, input := range invalid {
		_, err := updateSettings(
			strings.NewReader(input),
		)

		if err == nil {
			t.Errorf("accepted invalid input: %s", input)
		}
	}

	saved, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}

	if saved != original {
		t.Fatal("invalid update changed saved settings")
	}
}
