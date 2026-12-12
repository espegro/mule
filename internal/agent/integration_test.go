package agent_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/espegro/mule/internal/agent"
	"github.com/espegro/mule/internal/auth"
	"github.com/espegro/mule/internal/logging"
	"github.com/espegro/mule/internal/metrics"
	"github.com/espegro/mule/internal/protocol"
	"github.com/espegro/mule/internal/server"
)

func TestForwardAndReverse(t *testing.T) {
	secret := testSecret(1)
	forwardTarget, stopForward := startPrefixServer(t, "forward:")
	defer stopForward()
	reverseTarget, stopReverse := startPrefixServer(t, "reverse:")
	defer stopReverse()

	serverAddr := freeUDPAddr(t)
	agentListen := freeTCPAddr(t)
	serverReverseListen := freeTCPAddr(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serverMetrics := startServer(t, ctx, server.Config{
		ListenUDP: serverAddr,
		Agents: []server.AgentConfig{{
			ID:         "dgx",
			SecretFile: writeSecretFile(t, secret),
			Forward:    map[string]string{"ollama": forwardTarget},
			Reverse:    map[string]string{"ssh": serverReverseListen},
		}},
	})
	agentMetrics := startAgent(t, ctx, agent.Config{
		Server:     serverAddr,
		AgentID:    "dgx",
		SecretFile: writeSecretFile(t, secret),
		Forward:    map[string]string{"ollama": agentListen},
		Reverse:    map[string]string{"ssh": reverseTarget},
	})
	waitForAgentConnected(t, agentMetrics, serverMetrics)

	assertProbe(t, serverAddr, "dgx", writeSecretFile(t, secret), protocol.DirectionForward, "ollama")
	assertProbe(t, serverAddr, "dgx", writeSecretFile(t, secret), protocol.DirectionReverse, "ssh")
	assertRoundTrip(t, agentListen, "ping", "forward:ping")
	assertRoundTrip(t, serverReverseListen, "pong", "reverse:pong")
}

func TestMaxConnectionsSharedByForwardAndReverse(t *testing.T) {
	secret := testSecret(3)
	forwardTarget, stopForward := startHoldingTCPServer(t)
	defer stopForward()
	reverseTarget, stopReverse := startPrefixServer(t, "reverse:")
	defer stopReverse()
	serverAddr := freeUDPAddr(t)
	forwardListen := freeTCPAddr(t)
	reverseListen := freeTCPAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverMetrics := startServer(t, ctx, server.Config{ListenUDP: serverAddr, Agents: []server.AgentConfig{{
		ID: "dgx", SecretFile: writeSecretFile(t, secret),
		Forward: map[string]string{"held": forwardTarget}, Reverse: map[string]string{"ssh": reverseListen},
	}}})
	m := startAgent(t, ctx, agent.Config{Server: serverAddr, AgentID: "dgx", SecretFile: writeSecretFile(t, secret),
		Forward: map[string]string{"held": forwardListen}, Reverse: map[string]string{"ssh": reverseTarget}, MaxConnections: 1})
	waitForAgentConnected(t, m, serverMetrics)

	forwardConn, err := net.DialTimeout("tcp", forwardListen, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = forwardConn.Close() })
	if _, err := forwardConn.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return m.BytesClientToTarget.Load() == 1 })

	// The forward connection holds the single agent slot. The reverse listener
	// must therefore reject another connection until that forward connection ends.
	assertClosedWithoutResponse(t, reverseListen)
	forwardConn.Close()
	waitFor(t, func() bool { return m.ActiveTCPConnections.Load() == 0 })
	assertRoundTrip(t, reverseListen, "reused", "reverse:reused")
}

func TestReverseACLRejectsMissingService(t *testing.T) {
	secret := testSecret(2)
	serverAddr := freeUDPAddr(t)
	badReverseListen := freeTCPAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serverMetrics := startServer(t, ctx, server.Config{
		ListenUDP: serverAddr,
		Agents: []server.AgentConfig{{
			ID:         "dgx",
			SecretFile: writeSecretFile(t, secret),
			Reverse:    map[string]string{"ssh": badReverseListen},
		}},
	})
	agentMetrics := startAgent(t, ctx, agent.Config{
		Server:     serverAddr,
		AgentID:    "dgx",
		SecretFile: writeSecretFile(t, secret),
		Reverse:    map[string]string{"other": "127.0.0.1:1"},
	})
	waitForAgentConnected(t, agentMetrics, serverMetrics)
	assertClosedWithoutResponse(t, badReverseListen)
}

func runTestService(t *testing.T, ctx context.Context, run func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("service: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("service failed to stop")
		}
	})
}

func startServer(t *testing.T, ctx context.Context, cfg server.Config) *metrics.Metrics {
	t.Helper()
	server.ApplyDefaults(&cfg)
	cfg.HandshakeTimeout = time.Second
	cfg.DialTimeout = time.Second
	m := metrics.New()
	srv := server.New(cfg, logging.New("text", "error"), m)
	runTestService(t, ctx, srv.Run)
	return m
}

func startAgent(t *testing.T, ctx context.Context, cfg agent.Config) *metrics.Metrics {
	t.Helper()
	agent.ApplyDefaults(&cfg)
	cfg.ConnectTimeout = time.Second
	cfg.HandshakeTimeout = time.Second
	cfg.ReconnectDelay = 100 * time.Millisecond
	m := metrics.New()
	secret, err := auth.LoadSecretFile(cfg.SecretFile)
	if err != nil {
		t.Fatal(err)
	}
	a := agent.New(cfg, secret, logging.New("text", "error"), m)
	runTestService(t, ctx, a.Run)
	return m
}

