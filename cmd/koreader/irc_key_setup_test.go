package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFirstKeyObservationAndApprovalChecks(t *testing.T) {
	t.Setenv("BOOKBASKET_DATA_DIR", t.TempDir())
	s, e := loadSettings()
	if e != nil {
		t.Fatal(e)
	}
	if e = firstKeyAllowed(s); e != nil {
		t.Fatal(e)
	}
	pin := strings.Repeat("a", 64)
	o := keyObservation{ID: "test-observation", Host: ircHost, IPv4: "192.0.2.1", Fingerprint: pin, ObservedAt: time.Now().Add(-time.Second), ValidUntil: time.Now().Add(time.Hour)}
	// Use documentation address; the request is validated but never dialled in this test.
	if e = saveKeyObservation(o); e != nil {
		t.Fatal(e)
	}
	for _, body := range []string{
		`{"observation_id":"test-observation"}`,
		`{"observation_id":"other","fingerprint":"` + pin + `","confirm":true}`,
		`{"observation_id":"test-observation","fingerprint":"` + strings.Repeat("b", 64) + `","confirm":true}`,
		`{"observation_id":"test-observation","fingerprint":"` + pin + `","confirm":false}`,
	} {
		if _, e = readKeyApproval(strings.NewReader(body)); e == nil {
			t.Fatal("bad approval accepted")
		}
	}
	good := `{"observation_id":"test-observation","fingerprint":"` + pin + `","confirm":true}`
	if _, e = readKeyApproval(strings.NewReader(good)); e != nil {
		t.Fatal(e)
	}
	o.ObservedAt = time.Now().Add(-keyObservationTTL - time.Minute)
	if e = saveKeyObservation(o); e != nil {
		t.Fatal(e)
	}
	if _, e = readKeyApproval(strings.NewReader(good)); e == nil {
		t.Fatal("expired approval accepted")
	}
	o.ObservedAt = time.Now().Add(-time.Second)
	o.IPv4 = "192.168.1.93"
	if e = saveKeyObservation(o); e != nil {
		t.Fatal(e)
	}
	if _, e = readKeyApproval(strings.NewReader(good)); e == nil {
		t.Fatal("non-public route accepted")
	}
	unchanged, e := loadSettings()
	if e != nil || unchanged.IRCMode != "strict" || unchanged.IRCPin != "" {
		t.Fatal("approval parsing changed settings", e)
	}
	s.IRCMode = "pinned"
	s.IRCPin = pin
	if e = saveSettings(s); e != nil {
		t.Fatal(e)
	}
	if _, e = ircKeyProbe(); e == nil {
		t.Fatal("existing key could be replaced by discovery")
	}
	if _, e = ircKeyApprove(strings.NewReader(good)); e == nil {
		t.Fatal("existing key could be replaced by approval")
	}
	if e = os.Remove(keyObservationPath()); e != nil {
		t.Fatal(e)
	}
}

func TestInspectPeerSendsNoIRCAndChecksPin(t *testing.T) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	cert, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	ln, e := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	results := make(chan error, 3)
	go func() {
		for i := 0; i < 3; i++ {
			c, e := ln.Accept()
			if e != nil {
				results <- e
				return
			}
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			b := make([]byte, 1)
			n, err := c.Read(b)
			c.Close()
			if n != 0 {
				results <- fmt.Errorf("sent IRC data")
				continue
			}
			if err == nil {
				results <- fmt.Errorf("unexpected successful read")
				continue
			}
			if i < 2 && err != io.EOF {
				results <- err
				continue
			}
			results <- nil
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o, e := inspectPeer(ctx, ln.Addr().String())
	expected := fmt.Sprintf("%x", sha256.Sum256(cert.RawSubjectPublicKeyInfo))
	if e != nil || o.IdentityVerified || o.Fingerprint != expected {
		t.Fatalf("observed %+v %v", o, e)
	}
	s := Settings{IRCMode: "pinned", IRCPin: expected}
	if e = confirmObservedKey(ctx, ln.Addr().String(), s); e != nil {
		t.Fatal(e)
	}
	s.IRCPin = strings.Repeat("b", 64)
	if e = confirmObservedKey(ctx, ln.Addr().String(), s); e == nil {
		t.Fatal("bad key accepted")
	}
	for i := 0; i < 3; i++ {
		select {
		case e := <-results:
			if e != nil {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if publicRouteIP(net.ParseIP("127.0.0.1").String()) != nil {
		t.Fatal("local route accepted")
	}
}

func TestKeyInspectionRouteHints(t *testing.T) {
	// Only public IPv4, fresh DNS first, no duplicate hint or implied trust.
	dns := []net.IP{net.ParseIP("192.168.1.1"), net.ParseIP("::1"), net.ParseIP("203.0.113.9"), net.ParseIP("203.0.113.9")}
	routes := keyProbeRoutes(dns, "66.207.167.12")
	if len(routes) != 2 || routes[0].IP != "203.0.113.9" || routes[0].Source != "DNS" ||
		routes[1].IP != "66.207.167.12" || routes[1].Source != "historical IPv4 hint" {
		t.Fatalf("Unexpected routes: %+v", routes)
	}
	if routes := keyProbeRoutes([]net.IP{net.ParseIP("66.207.167.12")}, "66.207.167.12"); len(routes) != 1 || routes[0].Source != "DNS" {
		t.Fatalf("Duplicated DNS route: %+v", routes)
	}
	if routes := keyProbeRoutes(nil, "127.0.0.1"); len(routes) != 0 {
		t.Fatal("local hint accepted")
	}
}
