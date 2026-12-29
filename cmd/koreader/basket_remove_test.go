package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveManyBasket(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BOOKBASKET_DATA_DIR", dir)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	books := []Book{
		{Source: "irc", Key: a, Title: "Same title", Format: "epub"},
		{Source: "irc", Key: b, Title: "Same title", Format: "mobi"},
		{Source: "gutenberg", ID: 42, Title: "Old catalogue entry"},
	}
	if err := saveBasket(books); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "Test Story.epub")
	history := filepath.Join(dir, "history.json")
	for _, p := range []string{file, history} {
		if err := os.WriteFile(p, []byte("untouched synthetic fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(basketPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{}`, `{"identities":[]}`,
		`{"identities":["gutenberg:42","irc:bad"]}`,
		`{"identities":["gutenberg:0"]}`,
		`{"identities":["gutenberg:42"],"all":true}`,
		`{"identities":["gutenberg:42"]} {}`,
	} {
		if _, err := removeManyBasket(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted invalid input", bad)
		}
		got, err := os.ReadFile(basketPath())
		if err != nil || !bytes.Equal(got, before) {
			t.Fatal("invalid input changed basket", err)
		}
	}
	remove := func(ids ...string) BasketRemoval {
		t.Helper()
		input, err := json.Marshal(map[string][]string{"identities": ids})
		if err != nil {
			t.Fatal(err)
		}
		result, err := removeManyBasket(bytes.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := remove("irc:"+b, "irc:"+b); got.Removed != 1 || len(got.Books) != 2 || got.Books[0].Key != a || got.Books[1].ID != 42 {
		t.Fatal(got)
	}
	if got := remove("irc:" + b); got.Removed != 0 || len(got.Books) != 2 {
		t.Fatal(got)
	}
	if got := remove("irc:"+a, "gutenberg:42"); got.Removed != 2 || got.Books == nil || len(got.Books) != 0 {
		t.Fatal(got)
	}
	if got, err := readBasket(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	for _, p := range []string{file, history} {
		data, err := os.ReadFile(p)
		if err != nil || string(data) != "untouched synthetic fixture" {
			t.Fatal("file changed", p, err)
		}
	}
}

func TestRemoveFullBasket(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	books := make([]Book, 1000)
	ids := make([]string, 1000)
	for i := range books {
		key := fmt.Sprintf("%064x", i+1)
		books[i] = Book{Source: "irc", Key: key, Title: "Synthetic"}
		ids[i] = "irc:" + key
	}
	if err := saveBasket(books); err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string][]string{"identities": ids})
	if err != nil {
		t.Fatal(err)
	}
	if len(input) <= 65536 {
		t.Fatal("fixture does not exercise larger request")
	}
	result, err := removeManyBasket(bytes.NewReader(input))
	if err != nil || result.Removed != 1000 || len(result.Books) != 0 {
		t.Fatal(result.Removed, err)
	}
}
