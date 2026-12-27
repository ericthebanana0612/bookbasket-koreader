package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ericthebanana0612/bookbasket-koreader/core"
	"github.com/ericthebanana0612/bookbasket-koreader/dcc"
	"github.com/ericthebanana0612/bookbasket-koreader/irc"
)

const (
	ircHost    = "irc.irchighway.net"
	ircAddress = ircHost + ":6697"
	maxCatalog = 16 * 1024 * 1024
	maxBook    = 64 * 1024 * 1024
	maxResults = 600
)

// Pinned mode binds an explicitly approved public key to this IRC hostname.
// A key observed during an unverified connection is not independently authenticated.
func ircTLSConfig(s Settings) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: ircHost, MinVersion: tls.VersionTLS12}
	switch s.IRCMode {
	case "strict":
		return cfg, nil
	case "pinned":
		pin, err := hex.DecodeString(s.IRCPin)
		if err != nil || len(pin) != sha256.Size {
			return nil, fmt.Errorf("invalid IRC public key pin")
		}
		cfg.InsecureSkipVerify = true // Replaced by exact public-key verification.
		cfg.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return fmt.Errorf("IRC peer did not present a certificate")
			}
			leaf := state.PeerCertificates[0]
			sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
			if subtle.ConstantTimeCompare(sum[:], pin) != 1 {
				return fmt.Errorf("IRC public key pin mismatch")
			}
			now := time.Now()
			if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
				return fmt.Errorf("pinned IRC certificate is not currently valid")
			}
			return nil
		}
		return cfg, nil

	case "compatibility":
		return nil, fmt.Errorf("unverified IRC TLS is not available in the public beta")
	default:
		return nil, fmt.Errorf("invalid IRC TLS policy")
	}
}

type ircMessage struct {
	prefix, command, trailing string
	args                      []string
}

func parseIRCMessage(line string) ircMessage {
	m := ircMessage{}
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "@") {
		_, line, _ = strings.Cut(line, " ")
	}
	if strings.HasPrefix(line, ":") {
		m.prefix, line, _ = strings.Cut(line[1:], " ")
	}
	if i := strings.Index(line, " :"); i >= 0 {
		m.trailing = line[i+2:]
		line = line[:i]
	}
	fields := strings.Fields(line)
	if len(fields) > 0 {
		m.command = strings.ToUpper(fields[0])
		m.args = fields[1:]
	}
	return m
}

func (m ircMessage) sender() string {
	nick, _, _ := strings.Cut(m.prefix, "!")
	return nick
}

func (m ircMessage) target(nick string) bool {
	return len(m.args) > 0 && strings.EqualFold(m.args[0], nick)
}

type ircSession struct {
	providers []string
	conn      *irc.Conn
	scanner   *bufio.Scanner
	ctx       context.Context
	stop      func() bool
	server    string
}

func (s *ircSession) close() {
	if s.stop != nil {
		s.stop()
	}
	s.conn.Disconnect()
}

func (s *ircSession) write(line string) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if strings.ContainsAny(line, "\r\n\x00") {
		return fmt.Errorf("invalid IRC line")
	}
	_, err := s.conn.Write([]byte(line + "\r\n"))
	return err
}

func (s *ircSession) next() (ircMessage, error) {
	for s.scanner.Scan() {
		if err := s.ctx.Err(); err != nil {
			return ircMessage{}, jobError(s.ctx, err)
		}
		m := parseIRCMessage(s.scanner.Text())
		traceIncoming(m, s.conn.CurrentNick())
		if m.command == "PING" {
			token := m.trailing
			if token == "" && len(m.args) > 0 {
				token = m.args[0]
			}
			if err := s.write("PONG :" + token); err != nil {
				return ircMessage{}, err
			}
			continue
		}
		if m.command == "PRIVMSG" && m.target(s.conn.CurrentNick()) && m.trailing == "\x01VERSION\x01" {
			nick := m.sender()
			if validIRCProvider(nick) {
				_ = s.write("NOTICE " + nick + " :\x01VERSION BookBasket KOReader\x01")
			}
			continue
		}
		if m.command == "ERROR" {
			return ircMessage{}, fmt.Errorf("IRC server closed the connection")
		}
		return m, nil
	}
	if err := s.scanner.Err(); err != nil {
		return ircMessage{}, jobError(s.ctx, err)
	}
	return ircMessage{}, jobError(s.ctx, io.EOF)
}

