package mitm

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGenerateCA(t *testing.T) {
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}
	if ca.Certificate == nil {
		t.Fatal("CA certificate is nil")
	}
	if !ca.Certificate.IsCA {
		t.Fatal("certificate is not a CA")
	}
	if len(ca.CertPEM) == 0 {
		t.Fatal("CA cert PEM is empty")
	}
	if len(ca.KeyPEM) == 0 {
		t.Fatal("CA key PEM is empty")
	}
	if ca.Certificate.NotAfter.Before(time.Now().Add(23 * time.Hour)) {
		t.Fatal("CA should be valid for ~24 hours")
	}
}

func TestCertForger(t *testing.T) {
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}

	forger := NewCertForger(ca)

	cert1, err := forger.ForgeForHost("example.com")
	if err != nil {
		t.Fatalf("ForgeForHost: %v", err)
	}
	if cert1 == nil {
		t.Fatal("forged cert is nil")
	}

	leaf, err := x509.ParseCertificate(cert1.Certificate[0])
	if err != nil {
		t.Fatalf("parse forged cert: %v", err)
	}
	if leaf.Subject.CommonName != "example.com" {
		t.Fatalf("CN = %q, want example.com", leaf.Subject.CommonName)
	}

	pool := x509.NewCertPool()
	pool.AddCert(ca.Certificate)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool}); err != nil {
		t.Fatalf("forged cert not trusted by CA: %v", err)
	}

	// Cache hit
	cert2, err := forger.ForgeForHost("example.com")
	if err != nil {
		t.Fatalf("ForgeForHost cached: %v", err)
	}
	if cert1 != cert2 {
		t.Fatal("expected cached cert to be same pointer")
	}
}

func TestCertForgerIPAddress(t *testing.T) {
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}

	forger := NewCertForger(ca)
	cert, err := forger.ForgeForHost("127.0.0.1")
	if err != nil {
		t.Fatalf("ForgeForHost IP: %v", err)
	}

	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatalf("parse forged cert: %v", err)
	}
	if len(leaf.IPAddresses) == 0 {
		t.Fatal("expected IP SAN in forged cert")
	}

	pool := x509.NewCertPool()
	pool.AddCert(ca.Certificate)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool}); err != nil {
		t.Fatalf("IP forged cert not trusted by CA: %v", err)
	}
}

func TestMITMProxyHTTPConnect(t *testing.T) {
	// Use a plain HTTP backend to avoid the TLS trust chain issue with httptest.TLSServer
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"message":"hello from backend","path":"%s"}`, r.URL.Path)
	}))
	defer backend.Close()

	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}

	var captured []CapturedEvent
	var mu sync.Mutex

	proxy := NewProxy(ProxyConfig{
		CA:         ca,
		ListenAddr: "127.0.0.1:0",
		OnEvent: func(event CapturedEvent) {
			mu.Lock()
			captured = append(captured, event)
			mu.Unlock()
		},
	})

	if err := proxy.Start(); err != nil {
		t.Fatalf("proxy start: %v", err)
	}
	defer proxy.Stop()


	// Directly test via raw TCP: send an HTTP request through the proxy
	proxyConn, err := net.DialTimeout("tcp", proxy.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer proxyConn.Close()

	// For plain HTTP, just send the request with absolute URI
	backendURL := backend.URL + "/test"
	reqStr := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n",
		backendURL, strings.TrimPrefix(backend.URL, "http://"))
	proxyConn.Write([]byte(reqStr))

	proxyConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	respBytes, err := io.ReadAll(proxyConn)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	respStr := string(respBytes)

	if !strings.Contains(respStr, "hello from backend") {
		t.Fatalf("unexpected response: %s", respStr)
	}

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	eventCount := len(captured)
	foundRequest := false
	foundResponse := false
	for _, e := range captured {
		if e.Phase == "request" && e.Layer == "mitm" {
			foundRequest = true
		}
		if e.Phase == "response" && e.Layer == "mitm" {
			foundResponse = true
		}
	}
	mu.Unlock()

	if eventCount == 0 {
		t.Fatal("expected captured events from proxy")
	}
	if !foundRequest {
		t.Fatal("no request event captured")
	}
	if !foundResponse {
		t.Fatal("no response event captured")
	}
}

func TestMITMProxyCONNECTTunnel(t *testing.T) {
	// Start a plain HTTPS server whose cert we control
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}

	var captured []CapturedEvent
	var mu sync.Mutex

	proxy := NewProxy(ProxyConfig{
		CA:         ca,
		ListenAddr: "127.0.0.1:0",
		OnEvent: func(event CapturedEvent) {
			mu.Lock()
			captured = append(captured, event)
			mu.Unlock()
		},
	})

	if err := proxy.Start(); err != nil {
		t.Fatalf("proxy start: %v", err)
	}
	defer proxy.Stop()

	// Connect to proxy and issue CONNECT to an arbitrary hostname
	conn, err := net.DialTimeout("tcp", proxy.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()

	// CONNECT to a host we own a forged cert for
	fmt.Fprintf(conn, "CONNECT example.test:443 HTTP/1.1\r\nHost: example.test:443\r\n\r\n")

	buf := make([]byte, 4096)
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	response := string(buf[:n])
	if !strings.Contains(response, "200") {
		t.Fatalf("expected 200 Connection Established, got: %s", response)
	}

	// TLS handshake using our MITM CA as trust root
	caPool := x509.NewCertPool()
	caPool.AddCert(ca.Certificate)

	tlsConn := tls.Client(conn, &tls.Config{
		RootCAs:    caPool,
		ServerName: "example.test",
	})
	if err := tlsConn.Handshake(); err != nil {
		t.Fatalf("TLS handshake: %v", err)
	}

	// Verify the presented cert chain
	state := tlsConn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		t.Fatal("no peer certificates")
	}
	if state.PeerCertificates[0].Subject.CommonName != "example.test" {
		t.Fatalf("CN = %q, want example.test", state.PeerCertificates[0].Subject.CommonName)
	}

	// Send a request (it will fail to connect to example.test:443 but the MITM tunnel works)
	fmt.Fprintf(tlsConn, "GET /api HTTP/1.1\r\nHost: example.test\r\nConnection: close\r\n\r\n")

	tlsConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	respBytes, _ := io.ReadAll(tlsConn)
	_ = respBytes // The backend will fail (example.test doesn't resolve), but the tunnel was established

	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	foundReq := false
	for _, e := range captured {
		if e.Phase == "request" && e.Layer == "mitm" {
			foundReq = true
		}
	}
	mu.Unlock()

	if !foundReq {
		t.Fatal("CONNECT tunnel did not capture request event")
	}
}

func TestMergeCACertBundle(t *testing.T) {
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}

	bundlePath, err := MergeCACertBundle(ca.CertPEM)
	if err != nil {
		t.Skipf("MergeCACertBundle: %v (may not have system CAs)", err)
	}

	if bundlePath == "" {
		t.Fatal("bundle path is empty")
	}

	data, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	if !strings.Contains(string(data), string(ca.CertPEM)) {
		t.Fatal("bundle does not contain MITM CA cert")
	}
}
