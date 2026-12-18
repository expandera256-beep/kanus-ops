// RECONSTRUCTED — NOT ORIGINAL (paid-customer acceptance fixtures, 2026-12-18)
// Proves reserve / hold / commit / release / refund / idempotency for a *paid*
// (non-unlimited) license minted via orders/paid webhook. This is NOT live
// Shopify acceptance and NOT an owner unlimited=true bridge proof.

package licensesrv

import (
	"testing"
	"time"
)

func TestPaidCustomerAcceptance_NoUnlimitedReserveSettleRefund(t *testing.T) {
	h, _ := setup(t)
	body := `{"id":9001,"email":"paid-buyer@example.test","financial_status":"paid","line_items":[{"id":1,"product_id":42,"quantity":1}]}`
	if c := post(h, body, sign("whsec", body), "paid-accept-mint"); c != 200 {
		t.Fatalf("mint http %d", c)
	}
	key := h.Store.st.Orders["9001"][0]
	now := h.now()
	lic := h.Store.st.Licenses[key]
	if lic == nil {
		t.Fatal("no license")
	}
	ent, ok := h.Store.LookupEntitlement(key, now)
	if !ok || !ent.Valid || ent.Available <= 0 {
		t.Fatalf("entitlement %+v ok=%v", ent, ok)
	}
	if CapAvailable(ent.Available) != ent.Available {
		t.Fatal("available above commercial cap without clamping signal")
	}

	st, ok := h.Store.CreditStatus(key, now)
	if !ok || st.Remaining != 500 || st.Reserved != 0 || !st.Valid {
		t.Fatalf("initial %+v", st)
	}

	// Hold (reserve)
	id, err := h.Store.Reserve(key, 10, time.Minute, now)
	if err != nil || id == "" {
		t.Fatal(err)
	}
	st, _ = h.Store.CreditStatus(key, now)
	if st.Reserved != 10 || st.Available != 490 {
		t.Fatalf("hold %+v", st)
	}

	// Release hold (cancel)
	if err := h.Store.settleFor(key, id, false, now); err != nil {
		t.Fatal(err)
	}
	st, _ = h.Store.CreditStatus(key, now)
	if st.Reserved != 0 || st.Remaining != 500 || st.Released != 1 {
		t.Fatalf("release %+v", st)
	}

	// Debit (reserve + commit)
	id, err = h.Store.Reserve(key, 3, time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Store.settleFor(key, id, true, now); err != nil {
		t.Fatal(err)
	}
	st, _ = h.Store.CreditStatus(key, now)
	if st.Remaining != 497 || st.Committed != 1 || st.Reserved != 0 {
		t.Fatalf("debit %+v", st)
	}
	// Idempotent settle
	if err := h.Store.settleFor(key, id, true, now); err != nil {
		t.Fatal("idempotent", err)
	}
	st, _ = h.Store.CreditStatus(key, now)
	if st.Remaining != 497 || st.Committed != 1 {
		t.Fatalf("double debit %+v", st)
	}

	// Line-item refund reduces active paid units (fixture; not live Shopify).
	before := activeCount(h.Store)
	if c := postTopic(h, "refunds/create", `{"id":91,"order_id":9001,"refund_line_items":[{"line_item_id":1,"quantity":1}]}`, "paid-accept-refund"); c != 200 {
		t.Fatalf("refund http %d", c)
	}
	after := activeCount(h.Store)
	if after >= before {
		t.Fatalf("refund did not reduce active licenses before=%d after=%d", before, after)
	}
	_ = lic
}
