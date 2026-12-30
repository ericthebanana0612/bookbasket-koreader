package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverImage(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 1500, 2250)), nil); err != nil {
		t.Fatal(err)
	}
	small, sw, sh, w, h, err := discoverResize(b.Bytes())
	if err != nil || sw != 1500 || sh != 2250 || w != 480 || h != 720 || len(small) == 0 {
		t.Fatalf("resize %d %d %d %d %v", sw, sh, w, h, err)
	}
	if _, _, _, _, _, err = discoverResize([]byte("bad image")); err == nil {
		t.Fatal("accepted bad image")
	}
	if !discoverAllowedCover("https://assets.hardcover.app/book.jpg") {
		t.Fatal("allowed cover rejected")
	}
	for _, u := range []string{"http://assets.hardcover.app/x", "https://hardcover.app.evil.test/x", "https://hardcover.app@evil.test/x", "https://hardcover.app:8443/x"} {
		if discoverAllowedCover(u) {
			t.Fatal("accepted unsafe URL")
		}
	}
}
func TestDiscoverRankingAndRoles(t *testing.T) {
	var a, i discoverContribution
	a.Author.Name = "Original Writer"
	a.Contribution = "Author"
	i.Author.Name = "Cover Artist"
	i.Contribution = "Illustrator"
	book := discoverRawBook{ID: 1, Title: "Example", Description: "<p>Example &amp; text</p>", Contributions: []discoverContribution{a, i, a}}
	book.Image.URL = "https://assets.hardcover.app/x.jpg"
	ids := discoverRankedIds([]int{8, 1, 1, 0, 3, 42}, 5)
	if len(ids) != 3 || ids[0] != 8 || ids[1] != 1 || ids[2] != 3 {
		t.Fatal(ids)
	}
	rows := discoverRankedBooks(ids, []discoverRawBook{book, {ID: 8, Title: "Rank first"}}, 5)
	if len(rows) != 2 || rows[0].ID != 8 || rows[1].Rank != 7 || rows[1].Author != "Original Writer" || rows[1].Description != "Example & text" || !rows[1].HasCover {
		t.Fatalf("%+v", rows)
	}
}
func TestDiscoverRequests(t *testing.T) {
	if _, e := discoverReadRequest(strings.NewReader(`{"duration":"week","offset":5}`), "discover-list"); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{`{"duration":"month","offset":96}`, `{"duration":"week","offset":1}`, `{"duration":"invalid"}`, `{"duration":"week","token":"secret"}`, `{"duration":"week"}{}`} {
		if _, e := discoverReadRequest(strings.NewReader(s), "discover-list"); e == nil {
			t.Fatal("bad chart request", s)
		}
	}
	if _, e := discoverReadRequest(strings.NewReader(`{"id":123}`), "discover-cover"); e != nil {
		t.Fatal(e)
	}
	if _, e := discoverReadRequest(strings.NewReader(`{"id":0}`), "discover-cover"); e == nil {
		t.Fatal("bad id")
	}
}
func TestDiscoverPublicOnly(t *testing.T) {
	yes, no := true, false
	raw := []discoverRawReview{{Review: "Public text", Privacy: 1, Spoiler: &no}, {Review: "Private", Privacy: 3, Spoiler: &no}, {Review: "Spoiler", Privacy: 1, Spoiler: &yes}, {Review: "Unknown spoiler", Privacy: 1}}
	rows := discoverPublicReviews(raw)
	if len(rows) != 1 || rows[0].Text != "Public text" {
		t.Fatal(rows)
	}
}
func TestDiscoverTemporaryToken(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	dir, e := discoverStateDir()
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	if _, e = discoverToken(dir); e == nil {
		t.Fatal("unexpected token")
	}
	if _, e = discoverSetToken(strings.NewReader("Bearer fixture_read_only_token_42")); e != nil {
		t.Fatal(e)
	}
	token, e := discoverToken(dir)
	if e != nil || token != "fixture_read_only_token_42" {
		t.Fatal("token roundtrip")
	}
	st, e := os.Stat(filepath.Join(dir, "access-token"))
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal("key permissions")
	}
	if _, e = discoverDisconnect(); e != nil {
		t.Fatal(e)
	}
	if _, e = discoverToken(dir); e == nil {
		t.Fatal("token retained after disconnect")
	}
}