func alternateNick(base string) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	if len(base) > 23 {
		base = base[:23]
	}
	return base + "_" + hex.EncodeToString(b[:])
}

// This is a previously observed route for the specific approved key from
// the Kindle compatibility test. It is a routing hint, NOT a new trust root.
const knownRoutePin = "69b3ad05ac4c09b4b72eebc269373c569f07f9764f50e9c609b819777fb097ab"
const knownRouteIPv4 = "66.207.167.12"

func routeCachePath(s Settings) string {
	return filepath.Join(dataDirectory(), "irc-route-"+strings.ToLower(s.IRCPin))
}

func publicRouteIP(text string) net.IP {
	ip := net.ParseIP(strings.TrimSpace(text))
	if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() ||
		ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return nil
	}
	return ip.To4()
}

func preferredIRCRoutes(s Settings) []net.IPAddr {
	if s.IRCMode != "pinned" || len(s.IRCPin) != 64 {
		return nil
	}
	if _, err := hex.DecodeString(s.IRCPin); err != nil {
		return nil
	}
	out := []net.IPAddr{}
	seen := map[string]bool{}
	add := func(raw string) {
		ip := publicRouteIP(raw)
		if ip != nil && !seen[ip.String()] {
			out = append(out, net.IPAddr{IP: ip})
			seen[ip.String()] = true
		}
	}
	if b, err := os.ReadFile(routeCachePath(s)); err == nil {
		add(string(b))
	}
	// Only use the historical hint for the same already-approved public key.
	if strings.EqualFold(s.IRCPin, knownRoutePin) {
		add(knownRouteIPv4)
	}
	return out
}

func rememberIRCRoute(s Settings, addr net.Addr) {
	if s.IRCMode != "pinned" || len(s.IRCPin) != 64 || addr == nil {
		return
	}
	if _, err := hex.DecodeString(s.IRCPin); err != nil {
		return
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return
	}
	ip := publicRouteIP(host)
	if ip == nil {
		return
	}
	if err := os.WriteFile(routeCachePath(s), []byte(ip.String()+"\n"), 0600); err != nil {
		traceIRC("Could not cache successful route: %v", err)
		return
	}
	traceIRC("Cached successful pinned IPv4 route: %s", ip)
}

func openIRCSession(ctx context.Context, s Settings, join bool) (*ircSession, error) {
	cfg, err := ircTLSConfig(s)
	if err != nil {
		return nil, err
	}
	routes := preferredIRCRoutes(s)
	traceIRC("Preferred IRC IPv4 routes: %v", routes)
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			publishProgress(JobProgress{Phase: "Retrying IRC connection"})
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, jobError(ctx, ctx.Err())
			case <-timer.C:
			}
		}
		sess, err := openSession(ctx, ircAddress, cfg, s.Nickname, join, routes...)
		if err == nil {
			rememberIRCRoute(s, sess.conn.RemoteAddress())
			return sess, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
		// If the preferred route failed, let fresh DNS resolution have its
		// full budget on subsequent attempts.
		routes = nil
	}
	return nil, jobError(ctx, last)
}

