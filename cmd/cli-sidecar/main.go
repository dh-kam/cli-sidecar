package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dh-kam/refutils/flagsbinder"
	"github.com/spf13/cobra"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/config"
	"github.com/Bhattisahb121/cli-sidecar/internal/mitm"
	"github.com/Bhattisahb121/cli-sidecar/internal/server"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
)

const version = "v0.1.0"

// ServerOpts holds CLI flag values that can override config file settings.
type ServerOpts struct {
	Config      string `flag:"config"       env:"CLI_SIDECAR_CONFIG"`
	Host        string `flag:"host"         env:"CLI_SIDECAR_HOST"`
	Port        int    `flag:"port"         env:"CLI_SIDECAR_PORT"`
	AuthToken   string `flag:"auth-token"   env:"CLI_SIDECAR_AUTH_TOKEN"`
	EnableProxy bool   `flag:"enable-proxy" env:"CLI_SIDECAR_ENABLE_PROXY"`
	ProxyPort   int    `flag:"proxy-port"   env:"CLI_SIDECAR_PROXY_PORT"`
}

func main() {
	var opts ServerOpts

	flagsBinder := flagsbinder.NewViperCobraFlagsBinder().
		StringP("config", "c", "", "Path to config file (default: ~/.config/cli-sidecar/config.json)").
		StringP("host", "H", "", "Bind address (overrides config)").
		IntP("port", "p", 0, "Listen port (overrides config)").
		String("auth-token", "", "Bearer token for authentication (overrides config)").
		Bool("enable-proxy", false, "Enable MITM proxy for CLI tool HTTP traffic capture").
		Int("proxy-port", 8831, "MITM proxy listen port")

	rootCmd := &cobra.Command{
		Use:           "cli-sidecar",
		Short:         "Web-to-CLI bridge for AI coding assistants",
		Long:          "cli-sidecar receives web requests, forwards them to CLI tools (Claude, Codex, Gemini, etc.), and returns the output as HTTP responses.",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return flagsBinder.BindAndStoreCommandTarget(cmd, &opts, args...)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServer(&opts)
		},
	}

	flagsBinder.SetTo(rootCmd.PersistentFlags())

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Create a default config file",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(&opts)
		},
	}

	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "Show version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("cli-sidecar %s\n", version)
		},
	}

	rootCmd.AddCommand(initCmd, versionCmd)

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runServer(opts *ServerOpts) error {
	cfgPath := opts.Config
	if cfgPath == "" {
		cfgPath = config.DefaultConfigPath()
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// CLI flags override config file values
	if opts.Host != "" {
		cfg.Host = opts.Host
	}
	if opts.Port != 0 {
		cfg.Port = opts.Port
	}
	if opts.AuthToken != "" {
		cfg.AuthToken = opts.AuthToken
	}

	if cfg.Host != "127.0.0.1" && cfg.Host != "localhost" && cfg.Host != "::1" {
		log.Printf("WARNING: binding to %s exposes local CLI execution over the network; use only on trusted networks", cfg.Host)
	}

	registry := adapter.NewRegistry(cfg.Tools)

	// Start MITM event forwarding for adapters with embedded proxies
	startMITMEventForwarders := func(srv interface{ AddMITMEvent(mitm.CapturedEvent) }) {
		for _, name := range registry.List() {
			a, _ := registry.Get(name)
			if ma, ok := a.(*adapter.MitmAdapter); ok {
				go func(ma *adapter.MitmAdapter) {
					for event := range ma.Events() {
						srv.AddMITMEvent(event)
					}
				}(ma)
			}
		}
	}

	log.Printf("Registered tools: %v", registry.List())
	log.Printf("Available tools: %v", registry.ListAvailable())

	sessionMgr := session.NewManagerWithTTL(registry, time.Duration(cfg.SessionTTLSeconds)*time.Second)
	cleanupCtx, stopCleanup := context.WithCancel(context.Background())
	defer stopCleanup()
	sessionMgr.StartCleanup(cleanupCtx, time.Minute)

	srv := server.NewGinServerWithOptions(registry, sessionMgr, cfg.Host, cfg.Port, server.Options{
		AuthToken:             cfg.AuthToken,
		MaxRequestBytes:       cfg.MaxRequestBytes,
		MaxPromptBytes:        cfg.MaxPromptBytes,
		MaxConcurrentRuns:     cfg.MaxConcurrentRuns,
		MaxHookEvents:         cfg.MaxHookEvents,
		ToolSelectionStrategy: cfg.ToolSelectionStrategy,
		ModelServiceMap:       cfg.ModelServiceMap,
	})

	startMITMEventForwarders(srv)

	// Start MITM proxy if enabled (standalone mode for testing)
	var mitmProxy *mitm.Proxy
	if opts.EnableProxy {
		ca, err := mitm.GenerateCA()
		if err != nil {
			return fmt.Errorf("failed to generate MITM CA: %w", err)
		}

		bundlePath, err := mitm.MergeCACertBundle(ca.CertPEM)
		if err != nil {
			log.Printf("WARNING: could not merge CA bundle: %v (MITM may not work with rustls clients)", err)
		}

		proxyAddr := fmt.Sprintf("127.0.0.1:%d", opts.ProxyPort)
		mitmProxy = mitm.NewProxy(mitm.ProxyConfig{
			CA:         ca,
			ListenAddr: proxyAddr,
			OnEvent: func(event mitm.CapturedEvent) {
				log.Printf("[MITM] %s %s %s %s", event.Phase, event.Method, event.URL, event.Source)
			},
		})
		if err := mitmProxy.Start(); err != nil {
			return fmt.Errorf("failed to start MITM proxy: %w", err)
		}
		log.Printf("MITM proxy enabled on %s", mitmProxy.Addr())
		if bundlePath != "" {
			log.Printf("Set these env vars for CLI tools:")
			log.Printf("  HTTPS_PROXY=http://%s", mitmProxy.Addr())
			log.Printf("  HTTP_PROXY=http://%s", mitmProxy.Addr())
			log.Printf("  SSL_CERT_FILE=%s", bundlePath)
		}
	}

	// Graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	serverErr := make(chan error, 1)
	go func() {
		if err := srv.Start(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	var sig os.Signal
	select {
	case sig = <-sigCh:
	case err := <-serverErr:
		log.Printf("Server error: %s", err)
		sig = syscall.SIGTERM
	}
	log.Printf("Shutting down (%s)...", sig)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Shutdown error: %s", err)
	}
	registry.Shutdown()
	if mitmProxy != nil {
		mitmProxy.Stop()
	}
	return nil
}

func runInit(opts *ServerOpts) error {
	cfgPath := opts.Config
	if cfgPath == "" {
		cfgPath = config.DefaultConfigPath()
	}

	if _, err := os.Stat(cfgPath); err == nil {
		fmt.Printf("Config file already exists: %s\n", cfgPath)
		fmt.Println("Edit it to update your settings.")
		return nil
	}

	cfg := config.DefaultConfig()
	if err := config.Save(cfgPath, cfg); err != nil {
		return fmt.Errorf("failed to create config: %w", err)
	}

	fmt.Printf("Config file created: %s\n\n", cfgPath)
	fmt.Println("Default tools configured: claude, codex, gemini")
	fmt.Println("Edit the config to add custom tools or change settings.")
	fmt.Printf("\nServer will listen on %s:%d\n", cfg.Host, cfg.Port)
	return nil
}
