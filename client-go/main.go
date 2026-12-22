package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/quic-go/quic-go"
)

const alpn = "supersand/1"

func main() {
	addr := flag.String("addr", "127.0.0.1:4242", "QUIC server address")
	cmd := flag.String("cmd", "ping", "command to send to the server")
	insecure := flag.Bool("insecure", true, "skip TLS certificate verification (dev self-signed cert)")
	timeout := flag.Duration("timeout", 5*time.Second, "request timeout")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	tlsConf := &tls.Config{
		InsecureSkipVerify: *insecure,
		NextProtos:         []string{alpn},
		MinVersion:         tls.VersionTLS13,
	}

	conn, err := quic.DialAddr(ctx, *addr, tlsConf, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect %s: %v\n", *addr, err)
		os.Exit(1)
	}
	defer conn.CloseWithError(0, "done")

	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open stream: %v\n", err)
		os.Exit(1)
	}

	if _, err := fmt.Fprintf(stream, "%s\n", *cmd); err != nil {
		fmt.Fprintf(os.Stderr, "write command: %v\n", err)
		os.Exit(1)
	}
	if err := stream.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close write stream: %v\n", err)
		os.Exit(1)
	}

	resp, err := io.ReadAll(stream)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read response: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(resp))
}
