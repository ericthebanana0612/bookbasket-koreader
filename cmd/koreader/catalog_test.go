package main

import (
	"strings"
	"testing"
)

func TestCatalogFilter(t *testing.T) {
	data := `{"count":3,"results":[
        {"id":1,"title":"Emma","authors":[{"name":"Jane Austen"}],
         "copyright":false,"formats":{"application/epub+zip":"https://example.com/1.epub"}},
        {"id":2,"title":"Restricted","copyright":true,"formats":{"application/epub+zip":"https://example.com/2.epub"}},
        {"id":3,"title":"Unknown rights","copyright":null,"formats":{"application/epub+zip":"https://example.com/3.epub"}}
    ]}`
	result, err := parseCatalog(strings.NewReader(data))
	if err != nil || len(result.Books) != 1 || result.Books[0].ID != 1 {
		t.Fatalf("bad result: %+v, %v", result, err)
	}
}

func TestBasketPersistence(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	book := `{"id":1,"title":"Emma","author":"Jane Austen","source":"gutenberg"}`
	for i := 0; i < 2; i++ {
		got, err := addBasket(strings.NewReader(book))
		if err != nil || len(got) != 1 {
			t.Fatalf("add: %+v %v", got, err)
		}
	}
	got, err := readBasket()
	if err != nil || len(got) != 1 {
		t.Fatalf("read: %+v %v", got, err)
	}
	got, err = removeBasket(strings.NewReader(`{"id":1,"source":"gutenberg"}`))
	if err != nil || len(got) != 0 {
		t.Fatalf("remove: %+v %v", got, err)
	}
	got, err = readBasket()
	if err != nil || len(got) != 0 {
		t.Fatalf("read after remove: %+v %v", got, err)
	}
}

func TestBasketRejectsInvalid(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	_, err := addBasket(strings.NewReader(`{"id":0,"title":"Invalid","source":"gutenberg"}`))
	if err == nil {
		t.Fatal("invalid book accepted")
	}
}