func startPrefixServer(t *testing.T, prefix string) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 4096)
				n, err := conn.Read(buf)
				if err != nil {
					return
				}
				_, _ = conn.Write([]byte(prefix + string(buf[:n])))
			}()
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func startHoldingTCPServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); _, _ = io.Copy(io.Discard, conn) }()
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close(); <-done }
}

func assertRoundTrip(t *testing.T, addr, msg, want string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func assertProbe(t *testing.T, serverAddr, agentID, secretFile string, direction protocol.Direction, service string) {
	t.Helper()
	secret, err := auth.LoadSecretFile(secretFile)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := auth.TLSConfigWithServerName(secret, auth.RoleForward, auth.ProbeServerNameForClient(agentID))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, err := quic.DialAddr(ctx, serverAddr, tlsCfg, &quic.Config{
		HandshakeIdleTimeout: time.Second,
		MaxIdleTimeout:       5 * time.Second,
		KeepAlivePeriod:      time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseWithError(0, "test done")
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err := protocol.WriteFrame(stream, protocol.Frame{
		Type:         protocol.TypeProbe,
		Direction:    direction,
		Service:      service,
		PeerID:       agentID,
		ConnectionID: "probe",
	}); err != nil {
		t.Fatal(err)
	}
	resp, err := protocol.ReadFrame(stream)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Type != protocol.TypeOK {
		t.Fatalf("probe failed: %+v", resp)
	}
}

func assertClosedWithoutResponse(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("test")); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	if err == nil {
		t.Fatal("expected closed connection")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("connection timed out instead of closing: %v", err)
	}
}

func waitForAgentConnected(t *testing.T, m, serverMetrics *metrics.Metrics) {
	t.Helper()
	waitFor(t, func() bool {
		s := m.Status()
		return s.Connected != nil && *s.Connected && len(serverMetrics.Status().ConnectedAgents) == 1
	})
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition did not become true before timeout")
}

func freeTCPAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func freeUDPAddr(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := conn.LocalAddr().String()
	_ = conn.Close()
	return addr
}

func testSecret(seed byte) []byte {
	secret := make([]byte, auth.MinSecretBytes)
	for i := range secret {
		secret[i] = seed + byte(i)
	}
	return secret
}

func writeSecretFile(t *testing.T, secret []byte) string {
	t.Helper()
	path := t.TempDir() + "/secret.key"
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(secret)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTunnelShutdown(t *testing.T) {
	for _, role := range []string{"agent", "server", "timeout"} {
		t.Run(role, func(t *testing.T) {
			target, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer target.Close()
			key := testSecret(4)
			path := writeSecretFile(t, key)
			addr, listen := freeUDPAddr(t), freeTCPAddr(t)
			sm, am := metrics.New(), metrics.New()
			log := logging.New("text", "error")
			srv := server.New(server.Config{ListenUDP: addr, Agents: []server.AgentConfig{{ID: "a", SecretFile: path, Forward: map[string]string{"echo": target.Addr().String()}}}}, log, sm)
			timeout := 2 * time.Second
			if role == "timeout" {
				timeout = 150 * time.Millisecond
			}
			a := agent.New(agent.Config{Server: addr, AgentID: "a", SecretFile: path, Forward: map[string]string{"echo": listen}, ReconnectDelay: 50 * time.Millisecond, ShutdownTimeout: timeout}, key, log, am)
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			done := make(chan error, 1)
			if role == "server" {
				go func() { done <- srv.Run(ctx) }()
				runTestService(t, context.Background(), a.Run)
			} else {
				runTestService(t, context.Background(), srv.Run)
				go func() { done <- a.Run(ctx) }()
			}
			waitForAgentConnected(t, am, sm)
			client, err := net.DialTimeout("tcp", listen, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			target.SetDeadline(time.Now().Add(2 * time.Second))
			peer, err := target.AcceptTCP()
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			client.SetDeadline(time.Now().Add(3 * time.Second))
			peer.SetDeadline(time.Now().Add(3 * time.Second))
			transfer := func(from, to net.Conn) {
				t.Helper()
				if _, err := from.Write([]byte("hello")); err != nil {
					t.Fatal(err)
				}
				var buf [5]byte
				if _, err := io.ReadFull(to, buf[:]); err != nil || string(buf[:]) != "hello" {
					t.Fatalf("read %q: %v", buf, err)
				}
			}
			transfer(client, peer)
			started := time.Now()
			stop()
			if role == "timeout" {
				select {
				case err := <-done:
					if err == nil || time.Since(started) < timeout {
						t.Fatalf("expected shutdown timeout, got %v after %v", err, time.Since(started))
					}
				case <-time.After(2 * time.Second):
					t.Fatal("shutdown ignored deadline")
				}
				if _, err := client.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
					t.Fatalf("expected connection closure, got %v", err)
				}
				return
			}
			waitFor(t, func() bool {
				if role == "server" {
					return sm.QUICConnections.Load() == 0
				}
				return am.QUICConnections.Load() == 0
			})
			transfer(peer, client)
			transfer(client, peer)
			client.Close()
			peer.Close()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("did not drain")
			}
		})
	}
}
