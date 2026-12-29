package diagnostics

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"time"

	"snail_tool/internal/storage"
)

// The temporary issuer key lives only for this request. Nothing is installed
// into the system trust store.
func issue(now time.Time, lifetime time.Duration, withCSR bool) ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	leaf := &x509.Certificate{
		Subject: pkix.Name{CommonName: Domain}, DNSNames: []string{Domain},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(lifetime),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	parent, signer, pub := leaf, key, key.Public()
	if withCSR {
		raw, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: leaf.Subject, DNSNames: leaf.DNSNames}, key)
		if err != nil {
			return nil, nil, err
		}
		csr, err := x509.ParseCertificateRequest(raw)
		if err != nil {
			return nil, nil, err
		}
		if err := csr.CheckSignature(); err != nil {
			return nil, nil, err
		}
		leaf.Subject, leaf.DNSNames, pub = csr.Subject, csr.DNSNames, csr.PublicKey
		signer, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, nil, err
		}
		issuer := &x509.Certificate{
			Subject: pkix.Name{CommonName: "ServerTool Diagnostic CA"},
			IsCA:    true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
			NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter,
		}
		rootDER, err := x509.CreateCertificate(rand.Reader, issuer, issuer, signer.Public(), signer)
		if err != nil {
			return nil, nil, err
		}
		parent, err = x509.ParseCertificate(rootDER)
		if err != nil {
			return nil, nil, err
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, parent, pub, signer)
	if err != nil {
		return nil, nil, err
	}
	if withCSR {
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, nil, err
		}
		if err := parsed.CheckSignatureFrom(parent); err != nil {
			return nil, nil, err
		}
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), nil
}

// Switch the certificate on the same TLS configuration between handshakes.
func (s Store) reload(cert, key []byte) (result error) {
	defer func() { result = errors.Join(result, s.clearDeployment()) }()
	certPath, keyPath := s.deployPaths()
	opts := storage.AtomicWriteOptions{Mode: 0600, ForceMode: true}
	oldCert, oldKey, err := issue(time.Now(), time.Hour, false)
	if err != nil {
		return err
	}
	var active tls.Certificate
	server := &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &active, nil }}
	for _, pair := range [][2][]byte{{oldCert, oldKey}, {cert, key}} {
		expectedPair, err := tls.X509KeyPair(pair[0], pair[1])
		if err != nil {
			return err
		}
		if err := storage.AtomicWriteFile(certPath, pair[0], opts); err != nil {
			return err
		}
		if err := storage.AtomicWriteFile(keyPath, pair[1], opts); err != nil {
			return err
		}
		active, err = tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return err
		}
		expected, err := x509.ParseCertificate(expectedPair.Certificate[0])
		if err != nil {
			return err
		}
		if err := handshake(server, expected); err != nil {
			return err
		}
	}
	return nil
}

func (s Store) deployPaths() (string, string) {
	return filepath.Join(s.dir, "fullchain.pem"), filepath.Join(s.dir, "privkey.pem")
}

func (s Store) clearDeployment() error {
	cert, key := s.deployPaths()
	return errors.Join(storage.RemoveRegularFile(key), storage.RemoveRegularFile(cert))
}

func handshake(config *tls.Config, expected *x509.Certificate) error {
	if len(expected.DNSNames) == 0 {
		return errors.New("测试证书缺少域名")
	}
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	deadline := time.Now().Add(5 * time.Second)
	left.SetDeadline(deadline)
	right.SetDeadline(deadline)
	roots := x509.NewCertPool()
	roots.AddCert(expected)
	client := tls.Client(left, &tls.Config{ServerName: strings.Replace(expected.DNSNames[0], "*.", "snail-check.", 1), RootCAs: roots})
	done := make(chan error, 1)
	go func() {
		err := tls.Server(right, config).Handshake()
		right.Close()
		done <- err
	}()
	err := client.Handshake()
	left.Close()
	serverErr := <-done
	if err != nil {
		return err
	}
	if serverErr != nil {
		return serverErr
	}
	if !expected.Equal(client.ConnectionState().PeerCertificates[0]) {
		return errors.New("重载后的证书与测试证书不一致")
	}
	return nil
}