// Kept separate so the exact registration flow can be exercised with a local test server.
func openSession(ctx context.Context, address string, cfg *tls.Config, nick string, join bool, preferred ...net.IPAddr) (*ircSession, error) {
	publishProgress(JobProgress{Phase: "Connecting to IRC"})
	c := irc.New(nick, "BookBasket KOReader")
	c.ReadIdleTimeout = 0
	if err := c.ConnectWithTLSConfig(ctx, address, cfg, preferred...); err != nil {
		return nil, jobError(ctx, err)
	}
	sess := &ircSession{conn: c, ctx: ctx, scanner: bufio.NewScanner(c)}
	sess.scanner.Buffer(make([]byte, 4096), 65536)
	sess.stop = context.AfterFunc(ctx, func() { c.Close() })
	ok := false
	defer func() {
		if !ok {
			sess.close()
		}
	}()
	publishProgress(JobProgress{Phase: "Waiting for IRC registration"})
	registered := false
	for {
		m, err := sess.next()
		if err != nil {
			return nil, err
		}
		switch m.command {
		case "433":
			c.SetNick(alternateNick(nick))
			if err := sess.write("NICK " + c.CurrentNick()); err != nil {
				return nil, err
			}
		case "001":
			if len(m.args) > 0 {
				c.SetNick(m.args[0])
			}
			sess.server = m.prefix
			if !join {
				ok = true
				return sess, nil
			}
			if !registered {
				registered = true
				publishProgress(JobProgress{Phase: "Joining catalogue channel"})
				c.JoinChannel("ebooks")
			}
		case "353":
			if registered && m.target(c.CurrentNick()) && len(m.args) > 2 && strings.EqualFold(m.args[2], "#ebooks") {
				sess.providers = mergeProviderNames(sess.providers, channelProviderNames(m.trailing))
			}
		case "JOIN":
			// A self JOIN arrives before the channel's NAMES list ends.
			// Wait for 366; don't send a request in the middle of joining.
		case "366":
			if registered && m.target(c.CurrentNick()) && len(m.args) > 1 && strings.EqualFold(m.args[1], "#ebooks") {
				ok = true
				return sess, nil
			}
		case "403", "471", "473", "474", "475", "476", "477":
			return nil, fmt.Errorf("IRC channel unavailable (numeric %s)", m.command)
		case "432", "436", "437", "464", "465":
			return nil, fmt.Errorf("IRC registration rejected (numeric %s)", m.command)
		}
	}
}

func ircCheck() (map[string]any, error) {
	s, err := loadSettings()
	if err != nil {
		return nil, err
	}
	ctx, cancel := jobContext(s.SearchTimeout)
	defer cancel()
	sess, err := openIRCSession(ctx, s, false)
	if err != nil {
		return nil, err
	}
	defer sess.close()
	return map[string]any{"registered": true, "server": sess.server, "nickname": sess.conn.CurrentNick(),
		"tls_mode": s.IRCMode, "identity_verified": s.IRCMode == "strict", "pin_matched": s.IRCMode == "pinned"}, nil
}

func validIRCProvider(name string) bool {
	if len(name) < 1 || len(name) > 31 {
		return false
	}
	for _, r := range name {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-_[]\\^{|}"+string(rune(96)), r)) {
			return false
		}
	}
	return true
}

func searchSender(sender, configured string) bool {
	for _, n := range []string{configured, "search", "searchook", "searchbot"} {
		if strings.EqualFold(sender, n) {
			return true
		}
	}
	return false
}

// Restrict DCC connections to public IPv4 endpoints and bounded, safe filenames.
// Never allow a received offer to connect back to the Kindle or local network.
func safeOffer(msg ircMessage, maxSize int64) (*dcc.Download, error) {
	text := strings.Trim(msg.trailing, "\x01")
	if msg.command != "PRIVMSG" || !strings.HasPrefix(text, "DCC SEND ") {
		return nil, fmt.Errorf("not a DCC SEND offer")
	}
	d, err := dcc.ParseString(text)
	if err != nil {
		return nil, err
	}
	if d.Size <= 0 || d.Size > maxSize {
		return nil, fmt.Errorf("DCC offer exceeds allowed size")
	}
	if len(d.Filename) == 0 || len(d.Filename) > 240 || d.Filename == "." || d.Filename == ".." ||
		filepath.Base(d.Filename) != d.Filename || strings.ContainsAny(d.Filename, "/\\\r\n\x00") {
		return nil, fmt.Errorf("unsafe DCC filename")
	}
	ip := net.ParseIP(d.IP)
	if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return nil, fmt.Errorf("DCC endpoint must be public IPv4")
	}
	v4 := ip.To4()
	if v4[0] == 0 || v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 ||
		v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) || v4[0] >= 224 {
		return nil, fmt.Errorf("disallowed DCC endpoint")
	}
	port, err := strconv.Atoi(d.Port)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid DCC port")
	}
	return d, nil
}

