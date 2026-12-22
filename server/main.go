package server

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

const (
	// ALPN identifies the Supersand QUIC protocol.
	ALPN = "supersand/1"
	// DefaultAddr is the default UDP listen address for the QUIC server.
	DefaultAddr = "127.0.0.1:4242"
)

// Handler handles a single bidirectional QUIC stream from a client.
type Handler func(ctx context.Context, stream *quic.Stream) error

// Server is a minimal, extensible QUIC server.
type Server struct {
	Addr       string
	TLSConfig  *tls.Config
	QUICConfig *quic.Config
	Handler    Handler

	mu       sync.Mutex
	listener *quic.Listener
}

// New creates a Server with a dev self-signed TLS cert and default handler if handler is nil.
// Replace TLSConfig in production with a real certificate.
func New(addr string, handler Handler) (*Server, error) {
	if addr == "" {
		addr = DefaultAddr
	}
	tlsConf, err := generateDevTLSConfig()
	if err != nil {
		return nil, fmt.Errorf("server: generate tls config: %w", err)
	}
	if handler == nil {
		handler = defaultHandler
	}
	return &Server{
		Addr:       addr,
		TLSConfig:  tlsConf,
		QUICConfig: &quic.Config{KeepAlivePeriod: 15 * time.Second},
		Handler:    handler,
	}, nil
}

// Start binds the UDP listener without blocking.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return errors.New("server: already started")
	}
	if s.TLSConfig == nil {
		return errors.New("server: TLSConfig is required")
	}
	ln, err := quic.ListenAddr(s.Addr, s.TLSConfig, s.QUICConfig)
	if err != nil {
		return fmt.Errorf("server: listen %s: %w", s.Addr, err)
	}
	s.listener = ln
	return nil
}

// ListenAddr returns the bound UDP address once started, or nil.
func (s *Server) ListenAddr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// ListenAndServe starts the QUIC listener and serves until ctx is cancelled or Close is called.
func (s *Server) ListenAndServe(ctx context.Context) error {
	if err := s.Start(); err != nil {
		return err
	}
	return s.Serve(ctx)
}

// Serve accepts connections on an already-started listener until ctx is cancelled.
func (s *Server) Serve(ctx context.Context) error {
	s.mu.Lock()
	ln := s.listener
	s.mu.Unlock()
	if ln == nil {
		return errors.New("server: not started")
	}

	stopDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-stopDone:
		}
	}()
	defer close(stopDone)

	for {
		conn, err := ln.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, quic.ErrServerClosed) {
				return nil
			}
			return fmt.Errorf("server: accept conn: %w", err)
		}
		go s.serveConn(conn)
	}
}

// Close closes the underlying QUIC listener.
func (s *Server) Close() error {
	s.mu.Lock()
	ln := s.listener
	s.listener = nil
	s.mu.Unlock()
	if ln == nil {
		return nil
	}
	return ln.Close()
}

func (s *Server) serveConn(conn *quic.Conn) {
	ctx := conn.Context()
	for {
		stream, err := conn.AcceptStream(ctx)
		if err != nil {
			return
		}
		go func(st *quic.Stream) {
			defer st.Close()
			if err := s.Handler(ctx, st); err != nil && !errors.Is(err, io.EOF) {
				slog.Error("server: stream handler failed", "error", err)
			}
		}(stream)
	}
}

// defaultHandler is a minimal line-based command handler you can extend with real commands later.
func defaultHandler(_ context.Context, stream *quic.Stream) error {
	line, err := bufio.NewReader(io.LimitReader(stream, 64*1024)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	cmd := strings.TrimSpace(line)
	if cmd == "" {
		return nil
	}

	var resp string
	switch cmd {
	case "ping":
		resp = "pong\n"
	default:
		resp = fmt.Sprintf("echo:%s\n", cmd)
	}
	_, err = io.WriteString(stream, resp)
	return err
}

func generateDevTLSConfig() (*tls.Config, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, pub, priv)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		NextProtos:   []string{ALPN},
		MinVersion:   tls.VersionTLS13,
	}, nil
}
