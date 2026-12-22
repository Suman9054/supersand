package server

import (
	"context"
	"crypto/tls"
	"io"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
)

func sendCmd(t *testing.T, addr, cmd string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	tlsConf := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{ALPN},
		MinVersion:         tls.VersionTLS13,
	}
	conn, err := quic.DialAddr(ctx, addr, tlsConf, nil)
	if err != nil {
		t.Fatalf("DialAddr: %v", err)
	}
	defer conn.CloseWithError(0, "done")

	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatalf("OpenStreamSync: %v", err)
	}
	if _, err := io.WriteString(stream, cmd+"\n"); err != nil {
		t.Fatalf("write cmd: %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("close stream: %v", err)
	}
	data, err := io.ReadAll(stream)
	if err != nil {
		t.Fatalf("read resp: %v", err)
	}
	return string(data)
}

func TestQUICServerPingAndEcho(t *testing.T) {
	srv, err := New("127.0.0.1:0", nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
	}()

	addr := srv.ListenAddr().String()
	if got := sendCmd(t, addr, "ping"); got != "pong\n" {
		t.Fatalf("ping resp = %q, want %q", got, "pong\n")
	}
	if got := sendCmd(t, addr, "hello"); got != "echo:hello\n" {
		t.Fatalf("hello resp = %q, want %q", got, "echo:hello\n")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Serve returned error on shutdown: %v", err)
	}
}
