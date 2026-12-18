// RECONSTRUCTED — NOT ORIGINAL (Demir t123u onaylı Döngü 4B, 2026-12-18)

package imagegate

import "strings"

const (
	TariffModePending        = "pending"
	TariffModeOptionA1Credit = "option_a_1credit"
)

// OptionA1CreditRates implements Seçenek A: 1 credit/image for FLUX.2 klein 4B
// across the three contract sizes (1024x1024, 1344x768, 768x1344).
// FLUX.1 schnell and any other model/size are rejected (fail closed).
type OptionA1CreditRates struct{}

func (OptionA1CreditRates) Rate(model, size string) (int, bool) {
	switch model {
	case "klein", "flux.2-klein-4b":
	default:
		return 0, false
	}
	switch size {
	case "1024x1024", "1344x768", "768x1344":
		return 1, true
	default:
		return 0, false
	}
}

// RatesFromEnv selects the RateTable from US_IMAGE_TARIFF_MODE.
// Empty, "pending", or any unrecognized value fails closed to PendingRates (503 tariff_pending).
func RatesFromEnv(mode string) RateTable {
	switch strings.TrimSpace(mode) {
	case TariffModeOptionA1Credit:
		return OptionA1CreditRates{}
	default:
		return PendingRates{}
	}
}
