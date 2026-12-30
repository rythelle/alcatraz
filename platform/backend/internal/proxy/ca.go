package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type CA struct {
	cert     *x509.Certificate
	privKey  *ecdsa.PrivateKey
	certPEM  []byte
	keyPEM   []byte
	tlsCert  tls.Certificate
	certPath string
	keyPath  string

	// leaf certificates per host, reused until an hour before they expire
	// instead of minting a new key on every CONNECT.
	leafMu sync.Mutex
	leaves map[string]*tls.Certificate
}

// NewCA keeps the CA certificate and key in the same directory.
func NewCA(certDir string) (*CA, error) {
	return NewCAWithKeyDir(certDir, certDir)
}

// NewCAWithKeyDir keeps the key apart from the certificate. The certificate
// directory is shared with the sandbox (its tools must trust the CA); the key
// must not be, since whoever holds it can impersonate any site to them.
func NewCAWithKeyDir(certDir, keyDir string) (*CA, error) {
	ca := &CA{
		certPath: filepath.Join(certDir, "ca-cert.pem"),
		keyPath:  filepath.Join(keyDir, "ca-key.pem"),
	}
	if keyDir != certDir {
		if err := moveLegacyKey(filepath.Join(certDir, "ca-key.pem"), ca.keyPath); err != nil {
			return nil, fmt.Errorf("ca: %w", err)
		}
	}

	if err := ca.loadOrGenerate(); err != nil {
		return nil, fmt.Errorf("ca: %w", err)
	}

	return ca, nil
}

// moveLegacyKey moves a key older versions wrote next to the certificate into
// the private directory, then deletes it from the shared one.
func moveLegacyKey(legacy, dest string) error {
	data, err := os.ReadFile(legacy)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read legacy key: %w", err)
	}
	if _, err := os.Stat(dest); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return fmt.Errorf("mkdir: %w", err)
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			return fmt.Errorf("write key: %w", err)
		}
	}
	if err := os.Remove(legacy); err != nil {
		return fmt.Errorf("remove legacy key: %w", err)
	}
	return nil
}

func (ca *CA) loadOrGenerate() error {
	_, certErr := os.Stat(ca.certPath)
	_, keyErr := os.Stat(ca.keyPath)
	if certErr == nil && keyErr == nil {
		return ca.load()
	}
	return ca.generate()
}

func (ca *CA) load() error {
	certPEM, err := os.ReadFile(ca.certPath)
	if err != nil {
		return fmt.Errorf("read cert: %w", err)
	}
	keyPEM, err := os.ReadFile(ca.keyPath)
	if err != nil {
		return fmt.Errorf("read key: %w", err)
	}

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("parse keypair: %w", err)
	}

	cert, err := x509.ParseCertificate(tlsCert.Certificate[0])
	if err != nil {
		return fmt.Errorf("parse cert: %w", err)
	}

	key, ok := tlsCert.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		return fmt.Errorf("CA key in %s is not ECDSA; delete the CA files to regenerate", ca.keyPath)
	}
	ca.cert = cert
	ca.privKey = key
	ca.certPEM = certPEM
	ca.keyPEM = keyPEM
	ca.tlsCert = tlsCert
	return nil
}

func (ca *CA) generate() error {
	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return fmt.Errorf("generate serial: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   "Alcatraz Guard CA",
			Organization: []string{"Alcatraz"},
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &privKey.PublicKey, privKey)
	if err != nil {
		return fmt.Errorf("create cert: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyDER, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		return fmt.Errorf("marshal key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("keypair: %w", err)
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return fmt.Errorf("parse cert: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(ca.certPath), 0o755); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}

	if err := os.WriteFile(ca.certPath, certPEM, 0o644); err != nil {
		return fmt.Errorf("write cert: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(ca.keyPath), 0o700); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	if err := os.WriteFile(ca.keyPath, keyPEM, 0o600); err != nil {
		return fmt.Errorf("write key: %w", err)
	}

	ca.cert = cert
	ca.privKey = privKey
	ca.certPEM = certPEM
	ca.keyPEM = keyPEM
	ca.tlsCert = tlsCert
	return nil
}

// GenerateCertForHost returns a leaf certificate for host signed by the CA,
// cached per host.
func (ca *CA) GenerateCertForHost(host string) (*tls.Certificate, error) {
	// Strip port if present — DNSNames must be bare hostnames for TLS verification.
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ca.leafMu.Lock()
	defer ca.leafMu.Unlock()
	if c, ok := ca.leaves[host]; ok && time.Until(c.Leaf.NotAfter) > time.Hour {
		return c, nil
	}
	c, err := ca.mintLeaf(host)
	if err != nil {
		return nil, err
	}
	if ca.leaves == nil || len(ca.leaves) > 4096 {
		ca.leaves = make(map[string]*tls.Certificate)
	}
	ca.leaves[host] = c
	return c, nil
}

func (ca *CA) mintLeaf(host string) (*tls.Certificate, error) {

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("serial: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: host,
		},
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{host},
	}

	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("gen key: %w", err)
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &privKey.PublicKey, ca.privKey)
	if err != nil {
		return nil, fmt.Errorf("create cert: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyDER, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		return nil, fmt.Errorf("marshal key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("keypair: %w", err)
	}
	if tlsCert.Leaf == nil {
		if tlsCert.Leaf, err = x509.ParseCertificate(tlsCert.Certificate[0]); err != nil {
			return nil, fmt.Errorf("parse leaf: %w", err)
		}
	}

	return &tlsCert, nil
}

func (ca *CA) CertPEM() []byte {
	return ca.certPEM
}