func receiveDCC(ctx context.Context, d *dcc.Download, stage, phase string) (string, error) {
	f, err := os.CreateTemp(stage, "transfer-*")
	if err != nil {
		return "", err
	}
	defer f.Close()
	path := f.Name()
	pw := &progressWriter{phase: phase, total: d.Size}
	publishProgress(JobProgress{Phase: phase, Total: d.Size})
	if err := d.DownloadContext(ctx, io.MultiWriter(f, pw)); err != nil {
		return "", jobError(ctx, err)
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, nil
}

func readBounded(r io.Reader, max int64) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > max {
		return nil, fmt.Errorf("catalogue content exceeds allowed size")
	}
	return content, nil
}

func readCatalogue(path, filename string) ([]byte, error) {
	if strings.EqualFold(filepath.Ext(filename), ".zip") {
		z, err := zip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		var selected *zip.File
		for _, f := range z.File {
			if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Ext(f.Name), ".txt") {
				continue
			}
			if selected != nil {
				return nil, fmt.Errorf("catalogue archive contains multiple text files")
			}
			selected = f
		}
		if selected == nil || selected.UncompressedSize64 > maxCatalog {
			return nil, fmt.Errorf("invalid or oversized catalogue archive")
		}
		r, err := selected.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return readBounded(r, maxCatalog)
	}
	if !strings.EqualFold(filepath.Ext(filename), ".txt") {
		return nil, fmt.Errorf("unsupported catalogue format")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBounded(f, maxCatalog)
}

func bookFromDetail(b core.BookDetail) (Book, error) {
	if !validIRCProvider(b.Server) || len(b.Full) > 460 || !strings.HasPrefix(b.Full, "!") ||
		strings.ContainsAny(b.Full, "\r\n\x00") || strings.TrimSpace(b.Title) == "" ||
		len(b.Title) > 4096 || len(b.Author) > 4096 {
		return Book{}, fmt.Errorf("invalid catalogue entry")
	}
	return Book{Key: fmt.Sprintf("%x", sha256.Sum256([]byte(b.Full))), Source: "irc",
		Title: b.Title, Author: b.Author, Full: b.Full, Server: b.Server, Format: b.Format, Size: b.Size}, nil
}

func parseIRCBook(full string) (Book, error) {
	if len(full) > 460 || strings.ContainsAny(full, "\r\n\x00") {
		return Book{}, fmt.Errorf("invalid catalogue entry")
	}
	books, errs := core.ParseSearchV2(strings.NewReader(full))
	if len(books) != 1 || len(errs) != 0 {
		return Book{}, fmt.Errorf("invalid catalogue entry")
	}
	return bookFromDetail(books[0])
}

