package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKOReaderTrustPolicy(t *testing.T) {
	settings, err := defaultSettings()
	if err != nil {
		t.Fatal(err)
	}
	strict, err := ircTLSConfig(settings)
	if err != nil || strict.InsecureSkipVerify {
		t.Fatalf("strict default: %v", err)
	}
	cert := &x509.Certificate{RawSubjectPublicKeyInfo: []byte("test key"), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	settings.IRCMode = "pinned"
	settings.IRCPin = fmt.Sprintf("%x", sha256.Sum256(cert.RawSubjectPublicKeyInfo))
	pinned, err := ircTLSConfig(settings)
	if err != nil || pinned.VerifyConnection == nil {
		t.Fatalf("pin config: %v", err)
	}
	state := tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	if err := pinned.VerifyConnection(state); err != nil {
		t.Fatal(err)
	}
	cert.RawSubjectPublicKeyInfo = []byte("other")
	if err := pinned.VerifyConnection(state); err == nil {
		t.Fatal("changed key accepted")
	}
	cert.RawSubjectPublicKeyInfo = []byte("test key")
	cert.NotAfter = time.Now().Add(-time.Minute)
	if err := pinned.VerifyConnection(state); err == nil {
		t.Fatal("expired certificate accepted")
	}
	settings.IRCMode = "compatibility"

	if _, err := ircTLSConfig(settings); err == nil {
		t.Fatal("unverified legacy TLS accepted")
	}

}

func TestOldSettingsMigration(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	old := `{"nickname":"tester","download_directory":"/mnt/us/books","epub_only":true,"verify_tls":true,"search_timeout_seconds":90,"download_timeout_seconds":180}`
	if err := os.WriteFile(settingsPath(), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings()
	if err != nil || s.IRCMode != "strict" || s.SearchBot != "search" || s.Nickname != "tester" {
		t.Fatalf("migration %+v: %v", s, err)
	}
	_, err = updateSettings(strings.NewReader(`{"irc_tls_mode":"pinned","irc_tls_pin":"invalid"}`))
	if err == nil {
		t.Fatal("bad pin accepted")
	}
}

func TestIRCCatalogueAndBasket(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	data := []byte("!Example Jane Austen - Emma.epub ::INFO:: 500 KB\n!Example Jane Austen - Emma.epub ::INFO:: 500 KB\n!Example Example - Notes.pdf\n")
	got := makeCatalog(data, true)
	if len(got.Books) != 1 || got.Total != 1 || got.Books[0].Format != "epub" || got.Books[0].Size != "500 KB" {
		t.Fatalf("catalog: %+v", got)
	}
	b := got.Books[0]
	content, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		books, err := addBasket(bytes.NewReader(content))
		if err != nil || len(books) != 1 {
			t.Fatalf("add: %+v %v", books, err)
		}
	}
	b.Full += "\r\nPRIVMSG test :bad"
	if validBook(b) {
		t.Fatal("injected book accepted")
	}
	key, _ := json.Marshal(map[string]string{"key": got.Books[0].Key, "source": "irc"})
	books, err := removeBasket(bytes.NewReader(key))
	if err != nil || len(books) != 0 {
		t.Fatalf("remove: %+v %v", books, err)
	}
	if len(makeCatalog(data, false).Books) != 2 {
		t.Fatal("format filter failed")
	}
}

func TestDCCOfferSafety(t *testing.T) {
	good := parseIRCMessage(":Example!bot@host PRIVMSG tester :\x01DCC SEND file.epub 134744072 5555 10\x01")
	if _, err := safeOffer(good, maxBook); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		":Example!bot@host PRIVMSG tester :DCC SEND ../file.epub 134744072 5555 10",
		":Example!bot@host PRIVMSG tester :DCC SEND file.epub 2130706433 5555 10",
		":Example!bot@host PRIVMSG tester :DCC SEND file.epub 134744072 65536 10",
		":Example!bot@host PRIVMSG tester :DCC SEND file.epub 134744072 5555 999999999",
	} {
		if _, err := safeOffer(parseIRCMessage(text), maxBook); err == nil {
			t.Fatalf("unsafe offer accepted: %s", text)
		}
	}
}

