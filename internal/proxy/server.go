package proxy

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
	"FlowGateDesktop/internal/router"
	"FlowGateDesktop/internal/tracker"
)

// TargetResolverFunc allows transparent redirect engines (like WinDivert) to map a client port back to its original destination IP:Port & PID.
type TargetResolverFunc func(clientPort uint16) (origHost string, origPort uint16, pid uint32, ok bool)

// DecisionLogFunc receives each connection's routing decision for application logging.
type DecisionLogFunc func(dec router.Decision, proto, targetHost, targetPort, actualAction string)

// Server implements FlowGate's local mixed HTTP / CONNECT / SOCKS5 / Transparent-TLS split-tunneling core.
type Server struct {
	store          *config.Store
	procResolver   *proc.Resolver
	tracker        *tracker.Tracker
	transparentMap TargetResolverFunc
	decisionLogFn  DecisionLogFunc
	proxySuccessFn func()

	mu         sync.Mutex
	ln         net.Listener
	listenPort int
	running    atomic.Bool

	upstreamOK      atomic.Bool
	upstreamLatency atomic.Int64
	stopProbeCh     chan struct{}
}

// NewServer creates a new local mixed split-tunneling proxy core.
func NewServer(store *config.Store, resolver *proc.Resolver, tr *tracker.Tracker) *Server {
	s := &Server{
		store:        store,
		procResolver: resolver,
		tracker:      tr,
	}
	return s
}

// SetTransparentResolver attaches an optional NAT lookup callback for WinDivert transparent TCP redirection.
func (s *Server) SetTransparentResolver(fn TargetResolverFunc) {
	s.transparentMap = fn
}

// SetDecisionLogger attaches a callback invoked for every routed connection decision.
func (s *Server) SetDecisionLogger(fn DecisionLogFunc) {
	s.decisionLogFn = fn
}

// SetProxySuccessHook attaches a callback invoked once per proxied connection when remote data flows back.
func (s *Server) SetProxySuccessHook(fn func()) {
	s.proxySuccessFn = fn
}

// Start binds 127.0.0.1:<port> and starts accepting connections + probing upstream health.
func (s *Server) Start(port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running.Load() && s.listenPort == port && s.ln != nil {
		return nil
	}
	s.stopLocked()

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("端口 %d 启动失败: %w", port, err)
	}

	s.ln = ln
	s.listenPort = port
	s.running.Store(true)
	s.stopProbeCh = make(chan struct{})

	go s.acceptLoop(ln, uint16(port))
	go s.probeUpstreamLoop(s.stopProbeCh)
	return nil
}

// Stop shuts down the local listener cleanly.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Server) stopLocked() {
	s.running.Store(false)
	if s.stopProbeCh != nil {
		close(s.stopProbeCh)
		s.stopProbeCh = nil
	}
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
}

// IsRunning reports whether the local proxy listener is active.
func (s *Server) IsRunning() bool {
	return s.running.Load()
}

// UpstreamHealth returns cached upstream availability and TCP handshake latency (ms).
func (s *Server) UpstreamHealth() (ok bool, latencyMs int64) {
	return s.upstreamOK.Load(), s.upstreamLatency.Load()
}

// CheckUpstreamNow performs an immediate TCP probe of the configured upstream port.
func (s *Server) CheckUpstreamNow() (bool, int64) {
	cfg := s.store.Get()
	upstream := strings.TrimSpace(cfg.EffectiveUpstreamAddr())
	if upstream == "" {
		s.upstreamOK.Store(false)
		s.upstreamLatency.Store(0)
		return false, 0
	}
	start := time.Now()
	c, err := net.DialTimeout("tcp", upstream, 700*time.Millisecond)
	if err != nil {
		s.upstreamOK.Store(false)
		s.upstreamLatency.Store(0)
		return false, 0
	}
	_ = c.Close()
	ms := time.Since(start).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	s.upstreamOK.Store(true)
	s.upstreamLatency.Store(ms)
	return true, ms
}

