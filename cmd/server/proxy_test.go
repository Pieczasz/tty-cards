package main

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sendProxyHeader(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	_, err = io.WriteString(conn, "PROXY TCP4 203.0.113.7 127.0.0.1 40000 6969\r\n")
	require.NoError(t, err)
	return conn
}

func TestProxyListener_RefusesAHeaderFromOutsideTheTrustedNetworks(t *testing.T) {
	t.Parallel()
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	listener, err := proxyListener(inner, &config.Config{
		ProxyProtocol:     true,
		ProxyTrustedCIDRs: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			accepted <- conn
		}
	}()

	conn := sendProxyHeader(t, inner.Addr().String())
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = conn.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "the untrusted sender's connection was kept open")

	select {
	case c := <-accepted:
		_ = c.Close()
		t.Fatalf("a header from %s was honored", c.RemoteAddr())
	case <-time.After(100 * time.Millisecond):
	}
}

func TestProxyListener_HonorsAHeaderFromATrustedNetwork(t *testing.T) {
	t.Parallel()
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	listener, err := proxyListener(inner, &config.Config{
		ProxyProtocol:     true,
		ProxyTrustedCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	sendProxyHeader(t, inner.Addr().String())
	conn, err := listener.Accept()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	assert.Equal(t, "203.0.113.7:40000", conn.RemoteAddr().String())
}

type holdingServer struct {
	fakeServer

	accepted chan net.Conn
}

func (h *holdingServer) Serve(l net.Listener) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			return <-h.serveErr
		}
		h.accepted <- conn
	}
}

func TestServe_HoldsTwiceAsManyConnectionsAsSessionsAndNoMore(t *testing.T) {
	t.Parallel()
	const sessions, held = 2, 4
	port, err := strconv.Atoi(testutil.FreePort(t))
	require.NoError(t, err)
	server := &holdingServer{serveErr: make(chan error), accepted: make(chan net.Conn, 2*held)}
	signals, served := make(chan os.Signal, 1), make(chan error, 1)
	go func() {
		served <- serve(t.Context(), serveDeps{
			config:    &config.Config{ServerHost: "127.0.0.1", ServerPort: port, MaxConnections: sessions},
			sshServer: server, signals: signals,
		})
	}()
	dial := func() (net.Conn, error) { return net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))) }
	require.Eventually(t, func() bool {
		conn, err := dial()
		if err == nil {
			t.Cleanup(func() { _ = conn.Close() })
		}
		return err == nil
	}, 5*time.Second, 10*time.Millisecond, "the listener never came up")
	for range held {
		conn, err := dial()
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
	}

	var first net.Conn
	for range held {
		select {
		case first = <-server.accepted:
		case <-time.After(5 * time.Second):
			t.Fatal("a connection inside the cap was not accepted")
		}
	}
	select {
	case <-server.accepted:
		t.Fatal("a connection over the cap was accepted")
	case <-time.After(100 * time.Millisecond):
	}
	require.NoError(t, first.Close())
	select {
	case <-server.accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("a closed connection kept its place")
	}

	signals <- os.Interrupt
	require.NoError(t, <-served)
}
