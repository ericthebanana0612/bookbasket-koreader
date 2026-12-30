package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const discoverAPI = "https://api.hardcover.app/v1/graphql"
const discoverMaxJSON = 3 * 1024 * 1024
const discoverMaxImage = 2 * 1024 * 1024

type discoverClient struct {
	token string
	http  *http.Client
	last  time.Time
}

func newDiscoverClient(token string) *discoverClient {
	return &discoverClient{token: token, http: &http.Client{
		Timeout:   22 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("redirect refused")
		},
	}}
}

func discoverSafe(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	runes := []rune(s)
	if len(runes) > 250 {
		s = string(runes[:250])
	}
	return s
}

func (c *discoverClient) query(ctx context.Context, q string, vars map[string]any, out any) error {
	if !strings.HasPrefix(q, "query ") {
		return fmt.Errorf("read-only query required")
	}
	delay := 1200*time.Millisecond - time.Since(c.last)
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.last = time.Now()
	raw, e := json.Marshal(map[string]any{"query": q, "variables": vars})
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, discoverAPI, bytes.NewReader(raw))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "BookBasket-Discover/0.9.0-beta.1")
	res, e := c.http.Do(req)
	if e != nil {
		return fmt.Errorf("Hardcover HTTPS: %w", e)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Hardcover HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, discoverMaxJSON+1))
	if e != nil {
		return e
	}
	if len(b) > discoverMaxJSON {
		return fmt.Errorf("JSON response too large")
	}
	var envelope struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if e = json.Unmarshal(b, &envelope); e != nil {
		return fmt.Errorf("invalid API JSON")
	}
	if len(envelope.Errors) > 0 {
		return fmt.Errorf("GraphQL: %s", discoverSafe(strings.ReplaceAll(envelope.Errors[0].Message, c.token, "[redacted]")))
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return fmt.Errorf("no API data")
	}
	return json.Unmarshal(envelope.Data, out)
}

func discoverAllowedCover(address string) bool {
	u, e := url.Parse(address)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return (u.Port() == "" || u.Port() == "443") && (h == "hardcover.app" || strings.HasSuffix(h, ".hardcover.app"))
}

func (c *discoverClient) cover(ctx context.Context, address string) ([]byte, error) {
	if !discoverAllowedCover(address) {
		return nil, fmt.Errorf("unverified cover host")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "BookBasket-Discover/0.9.0-beta.1")
	req.Header.Set("Accept", "image/*")
	// No Authorization header is ever added to image requests.
	res, e := c.http.Do(req)
	if e != nil {
		return nil, fmt.Errorf("cover HTTPS failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("cover HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, discoverMaxImage+1))
	if e != nil {
		return nil, e
	}
	if len(b) > discoverMaxImage {
		return nil, fmt.Errorf("cover exceeds 2 MiB")
	}
	return b, nil
}

// Resize with a simple box filter, preserving aspect ratio. Bound decoded
// pixels as well as network bytes to protect older e-readers.
func discoverResize(raw []byte) ([]byte, int, int, int, int, error) {
	cfg, format, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width < 2 || cfg.Height < 2 || cfg.Width > 4096 || cfg.Height > 4096 ||
		int64(cfg.Width)*int64(cfg.Height) > 8_000_000 {
		return nil, 0, 0, 0, 0, fmt.Errorf("unsupported or oversized image")
	}
	if format != "jpeg" && format != "png" && format != "gif" {
		return nil, 0, 0, 0, 0, fmt.Errorf("unsupported image format")
	}
	src, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return nil, 0, 0, 0, 0, e
	}
	bounds := src.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	w, h := sw, sh
	if w > 480 {
		h = h * 480 / w
		w = 480
	}
	if h > 720 {
		w = w * 720 / h
		h = 720
	}
	if w < 1 || h < 1 {
		return nil, 0, 0, 0, 0, fmt.Errorf("invalid dimensions")
	}
	dst := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			sum, count := uint64(0), uint64(0)
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pix := color.GrayModel.Convert(src.At(bounds.Min.X+sx, bounds.Min.Y+sy)).(color.Gray)
					sum += uint64(pix.Y)
					count++
				}
			}
			dst.SetGray(x, y, color.Gray{Y: uint8(sum / count)})
		}
	}
	var out bytes.Buffer
	if e = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); e != nil {
		return nil, 0, 0, 0, 0, e
	}
	if out.Len() > 256*1024 {
		return nil, 0, 0, 0, 0, fmt.Errorf("resized image too large")
	}
	return out.Bytes(), sw, sh, w, h, nil
}

