package licensesrv

import (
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

const (
	DefaultGPUWakeTokenFile = "/etc/us-model/wake.token"
	DefaultGPUWakePinFile   = "/etc/us-model/wake.pin"
)

func pinFileFromEnv() string {
	if explicit := strings.TrimSpace(os.Getenv("US_GPU_WAKE_PIN_FILE")); explicit != "" {
		return explicit
	}
	if strings.TrimSpace(os.Getenv("US_GPU_WAKE_USE_SYSTEM_CA")) == "1" {
		return ""
	}
	return DefaultGPUWakePinFile
}

func (g *GPUWaker) pinnedFor(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return false
	}
	if g.PinFile == "" {
		return false
	}
	if g.pinExempt != nil && g.pinExempt[rawURL] {
		return false
	}
	return true
}

func (g *GPUWaker) client(rawURL string) (*http.Client, error) {
	if !g.pinnedFor(rawURL) {
		return g.Client, nil
	}
	raw, err := os.ReadFile(g.PinFile)
	if err != nil {
		return nil, errors.New("pin_unreadable")
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, errors.New("pin_invalid")
	}
	if !strings.Contains(text, "-----BEGIN CERTIFICATE-----") {
		// R12: SPKI-hash pins are unsupported and fail closed instead of using InsecureSkipVerify.
		return nil, errors.New("pin_spki_unsupported")
	}
	pool := x509.NewCertPool()
	rest := raw
	count := 0
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errors.New("pin_invalid")
		}
		pool.AddCert(cert)
		count++
	}
	if count == 0 {
		return nil, errors.New("pin_invalid")
	}
	timeout := 20 * time.Second
	checkRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if g.Client != nil {
		if g.Client.Timeout > 0 {
			timeout = g.Client.Timeout
		}
		if g.Client.CheckRedirect != nil {
			checkRedirect = g.Client.CheckRedirect
		}
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		},
		DisableKeepAlives: true,
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     tr,
		CheckRedirect: checkRedirect,
	}, nil
}
