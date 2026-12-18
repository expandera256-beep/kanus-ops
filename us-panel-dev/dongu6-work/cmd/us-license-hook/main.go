// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"kiyas/imagegate"
	"kiyas/licensesrv"
)

func loadPlans() (map[int64]licensesrv.Plan, error) {
	if path := strings.TrimSpace(os.Getenv("US_PLANS_FILE")); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var plans map[int64]licensesrv.Plan
		if err := json.Unmarshal(raw, &plans); err != nil {
			return nil, err
		}
		return plans, nil
	}
	raw := strings.TrimSpace(os.Getenv("US_PLANS_JSON"))
	if raw == "" {
		return map[int64]licensesrv.Plan{}, nil
	}
	var plans map[int64]licensesrv.Plan
	if err := json.Unmarshal([]byte(raw), &plans); err != nil {
		return nil, err
	}
	return plans, nil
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
	return licensesrv.NewGPUWaker(wakeURL, statusURL, tokenFile, licensesrv.DefaultGPUWarmup)
}

func flushIfMailEnabled(st *licensesrv.Store, sender licensesrv.Sender, enabled bool, now time.Time) {
	if !enabled || st == nil || sender == nil {
		return
	}
	st.FlushOutbox(sender, now)
}

func newImageGate(st *licensesrv.Store) *imagegate.Gate {
	var jobStore *imagegate.PersistentJobStore
	if path := strings.TrimSpace(os.Getenv("US_IMAGE_JOBS_PATH")); path != "" {
		if js, err := imagegate.OpenPersistentJobStore(path); err == nil {
			jobStore = js
		} else {
			log.Printf("imagegate job store disabled (open error): %v", err)
		}
	}
	return &imagegate.Gate{
		Ledger:    imagegate.NewLicensesrvLedger(st),
		Rates:     imagegate.RatesFromEnv(os.Getenv("US_IMAGE_TARIFF_MODE")),
		Admission: imagegate.ClosedAdmission{},
		Engine:    nil,
		JobStore:  jobStore,
	}
}

func newMux(cfg licensesrv.Config, st *licensesrv.Store) http.Handler {
	return newMuxWithImageGate(cfg, st, newImageGate(st))
}

func newMuxWithImageGate(cfg licensesrv.Config, st *licensesrv.Store, ig *imagegate.Gate) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})

	mux.Handle("/webhooks/shopify/orders-paid", &licensesrv.Handler{Store: st, Cfg: cfg, Topic: "orders/paid"})
	mux.Handle("/webhooks/shopify/orders-cancelled", &licensesrv.Handler{Store: st, Cfg: cfg, Topic: "orders/cancelled"})
	mux.Handle("/webhooks/shopify/refunds-create", &licensesrv.Handler{Store: st, Cfg: cfg, Topic: "refunds/create"})

	ch := &licensesrv.CreditHandler{Store: st}
	mux.Handle("/v1/credits/status", ch)
	mux.Handle("/v1/credits/reserve", ch)
	mux.Handle("/v1/credits/settle", ch)

	upstream := strings.TrimSpace(os.Getenv("US_MODEL_UPSTREAM"))
	modelName := strings.TrimSpace(os.Getenv("US_MODEL_NAME"))
	if modelName == "" {
		modelName = "us-model"
	}
	mp, err := licensesrv.NewModelProxy(st, upstream, strings.TrimSpace(os.Getenv("US_MODEL_KEY")), modelName, 45*time.Minute, 1, 32)
	if err == nil && mp != nil {
		if waker, werr := configuredWaker(); werr == nil && waker != nil {
			mp.Waker = waker
		}
		mux.Handle("/v1/chat", mp)
		mux.Handle("/v1/chat/completions", mp)
		mux.HandleFunc("/v1/models", mp.Models)
		mux.HandleFunc("/account/workers", mp.AccountWorkers)
	} else {
		unauth := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "license", http.StatusUnauthorized)
		})
		mux.Handle("/v1/chat", unauth)
		mux.Handle("/v1/chat/completions", unauth)
		mux.Handle("/v1/models", unauth)
	}

	if secret := strings.TrimSpace(os.Getenv("US_SESSION_SECRET")); secret != "" {
		ah := licensesrv.NewAccountHandler(st, secret, 24*time.Hour)
		mux.Handle("/account/register", ah)
		mux.Handle("/account/login", ah)
		mux.Handle("/account/redeem", ah)
		mux.Handle("/account/balance", ah)
		mux.Handle("/account/requests", ah)
	}

	if ig != nil {
		mux.Handle("/v1/image", ig)
		mux.Handle("/v1/image/jobs/", ig)
	}

	return mux
}

func main() {
	storePath := strings.TrimSpace(os.Getenv("US_STORE_PATH"))
	if storePath == "" {
		log.Fatal(errors.New("US_STORE_PATH is required"))
	}
	plans, err := loadPlans()
	if err != nil {
		log.Fatalf("loadPlans: %v", err)
	}
	st, err := licensesrv.OpenStore(storePath)
	if err != nil {
		log.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	cfg := licensesrv.Config{
		WebhookSecret: os.Getenv("SHOPIFY_WEBHOOK_SECRET"),
		LicenseSecret: os.Getenv("US_LICENSE_SECRET"),
		ShopDomain:    strings.TrimSpace(os.Getenv("SHOPIFY_SHOP_DOMAIN")),
		Plans:         plans,
	}
	addr := strings.TrimSpace(os.Getenv("US_LISTEN_ADDR"))
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           newMux(cfg, st),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("us-license-hook listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}

func shopDomainFromEnv() string { return strings.TrimSpace(os.Getenv("SHOPIFY_SHOP_DOMAIN")) }
