package dcc

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"
)

func TestBoundedDCC(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	go func() {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("test"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out bytes.Buffer
	d := Download{IP: host, Port: port, Size: 4}
	if err := d.DownloadContext(ctx, &out); err != nil || out.String() != "test" {
		t.Fatalf("download %q: %v", out.String(), err)
	}
}

func TestDCCCancellation(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	done := make(chan struct{})
	defer close(done)
	go func() {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		<-done
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	d := Download{IP: host, Port: port, Size: 4}
	var out bytes.Buffer
	start := time.Now()
	if err := d.DownloadContext(ctx, &out); err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("cancellation did not interrupt the transfer")
	}
}
