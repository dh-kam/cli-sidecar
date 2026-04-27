package mitm

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"
)

// CertForger generates TLS certificates on-the-fly for MITM interception,
// signing them with the provided CA. Certificates are cached per host to
// avoid repeated generation overhead.
type CertForger struct {
	ca    *CA
	mu    sync.RWMutex
	cache map[string]*tls.Certificate
}

// NewCertForger creates a new certificate forger backed by the given CA.
func NewCertForger(ca *CA) *CertForger {
	return &CertForger{
		ca:    ca,
		cache: make(map[string]*tls.Certificate),
	}
}

// ForgeForHost returns a TLS certificate for the given hostname, signed by the
// CA. Results are cached so repeated connections to the same host reuse the
// same certificate.
func (f *CertForger) ForgeForHost(host string) (*tls.Certificate, error) {
	f.mu.RLock()
	if cert, ok := f.cache[host]; ok {
		f.mu.RUnlock()
		return cert, nil
	}
	f.mu.RUnlock()

	cert, err := f.forgeNewCert(host)
	if err != nil {
		return nil, err
	}

	f.mu.Lock()
	f.cache[host] = cert
	f.mu.Unlock()

	return cert, nil
}

func (f *CertForger) forgeNewCert(host string) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate server key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"cli-sidecar MITM"},
			CommonName:   host,
		},
		NotBefore: time.Now().Add(-1 * time.Minute),
		NotAfter:  time.Now().Add(24 * time.Hour),
		KeyUsage:  x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
		},
	}

	if ip := net.ParseIP(host); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{host}
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, f.ca.Certificate, &key.PublicKey, f.ca.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("create server certificate: %w", err)
	}

	tlsCert := &tls.Certificate{
		Certificate: [][]byte{certDER, f.ca.Certificate.Raw},
		PrivateKey:  key,
	}
	return tlsCert, nil
}
