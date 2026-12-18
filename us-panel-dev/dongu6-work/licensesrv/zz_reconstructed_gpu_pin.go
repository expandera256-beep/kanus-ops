// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package licensesrv

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const DefaultGPUWakePinFile = "/etc/us-model/wake.pin"

func pinFileFromEnv() string {
	if p := strings.TrimSpace(os.Getenv("US_GPU_WAKE_PIN_FILE")); p != "" {
		return p
	}
	if strings.TrimSpace(os.Getenv("US_GPU_WAKE_USE_SYSTEM_CA")) == "1" {
		return ""
	}
	return DefaultGPUWakePinFile
}

// pinnedFor: a configured pin applies to every URL not explicitly exempted.
func (g *GPUWaker) pinnedFor(u string) bool {
	if g.pinExempt != nil && g.pinExempt[u] {
		return false
	}
	return g.PinFile != ""
}

// client returns the HTTP client for u. PEM is the only pin mode; SPKI-hash
// pins, unreadable or empty pin files fail closed before any request.
func (g *GPUWaker) client(u string) (*http.Client, error) {
	pu, err := url.Parse(u)
	if err != nil {
		return nil, errors.New("bad_url")
	}
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if !g.pinnedFor(u) {
		exempt := g.pinExempt != nil && g.pinExempt[u]
		if pu.Scheme == "https" && !exempt && !g.UseSystemCA && !isLoopbackHost(pu.Hostname()) {
			return nil, errors.New("pin_required")
		}
		if g.Client != nil {
			return g.Client, nil
		}
		return &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect}, nil
	}
	if pu.Scheme != "https" {
		return nil, errors.New("pin_requires_https")
	}
	raw, err := os.ReadFile(g.PinFile)
	if err != nil {
		return nil, errors.New("pin_unreadable")
	}
	var certs []*x509.Certificate
	rest := raw
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, errors.New("pin_invalid")
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		if len(bytes.TrimSpace(raw)) > 0 {
			return nil, errors.New("pin_spki_unsupported")
		}
		return nil, errors.New("pin_empty")
	}
	pool := x509.NewCertPool()
	for _, c := range certs {
		pool.AddCert(c)
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool, ServerName: pu.Hostname(),
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("pin_mismatch")
			}
			for _, c := range certs {
				if bytes.Equal(c.Raw, rawCerts[0]) {
					return nil
				}
			}
			return errors.New("pin_mismatch")
		}}
	return &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect, Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, Proxy: nil}}, nil
}
