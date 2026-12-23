package licensesrv

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	WebhookSecret string
	LicenseSecret string
	ShopDomain    string
	Plans         map[int64]Plan
	Now           func() time.Time
}

type Handler struct {
	Store *Store
	Cfg   Config
	Topic string // Optional route-bound topic enforcement
}

func (h *Handler) now() time.Time {
	if h.Cfg.Now != nil {
		return h.Cfg.Now()
	}
	return time.Now()
}

func mintLicenseKey(secret string, p Plan, exp time.Time) string {
	doc := struct {
		Kind    string `json:"kind"`
		Prompts int    `json:"prompts"`
		Seconds int    `json:"seconds,omitempty"`
		Exp     int64  `json:"exp"`
		JTI     string `json:"jti"`
	}{
		Kind:    p.Kind,
		Prompts: p.Prompts,
		Seconds: p.Seconds,
		Exp:     exp.Unix(),
		JTI:     randID()[:16],
	}
	raw, _ := json.Marshal(doc)
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "us1." + body + "." + sig
}

func verifyWebhookHMAC(secret string, body []byte, header string) bool {
	if secret == "" || header == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(strings.TrimSpace(header)))
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "method", 405)
		return
	}
	if h.Cfg.ShopDomain != "" {
		shop := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Shopify-Shop-Domain")))
		if shop != strings.ToLower(strings.TrimSpace(h.Cfg.ShopDomain)) {
			http.Error(w, "shop", 401)
			return
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		http.Error(w, "body", 413)
		return
	}
	if !verifyWebhookHMAC(h.Cfg.WebhookSecret, body, r.Header.Get("X-Shopify-Hmac-Sha256")) {
		http.Error(w, "hmac", 401)
		return
	}
	topic := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Shopify-Topic")))
	if h.Topic != "" && topic != h.Topic {
		http.Error(w, "topic", 400)
		return
	}
	webhookID := strings.TrimSpace(r.Header.Get("X-Shopify-Webhook-Id"))
	switch topic {
	case "orders/paid":
		var order struct {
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
		if err := json.Unmarshal(body, &order); err != nil || order.ID <= 0 {
			http.Error(w, "json", 400)
			return
		}
		if err := h.paid(webhookID, order.ID, order.Name, order.Email, order.LineItems); err != nil {
			http.Error(w, "store", 500)
			return
		}
	case "orders/cancelled":
		var order struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(body, &order); err != nil || order.ID <= 0 {
			http.Error(w, "json", 400)
			return
		}
		if err := h.cancel(webhookID, order.ID); err != nil {
			http.Error(w, "store", 500)
			return
		}
	case "refunds/create":
		var f refundPayload
		if err := json.Unmarshal(body, &f); err != nil || f.ID <= 0 || f.OrderID <= 0 {
			http.Error(w, "json", 400)
			return
		}
		for _, line := range f.Lines {
			if line.LineID <= 0 || line.Quantity <= 0 {
				http.Error(w, "json", 400)
				return
			}
		}
		if err := h.refund(webhookID, f); err != nil {
			http.Error(w, "store", 500)
			return
		}
	default:
		http.Error(w, "topic", 400)
		return
	}
	w.WriteHeader(200)
	_, _ = w.Write([]byte("ok"))
}

func (h *Handler) paid(webhookID string, orderID int64, orderName, email string, items []struct {
	ID        int64 `json:"id"`
	ProductID int64 `json:"product_id"`
	Quantity  int   `json:"quantity"`
}) error {
	s := h.Store
	now := h.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transactionLocked(func() error {
		if webhookID != "" {
			if _, seen := s.st.Webhooks[webhookID]; seen {
				return nil
			}
		}
		oid := strconv.FormatInt(orderID, 10)
		if s.st.Cancelled[oid] {
			if webhookID != "" {
				s.st.Webhooks[webhookID] = now
			}
			return nil
		}
		if len(s.st.Orders[oid]) > 0 {
			if webhookID != "" {
				s.st.Webhooks[webhookID] = now
			}
			return nil
		}
		var keys []string
		for _, item := range items {
			p, ok := h.Cfg.Plans[item.ProductID]
			if !ok {
				continue
			}
			qty := item.Quantity
			if qty < 1 {
				continue
			}
			if qty > 20 {
				qty = 20
			}
			for i := 0; i < qty; i++ {
				exp := now.Add(time.Duration(p.Days) * 24 * time.Hour)
				key := mintLicenseKey(h.Cfg.LicenseSecret, p, exp)
				credits := p.Credits
				unit := "credits"
				if p.Kind == "use" {
					credits = p.Seconds
					unit = "seconds"
				} else if credits == 0 {
					credits = p.Prompts
				}
				s.st.Licenses[key] = &License{
					Key:       key,
					OrderID:   orderID,
					LineID:    item.ID,
					Email:     strings.ToLower(strings.TrimSpace(email)),
					Plan:      p,
					Credits:   credits,
					MeterUnit: unit,
					CreatedAt: now,
					ExpiresAt: exp,
				}
				keys = append(keys, key)
			}
		}
		if len(keys) > 0 {
			s.st.Orders[oid] = keys
			h.applyRefundsLocked(orderID)
			activeKeys := h.activeMailKeysLocked(orderID)
			if len(activeKeys) > 0 && strings.TrimSpace(email) != "" {
				s.st.Outbox = append(s.st.Outbox, &Mail{
					ID:        randID(),
					OrderID:   orderID,
					OrderName: orderName,
					To:        strings.TrimSpace(email),
					Subject:   orderMailSubject(orderName),
					Body:      orderMailBody(orderName, maskLicenseKeys(activeKeys)),
					NextTry:   now,
				})
			}
		}
		if webhookID != "" {
			s.st.Webhooks[webhookID] = now
		}
		return nil
	})
}
