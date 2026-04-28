package adapter

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
	"github.com/Bhattisahb121/cli-sidecar/internal/mitm"
)

// MitmAdapter wraps a GenericAdapter and routes the CLI tool's HTTPS traffic
// through an internal MITM proxy for traffic interception.
type MitmAdapter struct {
	inner      *GenericAdapter
	proxy      *mitm.Proxy
	ca         *mitm.CA
	events     chan mitm.CapturedEvent
	cfg        config.ToolConfig
	bundlePath string
	closeOnce  sync.Once
}

// NewMitmAdapter creates an adapter that intercepts CLI tool HTTPS traffic
// via an embedded MITM proxy. The proxy starts immediately on a random port.
func NewMitmAdapter(cfg config.ToolConfig) (*MitmAdapter, error) {
	ca, err := mitm.GenerateCA()
	if err != nil {
		return nil, fmt.Errorf("mitm adapter %q: generate CA: %w", cfg.Name, err)
	}

	bundlePath, err := mitm.MergeCACertBundle(ca.CertPEM)
	if err != nil {
		log.Printf("WARNING: mitm adapter %q: could not merge CA bundle: %v", cfg.Name, err)
	}

	events := make(chan mitm.CapturedEvent, 256)
	proxy := mitm.NewProxy(mitm.ProxyConfig{
		CA:         ca,
		ListenAddr: "127.0.0.1:0",
		OnEvent: func(e mitm.CapturedEvent) {
			select {
			case events <- e:
			default:
			}
		},
		MaxBodyBytes: 64 * 1024,
	})
	if err := proxy.Start(); err != nil {
		return nil, fmt.Errorf("mitm adapter %q: start proxy: %w", cfg.Name, err)
	}

	env := make(map[string]string, len(cfg.Env)+3)
	for k, v := range cfg.Env {
		env[k] = v
	}
	proxyAddr := proxy.Addr()
	env["HTTPS_PROXY"] = fmt.Sprintf("http://%s", proxyAddr)
	env["HTTP_PROXY"] = fmt.Sprintf("http://%s", proxyAddr)
	if bundlePath != "" {
		env["SSL_CERT_FILE"] = bundlePath
	}
	cfg.Env = env

	log.Printf("MITM adapter %q: proxy on %s, SSL_CERT_FILE=%s", cfg.Name, proxyAddr, bundlePath)

	inner := NewGenericAdapter(cfg)

	return &MitmAdapter{
		inner:      inner,
		proxy:      proxy,
		ca:         ca,
		events:     events,
		cfg:        cfg,
		bundlePath: bundlePath,
	}, nil
}

func (a *MitmAdapter) Name() string       { return a.cfg.Name }
func (a *MitmAdapter) Available() bool     { return a.inner.Available() }

func (a *MitmAdapter) Execute(ctx context.Context, prompt string) (*Response, error) {
	return a.inner.Execute(ctx, prompt)
}

func (a *MitmAdapter) Stream(ctx context.Context, prompt string) (<-chan StreamChunk, error) {
	return a.inner.Stream(ctx, prompt)
}

// Close stops the internal MITM proxy and cleans up the CA bundle temp file.
// It is safe to call Close multiple times.
func (a *MitmAdapter) Close() error {
	a.closeOnce.Do(func() {
		a.proxy.Stop()
		close(a.events)
		if a.bundlePath != "" {
			os.Remove(a.bundlePath)
		}
	})
	return nil
}

// Events returns a read-only channel of captured MITM traffic events.
func (a *MitmAdapter) Events() <-chan mitm.CapturedEvent {
	return a.events
}