func TestIRCRegistration(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:    []string{"irc-test.invalid"},
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:        true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	server, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	received := make(chan string, 1)
	endNames := make(chan struct{})
	go func() {
		conn, e := server.Accept()
		if e != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "NICK ") {
				fmt.Fprint(conn, ":test 001 tester :Welcome\r\nPING :token\r\n")
			}
			if line == "JOIN #ebooks" {
				fmt.Fprint(conn, ":tester!mock@localhost JOIN :#ebooks\r\n")
				time.Sleep(400 * time.Millisecond)
				close(endNames)
				fmt.Fprint(conn, ":test 366 tester #ebooks :End\r\n")
			}
			if line == "PONG :token" {
				received <- line
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_, port, err := net.SplitHostPort(server.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	sess, err := openSession(ctx, net.JoinHostPort("irc-test.invalid", port), &tls.Config{ServerName: "irc-test.invalid", RootCAs: roots}, "tester", true, net.IPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.close()
	select {
	case <-endNames:
	default:
		t.Fatal("session reported ready before end-of-NAMES")
	}
	select {
	case <-received:
	case <-ctx.Done():
		t.Fatal("PONG was not received")
	}
}

func makeTestEPUB(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, text := range map[string]string{"mimetype": "application/epub+zip", "META-INF/container.xml": "<container/>", "book.xhtml": "<html/>"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEPUBCommitAndAuthorization(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	if _, err := downloadIRC(strings.NewReader(`{"key":"test","authorized":false}`)); err == nil {
		t.Fatal("missing authorisation accepted")
	}
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "book.epub")
	makeTestEPUB(t, src)
	ctx := context.Background()
	if err := validateEPUB(ctx, src); err != nil {
		t.Fatal(err)
	}
	book := Book{Title: "Emma", Author: "Jane Austen"}
	first, err := commitEPUB(ctx, src, dir, book)
	if err != nil || first.Existing {
		t.Fatalf("first: %+v %v", first, err)
	}
	second, err := commitEPUB(ctx, src, dir, book)
	if err != nil || !second.Existing || first.Path != second.Path {
		t.Fatalf("duplicate: %+v %v", second, err)
	}
	if err := os.WriteFile(first.Path, []byte("existing unrelated file"), 0600); err != nil {
		t.Fatal(err)
	}
	third, err := commitEPUB(ctx, src, dir, book)
	if err != nil || third.Path == first.Path {
		t.Fatalf("collision: %+v %v", third, err)
	}
	original, err := os.ReadFile(first.Path)
	if err != nil || string(original) != "existing unrelated file" {
		t.Fatal("existing file overwritten")
	}
}

func TestPreferredIRCRoutes(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	s := Settings{IRCMode: "pinned", IRCPin: knownRoutePin}
	routes := preferredIRCRoutes(s)
	if len(routes) != 1 || routes[0].IP.String() != knownRouteIPv4 {
		t.Fatalf("initial hints: %v", routes)
	}
	rememberIRCRoute(s, &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 6697})
	routes = preferredIRCRoutes(s)
	if len(routes) != 2 || routes[0].IP.String() != "8.8.8.8" {
		t.Fatalf("cached hints: %v", routes)
	}
	rememberIRCRoute(s, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 6697})
	if preferredIRCRoutes(s)[0].IP.String() != "8.8.8.8" {
		t.Fatal("private route accepted")
	}
	s.IRCPin = strings.Repeat("0", 64)
	if len(preferredIRCRoutes(s)) != 0 {
		t.Fatal("route reused for different key")
	}
	s.IRCPin = knownRoutePin
	s.IRCMode = "strict"
	if len(preferredIRCRoutes(s)) != 0 {
		t.Fatal("pinned route used in strict mode")
	}
}
