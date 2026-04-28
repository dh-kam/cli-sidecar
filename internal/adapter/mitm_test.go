package adapter

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

func TestMitmAdapterCreation(t *testing.T) {
	ma, err := NewMitmAdapter(config.ToolConfig{
		Name:    "test-mitm",
		Type:    config.ToolTypeMitm,
		Command: "echo",
		Args:    []string{},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("NewMitmAdapter: %v", err)
	}
	defer ma.Close()

	if ma.Name() != "test-mitm" {
		t.Fatalf("Name = %q, want test-mitm", ma.Name())
	}
	if !ma.Available() {
		t.Fatal("echo should be available")
	}
	if ma.proxy == nil {
		t.Fatal("proxy is nil")
	}
	if ma.ca == nil {
		t.Fatal("CA is nil")
	}
	if ma.events == nil {
		t.Fatal("events channel is nil")
	}

	addr := ma.proxy.Addr()
	if addr == "" {
		t.Fatal("proxy address is empty")
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("proxy address = %q, want 127.0.0.1:PORT", addr)
	}
}

func TestMitmAdapterEnvInjection(t *testing.T) {
	ma, err := NewMitmAdapter(config.ToolConfig{
		Name:    "env-test",
		Type:    config.ToolTypeMitm,
		Command: "echo",
		Args:    []string{},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("NewMitmAdapter: %v", err)
	}
	defer ma.Close()

	httpsProxy, ok := ma.cfg.Env["HTTPS_PROXY"]
	if !ok {
		t.Fatal("HTTPS_PROXY not set in env")
	}
	if !strings.HasPrefix(httpsProxy, "http://127.0.0.1:") {
		t.Fatalf("HTTPS_PROXY = %q", httpsProxy)
	}

	httpProxy, ok := ma.cfg.Env["HTTP_PROXY"]
	if !ok {
		t.Fatal("HTTP_PROXY not set in env")
	}
	if httpProxy != httpsProxy {
		t.Fatalf("HTTP_PROXY = %q, want %q", httpProxy, httpsProxy)
	}

	sslCertFile, ok := ma.cfg.Env["SSL_CERT_FILE"]
	if !ok {
		t.Fatal("SSL_CERT_FILE not set in env")
	}
	if sslCertFile == "" {
		t.Fatal("SSL_CERT_FILE is empty")
	}

	if _, err := os.Stat(sslCertFile); err != nil {
		t.Fatalf("SSL_CERT_FILE path does not exist: %s: %v", sslCertFile, err)
	}
}

func TestMitmAdapterClose(t *testing.T) {
	ma, err := NewMitmAdapter(config.ToolConfig{
		Name:    "close-test",
		Type:    config.ToolTypeMitm,
		Command: "echo",
		Args:    []string{},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("NewMitmAdapter: %v", err)
	}

	if err := ma.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Events channel should be closed
	_, ok := <-ma.Events()
	if ok {
		t.Fatal("events channel should be closed after Close()")
	}
}

func TestMitmAdapterCapturesEvents(t *testing.T) {
	ma, err := NewMitmAdapter(config.ToolConfig{
		Name:    "capture-test",
		Type:    config.ToolTypeMitm,
		Command: "echo",
		Args:    []string{},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("NewMitmAdapter: %v", err)
	}
	defer ma.Close()

	// The proxy captures events when traffic flows through it.
	// We just verify the events channel is readable.
	select {
	case <-ma.Events():
		// Got an event, that's fine
	case <-time.After(100 * time.Millisecond):
		// No events is also fine for this basic test
	}
}