func (s *Server) probeUpstreamLoop(stopCh <-chan struct{}) {
	s.CheckUpstreamNow()
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			s.CheckUpstreamNow()
		}
	}
}

func (s *Server) acceptLoop(ln net.Listener, proxyPort uint16) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || !s.running.Load() {
				return
			}
			continue
		}
		go s.handleConn(conn, proxyPort)
	}
}

func (s *Server) handleConn(conn net.Conn, proxyPort uint16) {
	defer func() { _ = conn.Close() }()

	// Resolve client PID immediately while the socket is definitely in the OS TCP table
	pinfo := s.procResolver.ResolveLocalProxyClient(conn.RemoteAddr().String(), proxyPort)

	br := bufio.NewReaderSize(conn, 8192)
	_ = conn.SetReadDeadline(time.Now().Add(12 * time.Second))
	first, err := br.Peek(1)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil || len(first) == 0 {
		return
	}

	switch first[0] {
	case 0x05:
		s.handleSOCKS5(conn, br, pinfo)
	case 0x16:
		// Raw TLS ClientHello arriving from WinDivert transparent redirect
		s.handleTransparentTLS(conn, br, pinfo)
	default:
		s.handleHTTP(conn, br, pinfo)
	}
}

func (s *Server) handleSOCKS5(conn net.Conn, br *bufio.Reader, pinfo proc.ProcessInfo) {
	// Greeting: VER(1) NMETHODS(1) METHODS(N)
	hdr, err := readExact(br, 2)
	if err != nil || hdr[0] != 0x05 {
		return
	}
	if _, err := readExact(br, int(hdr[1])); err != nil {
		return
	}
	// Reply: No authentication required
	if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
		return
	}

	// Request: VER(1) CMD(1) RSV(1) ATYP(1)
	reqHdr, err := readExact(br, 4)
	if err != nil || reqHdr[0] != 0x05 {
		return
	}
	if reqHdr[1] != 0x01 { // Only CONNECT supported
		_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	var host string
	switch reqHdr[3] {
	case 0x01: // IPv4
		ipBytes, err := readExact(br, 4)
		if err != nil {
			return
		}
		host = net.IP(ipBytes).String()
	case 0x03: // Domain
		dlen, err := br.ReadByte()
		if err != nil {
			return
		}
		dbuf, err := readExact(br, int(dlen))
		if err != nil {
			return
		}
		host = string(dbuf)
	case 0x04: // IPv6
		ipBytes, err := readExact(br, 16)
		if err != nil {
			return
		}
		host = net.IP(ipBytes).String()
	default:
		return
	}

	portBytes, err := readExact(br, 2)
	if err != nil {
		return
	}
	port := strconv.Itoa(int(binary.BigEndian.Uint16(portBytes)))

	// Reply success immediately so client sends TLS ClientHello if host is raw IP on 443
	if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}

	clientStream := net.Conn(&bufferedConn{Conn: conn, br: br})
	evalHost := host
	if net.ParseIP(host) != nil && port == "443" {
		if sni, replayed := peekTLSClientHello(clientStream); sni != "" {
			evalHost = sni
			clientStream = replayed
		} else {
			clientStream = replayed
		}
	}

	s.routeAndRelay(clientStream, pinfo, "SOCKS5", evalHost, host, port)
}

func (s *Server) handleTransparentTLS(conn net.Conn, br *bufio.Reader, pinfo proc.ProcessInfo) {
	var origIP string
	var origPort = "443"
	if s.transparentMap != nil {
		if _, pStr, err := net.SplitHostPort(conn.RemoteAddr().String()); err == nil {
			if pNum, perr := strconv.Atoi(pStr); perr == nil {
				if ip, port, pid, ok := s.transparentMap(uint16(pNum)); ok {
					origIP = ip
					origPort = strconv.Itoa(int(port))
					if pinfo.PID == 0 && pid != 0 {
						pinfo = s.procResolver.ResolvePID(pid)
					}
				}
			}
		}
	}

	stream := net.Conn(&bufferedConn{Conn: conn, br: br})
	sni, replayed := peekTLSClientHello(stream)
	stream = replayed

	dialHost := sni
	if dialHost == "" {
		dialHost = origIP
	}
	if dialHost == "" {
		return
	}
	evalHost := sni
	if evalHost == "" {
		evalHost = dialHost
	}
	s.routeAndRelay(stream, pinfo, "DIVERT", evalHost, dialHost, origPort)
}

