package main

import (
	"os"
	"strings"
)

// Set by the release build. Environment variables cannot disable this gate.
var releaseChannel = "development"

// ownerBridgeIsPaidCustomerProof is always false. Server operator grants with
// unlimited=true are an owner bridge only; they never satisfy paid-customer
// acceptance, commercial delivery, or desktop entitlement.
const ownerBridgeIsPaidCustomerProof = false

func commercialRequired() bool { return releaseChannel == "commercial" }

func (s *session) commercialSessionReady() bool {
	return s.accountGateway != "" && s.accountGateway == strings.TrimRight(activeGateway(), "/") &&
		strings.HasPrefix(s.accountGateway, "https://") && !isLoopbackGateway(s.accountGateway) &&
		validateGateway(s.accountGateway) == nil && len(strings.TrimSpace(s.key)) >= 32 && s.key != localTunnelKey
}

// paidCustomerSessionReady is the commercial customer gate. Local/offline admin
// and owner unlimited bridges never elevate this; only a verified HTTPS account
// session on the active gateway counts.
func (s *session) paidCustomerSessionReady() bool {
	if ownerBridgeIsPaidCustomerProof {
		return false
	}
	if commercialRequired() {
		return s.commercialSessionReady() && !s.admin
	}
	if s.commercialOn() {
		return s.commercialSessionReady()
	}
	return false
}

// Release authority is fixed at build time. The hook release does not use
// Python accounts or ship a signing secret in the desktop executable.
var releaseAuthority = "accounts"
var embeddedLicenseURL string

func hookLicenseMode() bool { return releaseAuthority == "go-hook" }
func activeLicenseURL() string {
	if raw := strings.TrimSpace(os.Getenv("US_LICENSE_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	if emb := strings.TrimRight(strings.TrimSpace(embeddedLicenseURL), "/"); emb != "" {
		return emb
	}
	// Commercial builds without an embedded URL still prefer the known live hook host
	// over an empty string (fail-closed session still requires HTTPS account proof).
	if commercialRequired() || hookLicenseMode() {
		return defaultCommercialLicenseURL()
	}
	return ""
}
func hookTokenPresent(token string) bool {
	parts := strings.Split(strings.TrimSpace(token), ".")
	return len(token) <= 4096 && !strings.ContainsAny(token, "\r\n\t ") && len(parts) == 3 && parts[0] == "us1" && parts[1] != "" && parts[2] != ""
}
