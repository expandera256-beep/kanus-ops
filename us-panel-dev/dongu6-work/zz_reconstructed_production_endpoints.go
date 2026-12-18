// RECONSTRUCTED — NOT ORIGINAL (nihai ticari endpoint sabitleri, 2026-12-18)
package main

// Known production HTTPS endpoints for KAN.US commercial desktop wiring.
// These are public URLs, not secrets. Env US_GATEWAY_URL / US_LICENSE_URL still win.
const (
	productionAPIBase     = "https://api.kanus.org"
	productionShopifyHook = "https://api.kanus.org/webhooks/shopify/orders-paid"
	productionShopFront   = "https://shop.kanus.org"
	productionSite        = "https://kanus.org"
)

// defaultCommercialGateway is used when building commercial EXEs without an
// explicit US_EMBEDDED_GATEWAY_URL. Keep HTTPS and non-loopback.
func defaultCommercialGateway() string { return productionAPIBase }

// defaultCommercialLicenseURL matches the live Go license hook host.
func defaultCommercialLicenseURL() string { return productionAPIBase }