func (s *Server) handleHTTP(conn net.Conn, br *bufio.Reader, pinfo proc.ProcessInfo) {
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	defer func() {
		if req.Body != nil {
			_ = req.Body.Close()
		}
	}()

	if strings.EqualFold(req.Method, http.MethodConnect) {
		host, port := splitHostDefaultPort(req.Host, "443")
		if host == "" {
			host, port = splitHostDefaultPort(req.URL.Host, "443")
		}
		if host == "" {
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		clientStream := net.Conn(&bufferedConn{Conn: conn, br: br})
		evalHost := host
		if net.ParseIP(host) != nil && port == "443" {
			if sni, replayed := peekTLSClientHello(clientStream); sni != "" {
				evalHost = sni
				clientStream = replayed
			} else {
				clientStream = replayed
			}
		}
		s.routeAndRelay(clientStream, pinfo, "CONNECT", evalHost, host, port)
		return
	}

	// Plain HTTP request (GET/POST/WebSocket Upgrade)
	hostField := req.URL.Host
	if hostField == "" {
		hostField = req.Host
	}
	host, port := splitHostDefaultPort(hostField, "80")
	if host == "" {
		return
	}

	cfg := s.store.Get()
	if s.isSelfLoop(host, port, cfg) {
		_, _ = io.WriteString(conn, "HTTP/1.1 508 Loop Detected\r\nContent-Length: 0\r\n\r\n")
		return
	}

	dec := router.Decide(cfg, pinfo, host)
	if !cfg.Enabled {
		dec.Action = config.ActionDirect
		dec.RuleLabel = "分流已关闭"
		dec.Reason = "分流总开关处于关闭状态，直连放行"
	}
	if s.decisionLogFn != nil {
		s.decisionLogFn(dec, "HTTP", host, port, dec.Action)
	}
	if dec.Action == config.ActionBlock {
		_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
		return
	}

	remote, actualAction, err := s.openOutbound(cfg, dec.Action, host, port)
	if err != nil {
		_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
		return
	}
	defer func() { _ = remote.Close() }()

	closeBoth := func() {
		_ = conn.Close()
		_ = remote.Close()
	}
	h := s.tracker.Track(tracker.ConnRecord{
		AppID:      dec.AppID,
		AppName:    dec.AppName,
		RuleLabel:  dec.RuleLabel,
		Process:    dec.Process,
		PID:        dec.PID,
		Protocol:   "HTTP",
		TargetHost: host,
		TargetPort: port,
		Action:     actualAction,
	}, closeBoth)
	defer h.Close()

	// Strip proxy-specific headers and write origin-form HTTP request into the outbound TCP stream
	req.RequestURI = ""
	req.URL.Scheme = ""
	req.URL.Host = ""
	req.Header.Del("Proxy-Connection")
	req.Header.Del("Proxy-Authorization")

	cw := &countingWriter{w: remote, add: h.AddUp}
	if err := req.Write(cw); err != nil {
		return
	}

	clientStream := net.Conn(&bufferedConn{Conn: conn, br: br})
	var onRemoteData func()
	if actualAction == config.ActionProxy && s.proxySuccessFn != nil {
		onRemoteData = s.proxySuccessFn
	}
	relayBidirectional(clientStream, remote, h, onRemoteData)
}

func (s *Server) routeAndRelay(client net.Conn, pinfo proc.ProcessInfo, proto, evalHost, dialHost, port string) {
	cfg := s.store.Get()
	if s.isSelfLoop(dialHost, port, cfg) {
		return
	}

	dec := router.Decide(cfg, pinfo, evalHost)
	if !cfg.Enabled {
		dec.Action = config.ActionDirect
		dec.RuleLabel = "分流已关闭"
		dec.Reason = "分流总开关处于关闭状态，直连放行"
	}
	if s.decisionLogFn != nil {
		s.decisionLogFn(dec, proto, evalHost, port, dec.Action)
	}
	if dec.Action == config.ActionBlock {
		h := s.tracker.Track(tracker.ConnRecord{
			AppID:      dec.AppID,
			AppName:    dec.AppName,
			RuleLabel:  dec.RuleLabel,
			Process:    dec.Process,
			PID:        dec.PID,
			Protocol:   proto,
			TargetHost: evalHost,
			TargetPort: port,
			Action:     config.ActionBlock,
		}, nil)
		h.Close()
		return
	}

	remote, actualAction, err := s.openOutbound(cfg, dec.Action, dialHost, port)
	if err != nil {
		return
	}
	defer func() { _ = remote.Close() }()

	closeBoth := func() {
		_ = client.Close()
		_ = remote.Close()
	}
	h := s.tracker.Track(tracker.ConnRecord{
		AppID:      dec.AppID,
		AppName:    dec.AppName,
		RuleLabel:  dec.RuleLabel,
		Process:    dec.Process,
		PID:        dec.PID,
		Protocol:   proto,
		TargetHost: evalHost,
		TargetPort: port,
		Action:     actualAction,
	}, closeBoth)
	defer h.Close()

	var onRemoteData func()
	if actualAction == config.ActionProxy && s.proxySuccessFn != nil {
		onRemoteData = s.proxySuccessFn
	}
	relayBidirectional(client, remote, h, onRemoteData)
}

func (s *Server) isSelfLoop(host, port string, cfg config.Config) bool {
	p, err := strconv.Atoi(port)
	if err != nil || p != cfg.ListenPort {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (s *Server) openOutbound(cfg config.Config, action, host, port string) (net.Conn, string, error) {
	target := net.JoinHostPort(host, port)
	if action == config.ActionProxy {
		upstream := strings.TrimSpace(cfg.EffectiveUpstreamAddr())
		selfAddr := fmt.Sprintf("127.0.0.1:%d", cfg.ListenPort)
		if upstream != "" && upstream != selfAddr {
			c, err := dialUpstreamTunnel(upstream, host, port)
			if err == nil {
				s.upstreamOK.Store(true)
				return c, config.ActionProxy, nil
			}
		}
		return nil, config.ActionProxy, fmt.Errorf("upstream proxy %s unreachable", upstream)
	}

	c, err := net.DialTimeout("tcp", target, 8*time.Second)
	if err != nil {
		return nil, config.ActionDirect, err
	}
	return c, config.ActionDirect, nil
}

// dialUpstreamTunnel opens a TCP stream through an upstream mixed/HTTP-CONNECT or SOCKS5 proxy (e.g. FlClash 127.0.0.1:7890).
func dialUpstreamTunnel(upstreamAddr, host, port string) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", upstreamAddr, 5*time.Second)
	if err != nil {
		return nil, err
	}

	// Attempt HTTP CONNECT first (native for FlClash/Mihomo Mixed & HTTP ports)
	target := net.JoinHostPort(host, port)
	_ = c.SetDeadline(time.Now().Add(8 * time.Second))
	reqStr := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Connection: Keep-Alive\r\n\r\n", target, target)
	if _, err := io.WriteString(c, reqStr); err == nil {
		br := bufio.NewReader(c)
		resp, rerr := http.ReadResponse(br, nil)
		if rerr == nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			if resp.StatusCode == http.StatusOK {
				_ = c.SetDeadline(time.Time{})
				return &bufferedConn{Conn: c, br: br}, nil
			}
		}
	}
	_ = c.Close()

	// Fallback to SOCKS5 handshake if upstream is SOCKS5-only (e.g. 10808)
	return dialSOCKS5Tunnel(upstreamAddr, host, port)
}

func dialSOCKS5Tunnel(upstreamAddr, host, port string) (net.Conn, error) {
	pNum, err := strconv.Atoi(port)
	if err != nil || pNum <= 0 || pNum > 65535 {
		return nil, errors.New("invalid target port")
	}

	c, err := net.DialTimeout("tcp", upstreamAddr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(8 * time.Second))

	if _, err := c.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = c.Close()
		return nil, err
	}
	var greet [2]byte
	if _, err := io.ReadFull(c, greet[:]); err != nil || greet[0] != 0x05 || greet[1] != 0x00 {
		_ = c.Close()
		return nil, errors.New("upstream socks5 greeting failed")
	}

	var req []byte
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append([]byte{0x05, 0x01, 0x00, 0x01}, ip4...)
		} else {
			req = append([]byte{0x05, 0x01, 0x00, 0x04}, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			_ = c.Close()
			return nil, errors.New("domain too long")
		}
		req = make([]byte, 0, 7+len(host))
		req = append(req, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
		req = append(req, []byte(host)...)
	}
	var pb [2]byte
	binary.BigEndian.PutUint16(pb[:], uint16(pNum))
	req = append(req, pb[:]...)

	if _, err := c.Write(req); err != nil {
		_ = c.Close()
		return nil, err
	}

	var rep [4]byte
	if _, err := io.ReadFull(c, rep[:]); err != nil || rep[1] != 0x00 {
		_ = c.Close()
		return nil, errors.New("upstream socks5 connect rejected")
	}

	var skip int
	switch rep[3] {
	case 0x01:
		skip = 4 + 2
	case 0x03:
		var dl [1]byte
		if _, err := io.ReadFull(c, dl[:]); err != nil {
			_ = c.Close()
			return nil, err
		}
		skip = int(dl[0]) + 2
	case 0x04:
		skip = 16 + 2
	}
	if skip > 0 {
		trash := make([]byte, skip)
		if _, err := io.ReadFull(c, trash); err != nil {
			_ = c.Close()
			return nil, err
		}
	}

	_ = c.SetDeadline(time.Time{})
	return c, nil
}

