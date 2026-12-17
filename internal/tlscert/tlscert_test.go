package tlscert

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func TestHostsAreChecked(t *testing.T) {
	got, err := Hosts(" 203.0.113.5, bt.example.org ,,")
	if err != nil || len(got) != 2 {
		t.Fatalf("Hosts = %v, %v", got, err)
	}
	for _, bad := range []string{"two words", "a/b", "http://x", "x;y", strings.Repeat("a", 300)} {
		if _, err := Hosts(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestACertificateNamesTheAddressAndIsKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	cert, fp, err := SelfSigned(dir, []string{"203.0.113.5"}, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	for _, host := range []string{"203.0.113.5", "127.0.0.1", "localhost"} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: host, CurrentTime: now}); err != nil {
			t.Errorf("does not verify for %s: %v", host, err)
		}
	}
	if err := leaf.VerifyHostname("203.0.113.6"); err == nil {
		t.Error("the certificate is good for an address it does not name")
	}
	if len(fp) != 95 || strings.Count(fp, ":") != 31 {
		t.Errorf("fingerprint %q", fp)
	}

	// A second start finds the same certificate: users accept the warning once.
	_, again, err := SelfSigned(dir, []string{"203.0.113.5"}, now.Add(24*time.Hour))
	if err != nil || again != fp {
		t.Errorf("the certificate was remade: %v", err)
	}
	// The same list in another order and case is the same list.
	if _, same, _ := SelfSigned(dir, []string{"203.0.113.5", "LOCALHOST"}, now); same != fp {
		t.Error("the order or the case of the hosts remade the certificate")
	}
}

func TestACertificateIsRemadeWhenTheHostsChangeOrItEnds(t *testing.T) {
	dir := t.TempDir()
	_, first, err := SelfSigned(dir, []string{"203.0.113.5"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, second, _ := SelfSigned(dir, []string{"203.0.113.9"}, now); second == first {
		t.Error("a new address did not give a new certificate")
	}
	_, third, _ := SelfSigned(dir, []string{"203.0.113.9"}, now)
	if _, late, _ := SelfSigned(dir, []string{"203.0.113.9"}, now.Add(lifetime-renewal/2)); late == third {
		t.Error("a certificate close to its end was kept")
	}
}

func TestADamagedCertificateIsReplaced(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := SelfSigned(dir, []string{"203.0.113.5"}, now); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, certFile), []byte("not a certificate"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SelfSigned(dir, []string{"203.0.113.5"}, now); err != nil {
		t.Fatalf("a damaged file stopped the start: %v", err)
	}
}

func TestTheKeyIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not kept on Windows")
	}
	dir := t.TempDir()
	if _, _, err := SelfSigned(dir, nil, now); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, keyFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key mode %v, %v", info.Mode().Perm(), err)
	}
}

// A real handshake: a client that trusts the certificate reaches the server over
// TLS, an old protocol version is refused.
func TestAServerAnswersOverTLS(t *testing.T) {
	cert, _, err := SelfSigned(t.TempDir(), []string{"127.0.0.1"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
	srv.TLS = Config(cert)
	srv.StartTLS()
	defer srv.Close()

	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	res, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "ok" || res.TLS == nil || res.TLS.Version < tls.VersionTLS12 {
		t.Errorf("body %q, tls %v", body, res.TLS)
	}

	old := &tls.Config{RootCAs: pool, MaxVersion: tls.VersionTLS11}
	if conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), old); err == nil {
		conn.Close()
		t.Error("TLS 1.1 was accepted")
	}
}
