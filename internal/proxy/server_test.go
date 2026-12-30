package proxy

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
	"FlowGateDesktop/internal/tracker"
)

func TestParseSNIFromClientHello(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	go func() {
		tlsConn := tls.Client(c1, &tls.Config{
			ServerName:         "daily-cloudcode-pa.googleapis.com",
			InsecureSkipVerify: true,
		})
		_ = tlsConn.SetDeadline(time.Now().Add(500 * time.Millisecond))
		_ = tlsConn.Handshake()
	}()

	sni, _ := peekTLSClientHello(c2)
	if sni != "daily-cloudcode-pa.googleapis.com" {
		t.Fatalf("expected SNI daily-cloudcode-pa.googleapis.com, got %q", sni)
	}
}

func TestServer_HTTPAndConnectThroughUpstream(t *testing.T) {
	// 1. Origin HTTP server
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello-from-origin"))
	}))
	defer origin.Close()

	// 2. Mock upstream FlClash HTTP CONNECT proxy
	var upstreamHits atomic.Int32
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upLn.Close()

	go func() {
		for {
			c, aerr := upLn.Accept()
			if aerr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				req, rerr := http.ReadRequest(br)
				if rerr != nil || req.Method != http.MethodConnect {
					return
				}
				upstreamHits.Add(1)
				dst, derr := net.DialTimeout("tcp", req.Host, 2*time.Second)
				if derr != nil {
					return
				}
				defer dst.Close()
				_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
				go io.Copy(dst, br)
				_, _ = io.Copy(conn, dst)
			}(c)
		}
	}()

	// 3. Configure FlowGate proxy server so current test binary routes via proxy
	cfgPath := filepath.Join(t.TempDir(), "cfg.json")
	store, err := config.LoadOrInit(cfgPath, upLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	// Pick a free port for FlowGate listener
	probeLn, _ := net.Listen("tcp", "127.0.0.1:0")
	fgPort := probeLn.Addr().(*net.TCPAddr).Port
	_ = probeLn.Close()

	_, _ = store.Update(func(c *config.Config) {
		c.Enabled = true
		c.ListenPort = fgPort
		c.UpstreamMode = config.UpstreamExternal
		c.UpstreamAddr = upLn.Addr().String()
		c.BypassLAN = false // allow 127.0.0.1 origin to exercise upstream tunnel in test
		c.DirectDomains = nil
		c.Apps = []config.AppRule{
			{
				ID:          "test-runner",
				Name:        "GoTest",
				Executables: []string{"proxy.test.exe", "proxy.test"},
				Enabled:     true,
				Mode:        config.AppModeAll,
			},
		}
	})

	tr := tracker.New()
	srv := NewServer(store, proc.NewResolver(), tr)
	if err := srv.Start(fgPort); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", fgPort))
	client := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
		Timeout: 4 * time.Second,
	}

	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatalf("proxy GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if string(body) != "hello-from-origin" {
		t.Fatalf("unexpected body: %q", string(body))
	}

	snap := tr.Snapshot()
	if len(snap.Groups) == 0 {
		t.Fatalf("expected tracked connection groups, got 0")
	}
}
