package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const keyObservationTTL = 10 * time.Minute

type keyObservation struct {
	ID               string    `json:"observation_id"`
	Host             string    `json:"host"`
	IPv4             string    `json:"ipv4"`
	Fingerprint      string    `json:"fingerprint"`
	ValidUntil       time.Time `json:"valid_until"`
	ObservedAt       time.Time `json:"observed_at"`
	IdentityVerified bool      `json:"identity_verified"`
	RouteSource      string    `json:"route_source"`
}

type keyApproval struct {
	ID          string `json:"observation_id"`
	Fingerprint string `json:"fingerprint"`
	Confirm     bool   `json:"confirm"`
}

func keyObservationPath() string {
	return filepath.Join(dataDirectory(), "irc-key-observation.json")
}

func firstKeyAllowed(s Settings) error {
	if s.IRCMode != "strict" || s.IRCPin != "" {
		return errors.New("A key is already configured. Verify any replacement independently and use manual certificate trust.")
	}
	return nil
}

// This configuration is exclusively for certificate inspection. It is never
// used for IRC registration, search, catalogue retrieval or book transfer.
// The TLS handshake proves possession of the offered key, not its identity.
func inspectPeer(ctx context.Context, address string) (keyObservation, error) {
	var out keyObservation
	config := &tls.Config{
		ServerName: ircHost, MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("IRC peer did not present a certificate")
			}
			leaf := state.PeerCertificates[0]
			now := time.Now()
			if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
				return errors.New("IRC certificate is not currently valid")
			}
			return nil
		},
	}
	d := tls.Dialer{Config: config}
	conn, err := d.DialContext(ctx, "tcp4", address)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	state := conn.(*tls.Conn).ConnectionState()
	leaf := state.PeerCertificates[0]
	out.Fingerprint = fmt.Sprintf("%x", sha256.Sum256(leaf.RawSubjectPublicKeyInfo))
	out.ValidUntil = leaf.NotAfter.UTC()
	out.Host = ircHost
	out.ObservedAt = time.Now().UTC()
	out.IdentityVerified = false
	return out, nil
}

func saveKeyObservation(o keyObservation) error {
	f, e := os.CreateTemp(dataDirectory(), ".irc-key-observation-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = json.NewEncoder(f).Encode(o); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), keyObservationPath())
}

// These are routing candidates ONLY, never trusted keys. Use DNS IPv4 addresses
// first; the previously reachable IPv4 route is a last-resort inspection hint.
type keyProbeRoute struct {
	IP     string
	Source string
}

func keyProbeRoutes(ips []net.IP, hint string) []keyProbeRoute {
	out := []keyProbeRoute{}
	seen := map[string]bool{}
	add := func(raw, source string) {
		ip := publicRouteIP(raw)
		if ip != nil && !seen[ip.String()] {
			out = append(out, keyProbeRoute{IP: ip.String(), Source: source})
			seen[ip.String()] = true
		}
	}
	for _, ip := range ips {
		add(ip.String(), "DNS")
	}
	add(hint, "historical IPv4 hint")
	return out
}

func ircKeyProbe() (keyObservation, error) {
	var result keyObservation
	s, err := loadSettings()
	if err != nil {
		return result, err
	}
	if err = firstKeyAllowed(s); err != nil {
		return result, err
	}
	ctx, cancel := jobContext(s.SearchTimeout)
	defer cancel()
	if err = os.Remove(keyObservationPath()); err != nil && !os.IsNotExist(err) {
		return result, err
	}
	failures := []string{}
	for round := 0; round < 3; round++ {
		if ctx.Err() != nil {
			break
		}
		if round > 0 {
			publishProgress(JobProgress{Phase: "Retrying certificate discovery"})
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return result, jobError(ctx, ctx.Err())
			case <-timer.C:
			}
		}
		publishProgress(JobProgress{Phase: "Resolving IRC server"})
		lookupCtx, stop := context.WithTimeout(ctx, 6*time.Second)
		ips, lookupErr := net.DefaultResolver.LookupIP(lookupCtx, "ip4", ircHost)
		stop()
		if lookupErr != nil {
			failures = append(failures, fmt.Sprintf("DNS: %v", lookupErr))
		}
		routes := keyProbeRoutes(ips, knownRouteIPv4)
		for _, route := range routes {
			if ctx.Err() != nil {
				break
			}
			publishProgress(JobProgress{Phase: "Inspecting server certificate (" + route.Source + ")"})
			attempt, end := context.WithTimeout(ctx, 8*time.Second)
			observation, err := inspectPeer(attempt, net.JoinHostPort(route.IP, "6697"))
			end()
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s (%s): %v", route.IP, route.Source, err))
				continue
			}
			if ctx.Err() != nil {
				return result, jobError(ctx, ctx.Err())
			}
			var nonce [16]byte
			if _, err = rand.Read(nonce[:]); err != nil {
				return result, err
			}
			observation.ID = hex.EncodeToString(nonce[:])
			observation.IPv4 = route.IP
			observation.RouteSource = route.Source
			if err = saveKeyObservation(observation); err != nil {
				return result, err
			}
			return observation, nil
		}
	}
	if ctx.Err() != nil {
		return result, jobError(ctx, ctx.Err())
	}
	if len(failures) == 0 {
		return result, errors.New("No reachable public IPv4 IRC endpoint")
	}
	return result, fmt.Errorf("Certificate inspection could not reach an endpoint: %s", strings.Join(failures, "; "))
}