func makeCatalog(data []byte, epubOnly bool) Catalog {
	return buildCatalog(data, epubOnly, ProviderPrefs{Mode: "all"})
}
func buildCatalog(data []byte, epubOnly bool, p ProviderPrefs) Catalog {
	books, errs := core.ParseSearchV2(bytes.NewReader(data))
	result := Catalog{Books: []Book{}, ParseErrors: len(errs)}
	seen := map[string]bool{}
	counts := map[string]int{}
	names := []string{}
	for _, detail := range books {
		if epubOnly && detail.Format != "epub" {
			continue
		}
		book, err := bookFromDetail(detail)
		if err != nil {
			result.ParseErrors++
			continue
		}
		if seen[book.Key] {
			continue
		}
		seen[book.Key] = true
		key := strings.ToLower(book.Server)
		if counts[key] == 0 {
			names = append(names, book.Server)
		}
		counts[key]++
		result.AllTotal++
		if !p.enabled(book.Server) {
			continue
		}
		result.Total++
		if len(result.Books) < maxResults {
			result.Books = append(result.Books, book)
		}
	}
	for _, name := range mergeProviderNames(names) {
		result.Providers = append(result.Providers, ProviderCount{Name: name, Count: counts[strings.ToLower(name)], Enabled: p.enabled(name)})
	}
	result.Truncated = result.Total > len(result.Books)
	return result
}

func rateLimitSearch(ctx context.Context) error {
	path := filepath.Join(dataDirectory(), "last-irc-search")
	if info, err := os.Stat(path); err == nil {
		pause := time.Until(info.ModTime().Add(15 * time.Second))
		if pause > 0 {
			publishProgress(JobProgress{Phase: "Waiting between search requests"})
			timer := time.NewTimer(pause)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return jobError(ctx, ctx.Err())
			case <-timer.C:
			}
		}
	}
	return os.WriteFile(path, []byte("IRC search\n"), 0600)
}

func searchIRC(input io.Reader) (Catalog, error) {
	var req struct {
		Query string `json:"query"`
	}
	if err := decodeRequest(input, &req); err != nil {
		return Catalog{}, err
	}
	if strings.ContainsAny(req.Query, "\r\n\x00") {
		return Catalog{}, fmt.Errorf("invalid search text")
	}
	query := strings.TrimSpace(req.Query)
	if query == "" || len(query) > 200 {
		return Catalog{}, fmt.Errorf("enter a query of 1-200 bytes")
	}
	s, err := loadSettings()
	if err != nil {
		return Catalog{}, err
	}
	p, err := getProviderPrefs()
	if err != nil {
		return Catalog{}, err
	}
	ctx, cancel := jobContext(s.SearchTimeout)
	defer cancel()
	stage, err := os.MkdirTemp(dataDirectory(), ".search-*")
	if err != nil {
		return Catalog{}, err
	}
	defer os.RemoveAll(stage)
	sess, err := openIRCSession(ctx, s, true)
	if err != nil {
		return Catalog{}, err
	}
	defer sess.close()
	if err := waitIRCReady(ctx); err != nil {
		return Catalog{}, err
	}
	if err := rateLimitSearch(ctx); err != nil {
		return Catalog{}, err
	}
	traceIRC("Sending @%s to #ebooks (TLS mode=%s)", s.SearchBot, s.IRCMode)
	if err := sess.write("PRIVMSG #ebooks :@" + s.SearchBot + " " + query); err != nil {
		return Catalog{}, fmt.Errorf("search write failed: %w", err)
	}
	traceIRC("Search command written to socket")
	publishProgress(JobProgress{Phase: "Waiting for catalogue results"})
	for {
		m, err := sess.next()
		if err != nil {
			return Catalog{}, err
		}
		if m.target(sess.conn.CurrentNick()) && (m.command == "404" || m.command == "442" || m.command == "439") {
			return Catalog{}, fmt.Errorf("IRC search rejected (numeric %s)", m.command)
		}
		if !m.target(sess.conn.CurrentNick()) || !searchSender(m.sender(), s.SearchBot) {
			if m.target(sess.conn.CurrentNick()) && (m.command == "NOTICE" || m.command == "PRIVMSG") {
				traceIRC("Reply skipped by sender filter: %q", m.sender())
			}
			continue
		}
		if m.command == "NOTICE" || m.command == "PRIVMSG" {
			traceIRC("Reply passed target and sender filters")
		}
		if m.command == "NOTICE" {
			msg := strings.ToLower(m.trailing)
			if strings.Contains(msg, "sorry") || strings.Contains(msg, "no results") {
				return rememberCatalogue(nil, query, s, p, sess.providers), nil
			}
			if strings.Contains(msg, "accepted") {
				publishProgress(JobProgress{Phase: "Search accepted; waiting for catalogue"})
			}
		}
		if m.command != "PRIVMSG" || !strings.Contains(m.trailing, "_results_for") ||
			!strings.HasPrefix(strings.Trim(m.trailing, "\x01"), "DCC SEND ") {
			continue
		}
		traceIRC("Catalogue offer passed message filters")
		d, err := safeOffer(m, maxCatalog)
		if err != nil {
			return Catalog{}, err
		}
		traceIRC("Receiving catalogue (%d bytes)", d.Size)
		path, err := receiveDCC(ctx, d, stage, "Receiving catalogue")
		if err != nil {
			return Catalog{}, err
		}
		traceIRC("Catalogue received; parsing")
		publishProgress(JobProgress{Phase: "Parsing results"})
		content, err := readCatalogue(path, d.Filename)
		if err != nil {
			return Catalog{}, err
		}
		if err := ctx.Err(); err != nil {
			return Catalog{}, jobError(ctx, err)
		}
		return rememberCatalogue(content, query, s, p, sess.providers), nil
	}
}

