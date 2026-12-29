package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Book struct {
	ID     int    `json:"id,omitempty"`
	Key    string `json:"key,omitempty"`
	Full   string `json:"full,omitempty"`
	Server string `json:"server,omitempty"`
	Format string `json:"format,omitempty"`
	Size   string `json:"size,omitempty"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Source string `json:"source"`
}

type Catalog struct {
	AllTotal     int             `json:"all_total"`
	Providers    []ProviderCount `json:"providers,omitempty"`
	Query        string          `json:"query,omitempty"`
	CacheWarning string          `json:"cache_warning,omitempty"`
	Total        int             `json:"total"`
	ParseErrors  int             `json:"parse_errors,omitempty"`
	Truncated    bool            `json:"truncated,omitempty"`
	Books        []Book          `json:"books"`
}

func decodeRequest(r io.Reader, dest any) error {
	return decodeRequestLimited(r, dest, 65536)
}

func decodeRequestLimited(r io.Reader, dest any, limit int64) error {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("request too large")
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if err := d.Decode(dest); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected additional input")
	}
	return nil
}

func parseCatalog(r io.Reader) (Catalog, error) {
	var raw struct {
		Count   int `json:"count"`
		Results []struct {
			ID      int    `json:"id"`
			Title   string `json:"title"`
			Authors []struct {
				Name string `json:"name"`
			} `json:"authors"`
			Copyright *bool             `json:"copyright"`
			Formats   map[string]string `json:"formats"`
		} `json:"results"`
	}
	out := Catalog{Books: []Book{}}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return out, err
	}
	out.Total = raw.Count
	for _, b := range raw.Results {
		if b.ID < 1 || b.Title == "" || b.Copyright == nil || *b.Copyright ||
			b.Formats["application/epub+zip"] == "" {
			continue
		}
		var authors []string
		for _, a := range b.Authors {
			if a.Name != "" {
				authors = append(authors, a.Name)
			}
		}
		author := strings.Join(authors, "; ")
		if author == "" {
			author = "Unknown author"
		}
		out.Books = append(out.Books, Book{
			ID: b.ID, Title: b.Title, Author: author, Source: "gutenberg",
		})
	}
	return out, nil
}

func searchCatalog(r io.Reader) (Catalog, error) {
	var req struct {
		Query string `json:"query"`
	}
	if err := decodeRequest(r, &req); err != nil {
		return Catalog{}, err
	}
	query := strings.TrimSpace(req.Query)
	if query == "" || len(query) > 200 {
		return Catalog{}, fmt.Errorf("enter a search of 1-200 bytes")
	}
	s, err := loadSettings()
	if err != nil {
		return Catalog{}, err
	}
	params := url.Values{
		"search": {query}, "copyright": {"false"},
		"mime_type": {"application/epub+zip"}, "languages": {"en"},
	}
	client := &http.Client{
		Timeout: time.Duration(s.SearchTimeout) * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.Hostname() != "gutendex.com" || len(via) >= 5 {
				return fmt.Errorf("unexpected catalog redirect")
			}
			return nil
		},
	}
	reqHTTP, err := http.NewRequest("GET", "https://gutendex.com/books/?"+params.Encode(), nil)
	if err != nil {
		return Catalog{}, err
	}
	reqHTTP.Header.Set("User-Agent", "BookBasket-KOReader-development/0.1")
	resp, err := client.Do(reqHTTP)
	if err != nil {
		return Catalog{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Catalog{}, fmt.Errorf("catalog HTTP status: %d", resp.StatusCode)
	}
	return parseCatalog(io.LimitReader(resp.Body, 4*1024*1024))
}

func basketPath() string { return filepath.Join(dataDirectory(), "basket.json") }

func readBasket() ([]Book, error) {
	books := []Book{}
	data, err := os.ReadFile(basketPath())
	if os.IsNotExist(err) {
		return books, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &books); err != nil {
		return nil, err
	}
	if books == nil {
		books = []Book{}
	}
	return books, nil
}

func saveBasket(books []Book) error {
	dir := dataDirectory()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".basket-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := json.NewEncoder(f).Encode(books); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), basketPath())
}

func validBook(b Book) bool {
	if strings.TrimSpace(b.Title) == "" || len(b.Title) > 4096 || len(b.Author) > 4096 {
		return false
	}
	if b.Source == "gutenberg" {
		return b.ID > 0
	}
	if b.Source == "irc" {
		parsed, err := parseIRCBook(b.Full)
		return err == nil && b.ID == 0 && parsed.Key == b.Key &&
			parsed.Full == b.Full && parsed.Server == b.Server && parsed.Format == b.Format &&
			parsed.Title == b.Title && parsed.Author == b.Author && len(b.Size) <= 32
	}
	return false
}

func addBasket(r io.Reader) ([]Book, error) {
	var book Book
	if err := decodeRequest(r, &book); err != nil {
		return nil, err
	}
	if !validBook(book) {
		return nil, fmt.Errorf("invalid book")
	}
	books, err := readBasket()
	if err != nil {
		return nil, err
	}
	for _, item := range books {
		if sameBook(item, book) {
			return books, nil
		}
	}
	if len(books) >= 1000 {
		return nil, fmt.Errorf("basket limit reached")
	}
	books = append(books, book)
	return books, saveBasket(books)
}

func removeBasket(r io.Reader) ([]Book, error) {
	var key struct {
		ID     int    `json:"id"`
		Key    string `json:"key"`
		Source string `json:"source"`
	}
	if err := decodeRequest(r, &key); err != nil {
		return nil, err
	}
	if (key.Source == "gutenberg" && key.ID <= 0) ||
		(key.Source == "irc" && len(key.Key) != 64) ||
		(key.Source != "gutenberg" && key.Source != "irc") {
		return nil, fmt.Errorf("invalid book ID")
	}
	books, err := readBasket()
	if err != nil {
		return nil, err
	}
	kept := []Book{}
	for _, b := range books {
		if !sameBook(b, Book{ID: key.ID, Key: key.Key, Source: key.Source}) {
			kept = append(kept, b)
		}
	}
	return kept, saveBasket(kept)
}

func sameBook(a, b Book) bool {
	if a.Source != b.Source {
		return false
	}
	if a.Source == "irc" {
		return a.Key != "" && a.Key == b.Key
	}
	return a.ID == b.ID
}