func readKeyApproval(input io.Reader) (keyObservation, error) {
	var o keyObservation
	var a keyApproval
	dec := json.NewDecoder(io.LimitReader(input, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return o, fmt.Errorf("Invalid key approval: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return o, errors.New("Unexpected additional key approval input")
	}
	if !a.Confirm || a.ID == "" || a.Fingerprint == "" {
		return o, errors.New("Explicit key approval required")
	}
	body, err := os.ReadFile(keyObservationPath())
	if err != nil {
		return o, errors.New("No pending server key; inspect the certificate again")
	}
	if err = json.Unmarshal(body, &o); err != nil {
		return o, errors.New("Invalid pending server key; inspect again")
	}
	now := time.Now()
	pin, decodeErr := hex.DecodeString(o.Fingerprint)
	if o.ID != a.ID || !strings.EqualFold(o.Fingerprint, a.Fingerprint) ||
		decodeErr != nil || len(pin) != sha256.Size || o.Host != ircHost ||
		o.IdentityVerified || publicRouteIP(o.IPv4) == nil ||
		now.Before(o.ObservedAt) || now.Sub(o.ObservedAt) > keyObservationTTL ||
		!now.Before(o.ValidUntil) {
		return o, errors.New("Pending key is different, invalid or expired; inspect again")
	}
	return o, nil
}

// Confirm the same key on the same endpoint with the normal pinned TLS
// configuration before persisting settings. No IRC protocol is exchanged.
func confirmObservedKey(ctx context.Context, address string, s Settings) error {
	cfg, err := ircTLSConfig(s)
	if err != nil {
		return err
	}
	d := tls.Dialer{Config: cfg}
	conn, err := d.DialContext(ctx, "tcp4", address)
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

func ircKeyApprove(input io.Reader) (Settings, error) {
	s, err := loadSettings()
	if err != nil {
		return s, err
	}
	if err = firstKeyAllowed(s); err != nil {
		return s, err
	}
	o, err := readKeyApproval(input)
	if err != nil {
		return s, err
	}
	ctx, cancel := jobContext(s.SearchTimeout)
	defer cancel()
	s.IRCMode = "pinned"
	s.IRCPin = strings.ToLower(o.Fingerprint)
	publishProgress(JobProgress{Phase: "Checking the selected key again"})
	attempt, end := context.WithTimeout(ctx, 12*time.Second)
	err = confirmObservedKey(attempt, net.JoinHostPort(o.IPv4, "6697"), s)
	end()
	if err != nil {
		return s, jobError(ctx, err)
	}
	if ctx.Err() != nil {
		return s, jobError(ctx, ctx.Err())
	}
	// Recheck the observation and the current settings before saving.
	current, err := loadSettings()
	if err != nil {
		return s, err
	}
	if err = firstKeyAllowed(current); err != nil {
		return s, err
	}
	if !time.Now().Before(o.ValidUntil) || time.Since(o.ObservedAt) > keyObservationTTL {
		return s, errors.New("Pending key expired; inspect the certificate again")
	}
	body, err := os.ReadFile(keyObservationPath())
	if err != nil {
		return s, errors.New("Pending key removed; inspect again")
	}
	var pending keyObservation
	if err = json.Unmarshal(body, &pending); err != nil || pending.ID != o.ID || pending.Fingerprint != o.Fingerprint || pending.IPv4 != o.IPv4 {
		return s, errors.New("Pending key changed; inspect again")
	}
	if ctx.Err() != nil {
		return s, jobError(ctx, ctx.Err())
	}
	current.IRCMode = s.IRCMode
	current.IRCPin = s.IRCPin
	if err = saveSettings(current); err != nil {
		return s, err
	}
	// The endpoint is only a routing hint; every connection still verifies the pin.
	rememberIRCRoute(current, &net.TCPAddr{IP: net.ParseIP(o.IPv4), Port: 6697})
	_ = os.Remove(keyObservationPath())
	return current, nil
}
