package mitm

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// CapturedEvent represents an intercepted HTTP request or response.
type CapturedEvent struct {
	Time      time.Time         `json:"time"`
	Source    string            `json:"source"`
	Layer     string            `json:"layer"`
	Phase     string            `json:"phase"`
	RequestID string            `json:"request_id,omitempty"`
	Method    string            `json:"method,omitempty"`
	URL       string            `json:"url,omitempty"`
	Status    int               `json:"status,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	Truncated bool              `json:"truncated,omitempty"`
}

// EventHandler is a callback for captured traffic events.
type EventHandler func(event CapturedEvent)

// Proxy is a MITM proxy that intercepts HTTPS traffic via HTTP CONNECT.
type Proxy struct {
	listener     net.Listener
	forger       *CertForger
	onEvent      EventHandler
	addr         string
	maxBodyBytes int
	wg           sync.WaitGroup
	done         chan struct{}
	transport    *http.Transport
}

// ProxyConfig holds configuration for the MITM proxy.
type ProxyConfig struct {
	CA           *CA
	ListenAddr   string
	OnEvent      EventHandler
	MaxBodyBytes int
}

// NewProxy creates a new MITM proxy but does not start listening.
func NewProxy(cfg ProxyConfig) *Proxy {
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 64 * 1024
	}
	if cfg.OnEvent == nil {
		cfg.OnEvent = func(CapturedEvent) {}
	}
	return &Proxy{
		forger:       NewCertForger(cfg.CA),
		onEvent:      cfg.OnEvent,
		addr:         cfg.ListenAddr,
		maxBodyBytes: cfg.MaxBodyBytes,
		done:         make(chan struct{}),
		transport: &http.Transport{
			TLSClientConfig: &tls.Config{},
			IdleConnTimeout: 90 * time.Second,
			MaxIdleConns:    100,
		},
	}
}

// Start begins listening and serving proxy connections.
func (p *Proxy) Start() error {
	ln, err := net.Listen("tcp", p.addr)
	if err != nil {
		return fmt.Errorf("mitm proxy listen: %w", err)
	}
	p.listener = ln
	log.Printf("MITM proxy listening on %s", ln.Addr().String())

	go p.serve()
	return nil
}

// Addr returns the listener address (useful when using port 0).
func (p *Proxy) Addr() string {
	if p.listener == nil {
		return ""
	}
	return p.listener.Addr().String()
}

// Stop gracefully shuts down the proxy.
func (p *Proxy) Stop() {
	close(p.done)
	if p.listener != nil {
		p.listener.Close()
	}
	p.wg.Wait()
}

func (p *Proxy) serve() {
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			select {
			case <-p.done:
				return
			default:
				log.Printf("mitm proxy accept: %v", err)
				continue
			}
		}
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.handleConnection(conn)
		}()
	}
}

func (p *Proxy) handleConnection(clientConn net.Conn) {
	defer clientConn.Close()

	br := bufio.NewReader(clientConn)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}

	if req.Method == http.MethodConnect {
		p.handleConnect(clientConn, req)
	} else {
		p.handleHTTP(clientConn, req)
	}
}

func (p *Proxy) handleConnect(clientConn net.Conn, req *http.Request) {
	host := req.Host
	if !strings.Contains(host, ":") {
		host += ":443"
	}
	hostname := strings.Split(host, ":")[0]

	// Respond 200 to complete the CONNECT tunnel
	clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	// Get a forged TLS certificate for the target host
	cert, err := p.forger.ForgeForHost(hostname)
	if err != nil {
		log.Printf("mitm forge cert for %s: %v", hostname, err)
		return
	}

	// TLS handshake with the client using our forged cert
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{*cert},
	}
	clientTLS := tls.Server(clientConn, tlsConfig)
	if err := clientTLS.Handshake(); err != nil {
		log.Printf("mitm client TLS handshake for %s: %v", hostname, err)
		return
	}
	defer clientTLS.Close()

	// Read the actual HTTP request from the TLS-wrapped connection
	clientBR := bufio.NewReader(clientTLS)
	for {
		innerReq, err := http.ReadRequest(clientBR)
		if err != nil {
			return
		}
		innerReq.URL.Scheme = "https"
		innerReq.URL.Host = req.Host
		innerReq.RequestURI = ""

		p.proxyRequest(clientTLS, innerReq, hostname)
	}
}

func (p *Proxy) handleHTTP(clientConn net.Conn, req *http.Request) {
	req.RequestURI = ""
	if req.URL.Scheme == "" {
		req.URL.Scheme = "http"
	}
	if req.URL.Host == "" {
		req.URL.Host = req.Host
	}
	hostname := strings.Split(req.Host, ":")[0]
	p.proxyRequest(clientConn, req, hostname)
}

func (p *Proxy) proxyRequest(clientWriter io.Writer, req *http.Request, source string) {
	requestID := fmt.Sprintf("mitm-%d", time.Now().UnixNano())

	// Capture request
	reqHeaders := flattenHeaders(req.Header)
	reqBody := ""
	if req.Body != nil {
		bodyBytes, truncated := readLimitedBody(req.Body, p.maxBodyBytes)
		reqBody = string(bodyBytes)
		// Reconstruct body for forwarding
		req.Body = io.NopCloser(strings.NewReader(reqBody))
		if truncated {
			req.ContentLength = int64(len(reqBody))
		}
		p.onEvent(CapturedEvent{
			Time:      time.Now().UTC(),
			Source:    source,
			Layer:     "mitm",
			Phase:     "request",
			RequestID: requestID,
			Method:    req.Method,
			URL:       req.URL.String(),
			Headers:   reqHeaders,
			Body:      reqBody,
			Truncated: truncated,
		})
	} else {
		p.onEvent(CapturedEvent{
			Time:      time.Now().UTC(),
			Source:    source,
			Layer:     "mitm",
			Phase:     "request",
			RequestID: requestID,
			Method:    req.Method,
			URL:       req.URL.String(),
			Headers:   reqHeaders,
		})
	}

	// Forward request to the real server
	resp, err := p.transport.RoundTrip(req)
	if err != nil {
		log.Printf("mitm forward to %s: %v", req.URL.Host, err)
		errMsg := "upstream connection failed"
		errResp := fmt.Sprintf("HTTP/1.1 502 Bad Gateway\r\nContent-Length: %d\r\n\r\n%s", len(errMsg), errMsg)
		clientWriter.Write([]byte(errResp))
		return
	}
	defer resp.Body.Close()

	// Capture response headers
	respHeaders := flattenHeaders(resp.Header)
	p.onEvent(CapturedEvent{
		Time:      time.Now().UTC(),
		Source:    source,
		Layer:     "mitm",
		Phase:     "response",
		RequestID: requestID,
		Status:    resp.StatusCode,
		URL:       req.URL.String(),
		Headers:   respHeaders,
	})

	// Write response back to client, streaming the body through
	var respLine strings.Builder
	respLine.WriteString(fmt.Sprintf("HTTP/%d.%d %d %s\r\n", resp.ProtoMajor, resp.ProtoMinor, resp.StatusCode, http.StatusText(resp.StatusCode)))
	for key, vals := range resp.Header {
		for _, val := range vals {
			respLine.WriteString(fmt.Sprintf("%s: %s\r\n", key, val))
		}
	}
	respLine.WriteString("\r\n")
	clientWriter.Write([]byte(respLine.String()))

	// Stream body through to client
	io.Copy(clientWriter, io.LimitReader(resp.Body, int64(p.maxBodyBytes)))
}

func flattenHeaders(h http.Header) map[string]string {
	flat := make(map[string]string, len(h))
	for key, vals := range h {
		flat[key] = strings.Join(vals, ", ")
	}
	return flat
}

func readLimitedBody(body io.ReadCloser, maxBytes int) ([]byte, bool) {
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, int64(maxBytes+1)))
	if len(data) > maxBytes {
		return data[:maxBytes], true
	}
	if err != nil {
		return data, false
	}
	return data, false
}

// ToJSON serializes a CapturedEvent to JSON bytes.
func (e CapturedEvent) ToJSON() []byte {
	data, _ := json.Marshal(e)
	return data
}