type bufferedConn struct {
	net.Conn
	br *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) {
	if b.br != nil && b.br.Buffered() > 0 {
		return b.br.Read(p)
	}
	return b.Conn.Read(p)
}

type countingWriter struct {
	w   io.Writer
	add func(int64)
}

func (cw *countingWriter) Write(p []byte) (int, error) {
	n, err := cw.w.Write(p)
	if n > 0 && cw.add != nil {
		cw.add(int64(n))
	}
	return n, err
}

func relayBidirectional(client, remote net.Conn, h *tracker.Handle, onRemoteData func()) {
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		buf := make([]byte, 32*1024)
		_, _ = io.CopyBuffer(&countingWriter{w: remote, add: h.AddUp}, client, buf)
		closeWrite(remote)
	}()

	go func() {
		defer wg.Done()
		var notified atomic.Bool
		addDown := h.AddDown
		if onRemoteData != nil {
			addDown = func(n int64) {
				h.AddDown(n)
				if n > 0 && notified.CompareAndSwap(false, true) {
					onRemoteData()
				}
			}
		}
		buf := make([]byte, 32*1024)
		_, _ = io.CopyBuffer(&countingWriter{w: client, add: addDown}, remote, buf)
		closeWrite(client)
	}()

	wg.Wait()
}

func closeWrite(c net.Conn) {
	type closeWriter interface {
		CloseWrite() error
	}
	if cw, ok := c.(closeWriter); ok {
		_ = cw.CloseWrite()
	} else {
		_ = c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	}
}

func readExact(r io.Reader, n int) ([]byte, error) {
	if n == 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

func splitHostDefaultPort(addr, defPort string) (string, string) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", defPort
	}
	if h, p, err := net.SplitHostPort(addr); err == nil {
		if p == "" {
			p = defPort
		}
		return strings.Trim(h, "[]"), p
	}
	return strings.Trim(addr, "[]"), defPort
}