type discoverContribution struct {
	Author          struct{ Name string }
	Contribution    string
	Role            string
	ContributorRole struct{ Name string } `json:"contributor_role"`
}
type discoverRawBook struct {
	ID            int
	Title         string
	Year          int `json:"release_year"`
	Description   string
	Rating        *float64
	RatingsCount  int `json:"ratings_count"`
	ReviewsCount  int `json:"reviews_count"`
	Image         struct{ URL string }
	Contributions []discoverContribution
}

func discoverContributors(b discoverRawBook) (authors, others []string) {
	for _, c := range b.Contributions {
		name := strings.TrimSpace(c.Author.Name)
		if name == "" {
			continue
		}
		role := strings.TrimSpace(c.ContributorRole.Name)
		if role == "" {
			role = strings.TrimSpace(c.Contribution)
		}
		if role == "" {
			role = strings.TrimSpace(c.Role)
		}
		if strings.EqualFold(role, "author") || strings.EqualFold(role, "co-author") {
			authors = append(authors, name)
		} else {
			if role == "" {
				role = "role unknown"
			}
			others = append(others, name+" ("+role+")")
		}
	}
	return
}

// Private runtime state; never stored in the Kindle's exposed USB settings.
// Namespace by the existing data directory, so disposable test data is isolated.
func discoverStateDir() (string, error) {
	h := sha256.Sum256([]byte(dataDirectory()))
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("bookbasket-discover-%x", h[:12]))
	if e := os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
		return "", fmt.Errorf("cannot create Discover runtime storage")
	}
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("Discover runtime directory is not private")
	}
	return dir, nil
}
func discoverRead(path string, limit int) ([]byte, error) {
	st, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > int64(limit) {
		return nil, fmt.Errorf("invalid Discover cache file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(b) > limit {
		return nil, fmt.Errorf("Discover cache file too large")
	}
	return b, e
}
func discoverWrite(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".discover-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

var discoverTokenPattern = regexp.MustCompile("^[A-Za-z0-9._~-]+$")
var discoverCoverName = regexp.MustCompile("^cover-[0-9]+\\.jpg$")

func discoverParseToken(raw []byte) (string, error) {
	if len(raw) > 8192 {
		return "", fmt.Errorf("API key too long")
	}
	token := strings.TrimSpace(string(raw))
	if len(token) >= 7 && strings.EqualFold(token[:7], "Bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	if len(token) < 10 || len(token) > 8192 || !discoverTokenPattern.MatchString(token) {
		return "", fmt.Errorf("Invalid API key; paste the complete read-only key")
	}
	return token, nil
}
func discoverToken(dir string) (string, error) {
	b, e := discoverRead(filepath.Join(dir, "access-token"), 8192)
	if os.IsNotExist(e) {
		return "", fmt.Errorf("Connect Hardcover with a read-only API key first")
	}
	if e != nil {
		return "", fmt.Errorf("Cannot read Discover API key")
	}
	return discoverParseToken(b)
}
func discoverSetToken(input io.Reader) (any, error) {
	b, e := io.ReadAll(io.LimitReader(input, 8193))
	if e != nil {
		return nil, e
	}
	token, e := discoverParseToken(b)
	if e != nil {
		return nil, e
	}
	dir, e := discoverStateDir()
	if e != nil {
		return nil, e
	}
	if e = discoverWrite(filepath.Join(dir, "access-token"), []byte(token)); e != nil {
		return nil, fmt.Errorf("Cannot store temporary API key")
	}
	return map[string]bool{"connected": true}, nil
}
func discoverStatus() (any, error) {
	dir, e := discoverStateDir()
	if e != nil {
		return nil, e
	}
	_, e = discoverToken(dir)
	return map[string]bool{"connected": e == nil}, nil
}
func discoverDisconnect() (any, error) {
	dir, e := discoverStateDir()
	if e != nil {
		return nil, e
	}
	if e = os.Remove(filepath.Join(dir, "access-token")); e != nil && !os.IsNotExist(e) {
		return nil, fmt.Errorf("Cannot remove API key")
	}
	fs, e := os.ReadDir(dir)
	if e == nil {
		for _, f := range fs {
			if discoverCoverName.MatchString(f.Name()) && !f.IsDir() {
				_ = os.Remove(filepath.Join(dir, f.Name()))
			}
		}
	}
	return map[string]bool{"connected": false}, nil
}

type discoverRequest struct {
	Duration string `json:"duration,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	ID       int    `json:"id,omitempty"`
}

var discoverWindows = map[string]bool{"week": true, "month": true, "three_month": true, "one_year": true, "all": true}

func discoverReadRequest(input io.Reader, command string) (discoverRequest, error) {
	var r discoverRequest
	d := json.NewDecoder(io.LimitReader(input, 4097))
	d.DisallowUnknownFields()
	if e := d.Decode(&r); e != nil {
		return r, fmt.Errorf("Invalid Discover request")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return r, fmt.Errorf("Unexpected Discover request data")
	}
	if command == "discover-list" {
		if !discoverWindows[r.Duration] || r.Offset < 0 || r.Offset > 95 || r.Offset%5 != 0 || r.ID != 0 {
			return r, fmt.Errorf("Invalid chart page")
		}
	} else if r.ID <= 0 || r.ID > 2147483647 || r.Duration != "" || r.Offset != 0 {
		return r, fmt.Errorf("Invalid book ID")
	}
	return r, nil
}

var discoverTags = regexp.MustCompile("<[^>]{1,500}>")

func discoverText(raw string, limit int) string {
	raw = html.UnescapeString(discoverTags.ReplaceAllString(raw, " "))
	raw = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return ' '
		}
		return r
	}, raw)
	rs := []rune(strings.TrimSpace(raw))
	if len(rs) > limit {
		rs = rs[:limit]
		return string(rs) + "…"
	}
	return string(rs)
}

type discoverBook struct {
	ID           int      `json:"id"`
	Rank         int      `json:"rank"`
	Title        string   `json:"title"`
	Author       string   `json:"author"`
	Description  string   `json:"description"`
	Year         int      `json:"year,omitempty"`
	Rating       *float64 `json:"rating,omitempty"`
	RatingsCount int      `json:"ratings_count"`
	ReviewsCount int      `json:"reviews_count"`
	HasCover     bool     `json:"has_cover"`
}
type discoverPage struct {
	Duration  string         `json:"duration"`
	Offset    int            `json:"offset"`
	Books     []discoverBook `json:"books"`
	HasNext   bool           `json:"has_next"`
	Requested int            `json:"requested"`
}

func discoverRankedIds(ids []int, offset int) []int {
	if len(ids) > 5 {
		ids = ids[:5]
	}
	out := []int{}
	seen := map[int]bool{}
	for _, id := range ids {
		if id > 0 && id <= 2147483647 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
func discoverRankedBooks(ids []int, raw []discoverRawBook, offset int) []discoverBook {
	byID := map[int]discoverRawBook{}
	for _, b := range raw {
		byID[b.ID] = b
	}
	rows := []discoverBook{}
	for i, id := range ids {
		b, ok := byID[id]
		if !ok {
			continue
		}
		names, _ := discoverContributors(b)
		seen := map[string]bool{}
		unique := []string{}
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				unique = append(unique, n)
			}
		}
		title := discoverText(b.Title, 300)
		if title == "" {
			continue
		}
		rows = append(rows, discoverBook{ID: id, Rank: offset + i + 1, Title: title, Author: discoverText(strings.Join(unique, ", "), 300),
			Description: discoverText(b.Description, 5000), Year: b.Year, Rating: b.Rating, RatingsCount: b.RatingsCount, ReviewsCount: b.ReviewsCount,
			HasCover: discoverAllowedCover(b.Image.URL)})
	}
	return rows
}
func (c *discoverClient) list(ctx context.Context, r discoverRequest) (discoverPage, error) {
	page := discoverPage{Duration: r.Duration, Offset: r.Offset, Books: []discoverBook{}}
	if !discoverWindows[r.Duration] {
		return page, fmt.Errorf("Invalid chart duration")
	}
	publishProgress(JobProgress{Phase: "Loading Hardcover chart"})
	var top struct {
		Trending struct {
			IDs   []int
			Error json.RawMessage
		} `json:"books_trending"`
	}
	q := "query Trending($offset:Int!){ books_trending(duration:" + r.Duration + ",limit:5,offset:$offset){ids error} }"
	if e := c.query(ctx, q, map[string]any{"offset": r.Offset}, &top); e != nil {
		return page, e
	}
	if e := string(top.Trending.Error); e != "" && e != "null" && e != "false" && e != "\"\"" {
		return page, fmt.Errorf("Hardcover chart unavailable")
	}
	ids := discoverRankedIds(top.Trending.IDs, r.Offset)
	page.Requested = len(ids)
	page.HasNext = len(ids) == 5 && r.Offset < 95
	if len(ids) == 0 {
		return page, nil
	}
	publishProgress(JobProgress{Phase: "Reading book details"})
	var data struct{ Books []discoverRawBook }
	q = "query ChartBooks($ids:[Int!]!){books(limit:5,where:{id:{_in:$ids}}){id title description release_year rating ratings_count reviews_count image{url} contributions{author{name} contribution contributor_role{name}}}}"
	if e := c.query(ctx, q, map[string]any{"ids": ids}, &data); e != nil {
		return page, e
	}
	page.Books = discoverRankedBooks(ids, data.Books, r.Offset)
	return page, nil
}

type discoverCoverResult struct {
	Path   string `json:"path,omitempty"`
	Cached bool   `json:"cached"`
}

func discoverCachedCover(dir string, id int) discoverCoverResult {
	p := filepath.Join(dir, fmt.Sprintf("cover-%d.jpg", id))
	b, e := discoverRead(p, 256*1024)
	if e == nil {
		cfg, e := jpeg.DecodeConfig(bytes.NewReader(b))
		if e == nil && cfg.Width >= 2 && cfg.Height >= 2 && cfg.Width <= 480 && cfg.Height <= 720 {
			return discoverCoverResult{Path: p, Cached: true}
		}
	}
	return discoverCoverResult{}
}
func discoverPruneCovers(dir string) {
	fs, e := os.ReadDir(dir)
	if e != nil {
		return
	}
	type cacheEntry struct {
		name string
		date time.Time
	}
	entries := []cacheEntry{}
	for _, f := range fs {
		if discoverCoverName.MatchString(f.Name()) {
			if s, e := f.Info(); e == nil && s.Mode().IsRegular() {
				entries = append(entries, cacheEntry{f.Name(), s.ModTime()})
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].date.After(entries[j].date) })
	for i := 20; i < len(entries); i++ {
		_ = os.Remove(filepath.Join(dir, entries[i].name))
	}
}
func (c *discoverClient) fetchCover(ctx context.Context, dir string, id int) (discoverCoverResult, error) {
	if cached := discoverCachedCover(dir, id); cached.Path != "" {
		return cached, nil
	}
	publishProgress(JobProgress{Phase: "Finding cover"})
	var data struct {
		Books []struct {
			ID    int
			Image struct{ URL string }
		}
	}
	if e := c.query(ctx, "query Cover($id:Int!){books(limit:1,where:{id:{_eq:$id}}){id image{url}}}", map[string]any{"id": id}, &data); e != nil {
		return discoverCoverResult{}, e
	}
	if len(data.Books) != 1 || data.Books[0].ID != id || data.Books[0].Image.URL == "" {
		return discoverCoverResult{}, fmt.Errorf("No cover supplied for this book")
	}
	publishProgress(JobProgress{Phase: "Downloading cover"})
	raw, e := c.cover(ctx, data.Books[0].Image.URL)
	if e != nil {
		return discoverCoverResult{}, e
	}
	publishProgress(JobProgress{Phase: "Preparing e-ink cover"})
	b, _, _, _, _, e := discoverResize(raw)
	if e != nil {
		return discoverCoverResult{}, e
	}
	if ctx.Err() != nil {
		return discoverCoverResult{}, ctx.Err()
	}
	p := filepath.Join(dir, fmt.Sprintf("cover-%d.jpg", id))
	if e = discoverWrite(p, b); e != nil {
		return discoverCoverResult{}, fmt.Errorf("Could not save temporary cover")
	}
	discoverPruneCovers(dir)
	return discoverCoverResult{Path: p}, nil
}

type discoverReview struct {
	Text     string   `json:"text"`
	Rating   *float64 `json:"rating,omitempty"`
	Username string   `json:"username,omitempty"`
}
type discoverRawReview struct {
	Review  string
	Privacy int   `json:"privacy_setting_id"`
	Spoiler *bool `json:"review_has_spoilers"`
	Rating  *float64
	User    struct{ Username string }
}

func discoverPublicReviews(raw []discoverRawReview) []discoverReview {
	out := []discoverReview{}
	for _, r := range raw {
		if r.Privacy != 1 || r.Spoiler == nil || *r.Spoiler {
			continue
		}
		text := discoverText(r.Review, 3500)
		if text == "" {
			continue
		}
		out = append(out, discoverReview{Text: text, Rating: r.Rating, Username: discoverText(r.User.Username, 80)})
		if len(out) == 3 {
			break
		}
	}
	return out
}
func (c *discoverClient) reviews(ctx context.Context, id int) (any, error) {
	publishProgress(JobProgress{Phase: "Loading public reviews"})
	var data struct {
		Rows []discoverRawReview `json:"user_books"`
	}
	q := "query Reviews($id:Int!){user_books(limit:3,where:{book_id:{_eq:$id},privacy_setting_id:{_eq:1},has_review:{_eq:true},review_has_spoilers:{_eq:false}}){review privacy_setting_id review_has_spoilers rating user{username}}}"
	e := c.query(ctx, q, map[string]any{"id": id}, &data)
	if e != nil && (strings.Contains(e.Error(), "GraphQL:") || strings.Contains(e.Error(), "HTTP 403")) {
		// Reviewer identity may be unavailable under the token's read scopes.
		// Retry the proven public-only query, never broader visibility.
		data.Rows = nil
		q = "query PublicReviews($id:Int!){user_books(limit:3,where:{book_id:{_eq:$id},privacy_setting_id:{_eq:1},has_review:{_eq:true},review_has_spoilers:{_eq:false}}){review privacy_setting_id review_has_spoilers}}"
		e = c.query(ctx, q, map[string]any{"id": id}, &data)
	}
	if e != nil {
		return nil, e
	}
	return map[string]any{"reviews": discoverPublicReviews(data.Rows)}, nil
}
func discoverCommand(command string, input io.Reader) (any, error) {
	switch command {
	case "discover-status":
		return discoverStatus()
	case "discover-token-set":
		return discoverSetToken(input)
	case "discover-disconnect":
		return discoverDisconnect()
	}
	r, e := discoverReadRequest(input, command)
	if e != nil {
		return nil, e
	}
	dir, e := discoverStateDir()
	if e != nil {
		return nil, e
	}
	if command == "discover-cover-cached" {
		return discoverCachedCover(dir, r.ID), nil
	}
	token, e := discoverToken(dir)
	if e != nil {
		return nil, e
	}
	c := newDiscoverClient(token)
	defer c.http.CloseIdleConnections()
	ctx, cancel := jobContext(65)
	defer cancel()
	var result any
	switch command {
	case "discover-list":
		result, e = c.list(ctx, r)
	case "discover-cover":
		result, e = c.fetchCover(ctx, dir, r.ID)
	case "discover-reviews":
		result, e = c.reviews(ctx, r.ID)
	default:
		e = fmt.Errorf("Unknown Discover command")
	}
	if e != nil {
		return nil, jobError(ctx, e)
	}
	return result, nil
}
