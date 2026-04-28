package mitm

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"runtime"
	"strings"
	"time"
)

// CA holds a generated certificate authority for MITM interception.
type CA struct {
	Certificate *x509.Certificate
	PrivateKey  *ecdsa.PrivateKey
	CertPEM     []byte
	KeyPEM      []byte
}

// GenerateCA creates a short-lived ECDSA P-256 CA certificate and key pair
// suitable for MITM proxying. The CA is valid for 24 hours.
func GenerateCA() (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate CA key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"cli-sidecar MITM CA"},
			CommonName:   "cli-sidecar MITM CA",
		},
		NotBefore:             time.Now().Add(-1 * time.Minute),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create CA certificate: %w", err)
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, fmt.Errorf("parse CA certificate: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal CA key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	return &CA{
		Certificate: cert,
		PrivateKey:  key,
		CertPEM:     certPEM,
		KeyPEM:      keyPEM,
	}, nil
}

// MergeCACertBundle creates a unique temporary PEM file that contains both the
// system CA certificates and the provided MITM CA certificate. This is required
// because rustls-native-certs treats SSL_CERT_FILE as a complete replacement for
// the system trust store, not an addition.
//
// The caller is responsible for removing the returned path when no longer needed
// (e.g. via os.Remove).
func MergeCACertBundle(mitmCACertPEM []byte) (string, error) {
	systemCerts, err := loadSystemCACerts()
	if err != nil {
		return "", fmt.Errorf("load system CA certs: %w", err)
	}

	f, err := os.CreateTemp("", "cli-sidecar-ca-bundle-*.pem")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	bundlePath := f.Name()

	var bundle []byte
	bundle = append(bundle, systemCerts...)
	if len(bundle) > 0 && !strings.HasSuffix(string(bundle), "\n") {
		bundle = append(bundle, '\n')
	}
	bundle = append(bundle, mitmCACertPEM...)

	if _, err := f.Write(bundle); err != nil {
		f.Close()
		os.Remove(bundlePath)
		return "", fmt.Errorf("write CA bundle: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(bundlePath)
		return "", fmt.Errorf("close CA bundle file: %w", err)
	}

	return bundlePath, nil
}

// loadSystemCACerts reads the system CA certificate bundle.
func loadSystemCACerts() ([]byte, error) {
	candidates := systemCACertPaths()
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			return data, nil
		}
	}
	return nil, fmt.Errorf("no system CA bundle found (searched %v)", candidates)
}

// systemCACertPaths returns platform-specific paths to system CA bundles.
func systemCACertPaths() []string {
	if p := os.Getenv("SSL_CERT_FILE"); p != "" {
		return []string{p}
	}

	switch runtime.GOOS {
	case "linux":
		return []string{
			"/etc/ssl/certs/ca-certificates.crt",     // Debian/Ubuntu
			"/etc/pki/tls/certs/ca-bundle.crt",       // RHEL/CentOS
			"/etc/ssl/ca-bundle.pem",                  // openSUSE
			"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", // Fedora
			"/etc/ssl/cert.pem",                       // Alpine
		}
	case "darwin":
		return []string{
			"/etc/ssl/cert.pem",
			"/usr/local/etc/openssl/cert.pem",
		}
	default:
		return []string{"/etc/ssl/cert.pem"}
	}
}
