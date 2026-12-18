---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# Shopify webhook wiring (AC-09)

Shopify MCP `webhookSubscriptionCreate` is **blocked** by safety policy. Configure in Admin:

1. Store: [kanus-test notifications](https://admin.shopify.com/store/kanus-test/settings/notifications)
2. Add HTTPS webhook:
   - `ORDERS_PAID` → `https://api.kanus.org/webhooks/shopify/orders-paid`
   - `ORDERS_CANCELLED` → `https://api.kanus.org/webhooks/shopify/orders-cancelled`
   - `REFUNDS_CREATE` → `https://api.kanus.org/webhooks/shopify/refunds-create`

## Live probe (already verified)

- `GET https://api.kanus.org/healthz` → `200 ok`
- `POST …/orders-paid` without HMAC → `401 unauthorized` (endpoint alive)

Until webhooks are registered on the shop, paid orders do not mint license keys automatically.
