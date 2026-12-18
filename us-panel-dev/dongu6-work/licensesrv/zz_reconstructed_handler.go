// RECONSTRUCTED — NOT ORIGINAL.
// Döngü 2 (17.12.2026, KAN.US executor). The original definitions of this
// surface were not found on the box, in GitHub, or in backups. This file was
// rewritten from call sites in this package, its tests, and the symbol NAMES
// visible in the stripped prod binary /opt/us-license-hook/us-license-hook.real
// (sha256 7d72f449…56f0). It is NOT a recovery of the original source and its
// behaviour may differ from prod. Fail-closed by design: unknown credentials,
// revoked/expired licenses and unreconstructed features (account sessions)
// are rejected. No secrets are embedded; all secrets come from Config/env.

package licensesrv

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Config: all secrets are injected at runtime (env/secret store), never embedded.
type Config struct {
	WebhookSecret string
	LicenseSecret string
	ShopDomain    string // optional: when set, X-Shopify-Shop-Domain must match
	Plans         map[int64]Plan
	Now           func() time.Time
}

// Handler is the Shopify webhook endpoint (orders/paid, orders/cancelled, refunds/create).
type Handler struct {
	Store *Store
	Cfg   Config
	Topic string // optional: when set, the delivery topic must equal it
}

const maxWebhookBody = 1 << 20
const maxUnitsPerLine = 20

var errBadPayload = errors.New("bad payload")

func (h *Handler) now() time.Time {
	if h.Cfg.Now != nil {
		return h.Cfg.Now()
	}
	return time.Now()
}

// VerifyHMAC checks Shopify's base64 HMAC-SHA256 over the raw body in constant time.
func VerifyHMAC(secret string, body []byte, header string) bool {
	if secret == "" || header == "" {
		return false
	}
	got, err := base64.StdEncoding.DecodeString(strings.TrimSpace(header))
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hmac.Equal(got, m.Sum(nil))
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "method", 405)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
	if err != nil || len(body) > maxWebhookBody {
		http.Error(w, "body", 413)
		return
	}
	if !VerifyHMAC(h.Cfg.WebhookSecret, body, r.Header.Get("X-Shopify-Hmac-Sha256")) {
		http.Error(w, "hmac", 401)
		return
	}
	if h.Cfg.ShopDomain != "" && !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Shopify-Shop-Domain")), h.Cfg.ShopDomain) {
		http.Error(w, "shop", 401)
		return
	}
	topic := strings.TrimSpace(r.Header.Get("X-Shopify-Topic"))
	if h.Topic != "" && topic != h.Topic {
		http.Error(w, "topic", 400)
		return
	}
	id := strings.TrimSpace(r.Header.Get("X-Shopify-Webhook-Id"))
	if len(id) > 200 {
		http.Error(w, "id", 400)
		return
	}
	if id != "" {
		h.Store.mu.Lock()
		_, seen := h.Store.st.Webhooks[id]
		h.Store.mu.Unlock()
		if seen {
			w.WriteHeader(200)
			return
		}
	}
	err = h.process(topic, id, body)
	switch {
	case err == nil:
		w.WriteHeader(200)
	case errors.Is(err, errBadPayload):
		http.Error(w, "payload", 400)
	default:
		log.Printf("webhook topic=%s err=store_failure", topic)
		http.Error(w, "retry", 500) // non-2xx: Shopify redelivers; nothing was marked delivered
	}
}

type paidPayload struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Email           string `json:"email"`
	FinancialStatus string `json:"financial_status"`
	LineItems       []struct {
		ID        int64 `json:"id"`
		ProductID int64 `json:"product_id"`
		Quantity  int   `json:"quantity"`
	} `json:"line_items"`
}

func (h *Handler) process(topic, webhookID string, body []byte) error {
	switch topic {
	case "orders/paid":
		var p paidPayload
		if json.Unmarshal(body, &p) != nil || p.ID <= 0 {
			return errBadPayload
		}
		return h.paid(webhookID, p)
	case "orders/cancelled":
		var p struct {
			ID int64 `json:"id"`
		}
		if json.Unmarshal(body, &p) != nil || p.ID <= 0 {
			return errBadPayload
		}
		return h.cancel(webhookID, p.ID)
	case "refunds/create":
		var f refundPayload
		if json.Unmarshal(body, &f) != nil || f.ID <= 0 || f.OrderID <= 0 {
			return errBadPayload
		}
		for _, l := range f.Lines {
			if l.Quantity < 0 || l.LineID <= 0 {
				return errBadPayload
			}
		}
		return h.refund(webhookID, f)
	default:
		return errBadPayload // unknown topics are rejected, never guessed
	}
}

func validRecipient(e string) bool {
	e = strings.TrimSpace(e)
	return len(e) <= 254 && strings.Count(e, "@") == 1 && !strings.ContainsAny(e, "\r\n<>,; ") && strings.Index(e, "@") > 0 && strings.LastIndex(e, ".") > strings.Index(e, "@")
}

// paid mints one license per purchased unit of a mapped product, once per order.
func (h *Handler) paid(webhookID string, p paidPayload) error {
	s := h.Store
	now := h.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transactionLocked(func() error {
		oid := strconv.FormatInt(p.ID, 10)
		mark := func() {
			if webhookID != "" {
				s.st.Webhooks[webhookID] = now
			}
		}
		if (p.FinancialStatus != "" && p.FinancialStatus != "paid") || s.st.Cancelled[oid] {
			mark()
			return nil
		}
		if _, done := s.st.Orders[oid]; done {
			mark()
			return nil
		}
		var keys []string
		for _, li := range p.LineItems {
			plan, ok := h.Cfg.Plans[li.ProductID]
			if !ok || li.Quantity <= 0 {
				continue
			}
			for i := 0; i < min(maxUnitsPerLine, li.Quantity); i++ {
				key := MintKey(h.Cfg.LicenseSecret)
				l := &License{Key: key, Email: strings.TrimSpace(p.Email), Plan: plan, OrderID: p.ID, LineID: li.ID, IssuedAt: now, ExpiresAt: now.Add(time.Duration(plan.Days) * 24 * time.Hour)}
				if plan.Kind == "sub" {
					l.Credits = plan.Credits
				}
				s.st.Licenses[key] = l
				keys = append(keys, key)
			}
		}
		s.st.Orders[oid] = keys
		// Refunds can arrive before orders/paid: apply them to the new units.
		h.applyRefundsLocked(p.ID)
		keys = s.activeOrderKeysLocked(p.ID)
		if len(keys) > 0 && validRecipient(p.Email) {
			name := orderDisplayName(p.Name)
			s.st.Outbox = append(s.st.Outbox, &Mail{ID: randID(), To: strings.TrimSpace(p.Email), Subject: orderMailSubject(name), Body: orderMailBody(name, maskLicenseKeys(keys)), OrderID: p.ID, OrderName: name, CreatedAt: now, NextTry: now})
		}
		mark()
		return nil
	})
}
