// Package tlscert gives the server a certificate when it has no domain.
//
// A public certificate authority does not sign a certificate for an address like
// 203.0.113.5 on a port such as 2252, so the server makes its own and keeps it in
// a directory. The traffic is encrypted all the same; the browser shows a warning
// once, because it has no way to know the certificate is the right one. The
// fingerprint, printed at start, is how a person checks it.
package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	certFile = "cert.pem"
	keyFile  = "key.pem"

	// Lifetime of a made certificate. It is remade a month before it ends.
	lifetime = 2 * 365 * 24 * time.Hour
	renewal  = 30 * 24 * time.Hour
)

// Hosts reads a comma separated list of addresses and names. Localhost is always
// added, so the server can be opened on the machine itself.
func Hosts(list string) ([]string, error) {
	var out []string
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if net.ParseIP(item) == nil && !validName(item) {
			return nil, fmt.Errorf("%q is not an address or a host name", item)
		}
		out = append(out, item)
	}
	return out, nil
}

func validName(s string) bool {
	if len(s) > 253 {
		return false
	}
	for _, r := range s {
		ok := r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !ok {
			return false
		}
	}
	return true
}

// SelfSigned returns the certificate kept in dir, making a new one when there is
// none, when it does not name exactly hosts (plus localhost), or when it is about
// to end. The second result is the SHA-256 fingerprint of the certificate.
func SelfSigned(dir string, hosts []string, now time.Time) (tls.Certificate, string, error) {
	want := names(hosts)
	if cert, ok := load(dir, want, now); ok {
		return cert, Fingerprint(cert), nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, "", err
	}
	certPEM, keyPEM, err := generate(want, now)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	// The key is written first: a certificate without its key is never left behind.
	if err := writeAtomic(filepath.Join(dir, keyFile), keyPEM, 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	if err := writeAtomic(filepath.Join(dir, certFile), certPEM, 0o644); err != nil {
		return tls.Certificate{}, "", err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return cert, Fingerprint(cert), nil
}

// FromFiles loads a certificate that somebody else made, for instance one the
// faculty got from its own authority.
func FromFiles(certPath, keyPath string) (tls.Certificate, string, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return cert, Fingerprint(cert), nil
}

// Fingerprint is the SHA-256 of the certificate, in the form browsers show it.
func Fingerprint(c tls.Certificate) string {
	if len(c.Certificate) == 0 {
		return ""
	}
	sum := sha256.Sum256(c.Certificate[0])
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// Config is the TLS setting of the server: nothing older than TLS 1.2.
func Config(c tls.Certificate) *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{c}, MinVersion: tls.VersionTLS12}
}

// names is the sorted list of what the certificate must name.
func names(hosts []string) []string {
	all := append([]string{"localhost", "127.0.0.1", "::1"}, hosts...)
	for i, h := range all {
		if ip := net.ParseIP(h); ip != nil {
			all[i] = ip.String()
		} else {
			all[i] = strings.ToLower(h)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

func load(dir string, want []string, now time.Time) (tls.Certificate, bool) {
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, certFile), filepath.Join(dir, keyFile))
	if err != nil || len(cert.Certificate) == 0 {
		return tls.Certificate{}, false
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil || now.Add(renewal).After(leaf.NotAfter) || now.Before(leaf.NotBefore) {
		return tls.Certificate{}, false
	}
	var have []string
	for _, d := range leaf.DNSNames {
		have = append(have, strings.ToLower(d))
	}
	for _, ip := range leaf.IPAddresses {
		have = append(have, ip.String())
	}
	slices.Sort(have)
	if !slices.Equal(slices.Compact(have), want) {
		return tls.Certificate{}, false
	}
	return cert, true
}

func generate(want []string, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "BlackTrail", Organization: []string{"BlackTrail"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(lifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, h := range want {
		if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return nil, nil, errors.New("tlscert: could not encode the certificate")
	}
	return certPEM, keyPEM, nil
}

// writeAtomic writes next to the target and renames, so a stop in the middle
// leaves the old file, never half of a new one.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tls-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
