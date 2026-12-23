package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"kiyas/licensesrv"
)

func loadPlans() (map[int64]licensesrv.Plan, error) {
	if path := strings.TrimSpace(os.Getenv("US_PLANS_FILE")); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return licensesrv.ParsePlans(raw)
	}
	raw := strings.TrimSpace(os.Getenv("US_PLANS_JSON"))
	if raw == "" {
		return nil, errors.New("US_PLANS_FILE or US_PLANS_JSON required")
	}
	return licensesrv.ParsePlans([]byte(raw))
}

func configuredWaker() (*licensesrv.GPUWaker, error) {
	if strings.TrimSpace(os.Getenv("US_GPU_WAKE_DISABLE")) == "1" {
		return nil, nil
	}
	wakeURL := strings.TrimSpace(os.Getenv("US_GPU_WAKE_URL"))
	if wakeURL == "" {
		wakeURL = licensesrv.DefaultGPUWakeURL
	}
	statusURL := strings.TrimSpace(os.Getenv("US_GPU_STATUS_URL"))
	if statusURL == "" {
		statusURL = licensesrv.DefaultGPUStatusURL
	}
	tokenFile := strings.TrimSpace(os.Getenv("US_GPU_WAKE_TOKEN_FILE"))
	if tokenFile == "" {
		tokenFile = licensesrv.DefaultGPUWakeTokenFile
	}
	warmup := 15 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("US_GPU_WARMUP_TIMEOUT")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			warmup = d
		}
	}
	return licensesrv.NewGPUWaker(wakeURL, statusURL, tokenFile, warmup)
}

func flushIfMailEnabled(st *licensesrv.Store, sender licensesrv.Sender, enabled bool, now time.Time) {
	if !enabled || st == nil || sender == nil {
		return
	}
	st.FlushOutbox(sender, now)
}

func newMux(cfg licensesrv.Config, st *licensesrv.Store) http.Handler {
	mux := http.NewServeMux()

	privacyState := "not_configured"
	privacyUnavailable := false
	if prefsPath := strings.TrimSpace(os.Getenv("US_PRIVACY_PREFS_PATH")); prefsPath != "" {
		raw, err := os.ReadFile(prefsPath)
		var parsed map[string]any
		if err != nil || json.Unmarshal(raw, &parsed) != nil {
			privacyUnavailable = true
			privacyState = "unavailable"
			log.Printf("privacy readiness degraded: preferences store unavailable")
		} else {
			privacyState = "available"
		}
	}

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if privacyUnavailable {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"status":"degraded","privacy":"unavailable"}`))
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"status":"ok","privacy":"` + privacyState + `"}`))
	})

	mux.Handle("/webhooks/shopify/orders-paid", &licensesrv.Handler{Store: st, Cfg: cfg, Topic: "orders/paid"})
	mux.Handle("/webhooks/shopify/orders-cancelled", &licensesrv.Handler{Store: st, Cfg: cfg, Topic: "orders/cancelled"})
	mux.Handle("/webhooks/shopify/refunds-create", &licensesrv.Handler{Store: st, Cfg: cfg, Topic: "refunds/create"})

	credits := &licensesrv.CreditHandler{Store: st, Now: cfg.Now}
	mux.Handle("/v1/credits/status", credits)
	mux.Handle("/v1/credits/reserve", credits)
	mux.Handle("/v1/credits/settle", credits)

	upstream := strings.TrimSpace(os.Getenv("US_MODEL_UPSTREAM"))
	modelName := strings.TrimSpace(os.Getenv("US_MODEL_NAME"))
	if modelName == "" {
		modelName = "deepseek-v4.1-flash"
	}
	modelToken := strings.TrimSpace(os.Getenv("US_MODEL_UPSTREAM_TOKEN"))
	proxy, _ := licensesrv.NewModelProxy(st, upstream, modelToken, modelName, 10*time.Minute, 2, 16)
	if waker, err := configuredWaker(); err == nil && waker != nil && proxy != nil {
		proxy.Waker = waker
	}
	if proxy != nil {
		mux.Handle("/v1/chat", proxy)
		mux.Handle("/v1/chat/completions", proxy)
		mux.HandleFunc("/v1/models", proxy.Models)
	}

	sessionSecret := strings.TrimSpace(os.Getenv("US_SESSION_SECRET"))
	if sessionSecret == "" {
		sessionSecret = cfg.LicenseSecret
	}
	keepDays := 0
	if raw := strings.TrimSpace(os.Getenv("US_PRIVACY_RETENTION_DAYS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			keepDays = v
		}
	}
	acct := licensesrv.NewAccountHandler(st, sessionSecret, 24*time.Hour)
	acct.Model = proxy
	acct.PrivacyUnavailable = privacyUnavailable
	acct.EraseEnabled = strings.TrimSpace(os.Getenv("US_PRIVACY_ERASE_ENABLED")) == "1"
	acct.KeepDays = keepDays
	acct.AdminToken = strings.TrimSpace(os.Getenv("US_PRIVACY_ADMIN_TOKEN"))
	mux.Handle("/account/", acct)

	return mux
}

func main() {
	storePath := strings.TrimSpace(os.Getenv("US_STORE_PATH"))
	if storePath == "" {
		storePath = "/opt/us-license-hook/licenses.json"
	}
	st, err := licensesrv.OpenStore(storePath)
	if err != nil {
		log.Fatalf("store open failed: %v", err)
	}
	defer st.Close()
	plans, err := loadPlans()
	if err != nil {
		log.Fatalf("plans load failed: %v", err)
	}
	cfg := licensesrv.Config{
		WebhookSecret: strings.TrimSpace(os.Getenv("SHOPIFY_WEBHOOK_SECRET")),
		LicenseSecret: strings.TrimSpace(os.Getenv("US_LICENSE_SECRET")),
		ShopDomain:    strings.TrimSpace(os.Getenv("SHOPIFY_SHOP_DOMAIN")),
		Plans:         plans,
	}
	smtpEnabled := strings.TrimSpace(os.Getenv("US_SMTP_ENABLE")) == "1"
	if smtpEnabled {
		sender := licensesrv.SMTPSender{
			Host: strings.TrimSpace(os.Getenv("US_SMTP_HOST")),
			Port: strings.TrimSpace(os.Getenv("US_SMTP_PORT")),
			User: strings.TrimSpace(os.Getenv("US_SMTP_USER")),
			Pass: strings.TrimSpace(os.Getenv("US_SMTP_PASS")),
			From: strings.TrimSpace(os.Getenv("US_SMTP_FROM")),
		}
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for t := range ticker.C {
				flushIfMailEnabled(st, sender, true, t)
			}
		}()
	}
	listen := strings.TrimSpace(os.Getenv("US_LISTEN"))
	if listen == "" {
		listen = "127.0.0.1:8787"
	}
	srv := &http.Server{
		Addr:              listen,
		Handler:           newMux(cfg, st),
		ReadHeaderTimeout: 15 * time.Second,
	}
	log.Printf("us-license-hook listening on %s", listen)
	log.Fatal(srv.ListenAndServe())
}