// Opt-in, metadata-only tracing. Do not print raw chat or catalogue entries.
func traceIRC(format string, args ...any) {
	if os.Getenv("BOOKBASKET_IRC_TRACE") == "1" {
		fmt.Fprintf(os.Stderr, "[IRC] "+format+"\n", args...)
	}
}
func traceIncoming(m ircMessage, nick string) {
	if os.Getenv("BOOKBASKET_IRC_TRACE") != "1" {
		return
	}
	cmd := m.command
	self := m.target(nick)
	ownJoin := cmd == "JOIN" && strings.EqualFold(m.sender(), nick)
	numericError := len(cmd) == 3 && (cmd[0] == '4' || cmd[0] == '5')
	if cmd == "001" || cmd == "366" || cmd == "PING" || cmd == "ERROR" || ownJoin || numericError || cmd == "KICK" {
		traceIRC("Event: %s (self=%t)", cmd, self || ownJoin)
		return
	}
	if cmd == "353" && self {
		names := []string{}
		for _, name := range strings.Fields(m.trailing) {
			name = strings.TrimLeft(name, "~&@%+")
			if searchSender(name, "") {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			traceIRC("Search bots present: %v", names)
		}
		return
	}
	// Direct replies and bot traffic in #ebooks, not other channel chatter.
	botChannel := len(m.args) > 0 && strings.EqualFold(m.args[0], "#ebooks") && searchSender(m.sender(), "search")
	if (!self && !botChannel) || (cmd != "NOTICE" && cmd != "PRIVMSG") {
		return
	}
	body := strings.ToLower(m.trailing)
	kind := strings.Trim(m.trailing, "\x01")
	traceIRC("Incoming %s from %q (direct=%t): DCC=%t catalogue_marker=%t accepted=%t matches=%t no_results=%t unavailable=%t version_request=%t",
		cmd, m.sender(), self, strings.HasPrefix(kind, "DCC SEND "), strings.Contains(body, "_results_for"),
		strings.Contains(body, "accepted"), strings.Contains(body, "matches"),
		strings.Contains(body, "sorry") || strings.Contains(body, "no results"),
		strings.Contains(body, "try another server"), m.trailing == "\x01VERSION\x01")
}

func waitIRCReady(ctx context.Context) error {
	publishProgress(JobProgress{Phase: "Channel ready; allowing IRC services to settle"})
	traceIRC("Channel ready (366); waiting 15 seconds before request")
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return jobError(ctx, ctx.Err())
	case <-timer.C:
		return nil
	}
}
