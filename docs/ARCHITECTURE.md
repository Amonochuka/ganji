# Architecture

A classic layering: **Gin router → Handler → Service → Repository → Postgres**,
with the `Service` talking to both LNbits (money moves) and an LND accepted-hold
checker on the escrow node. It is not LNbits-only.

```
 Request → gin router → handler (HTTP concerns, auth context, status mapping)
                       → service   (business rules, ownership, state machine,
                                    LNbits money moves, accepted-hold checks,
                                    share-link logic)
                       → repository (pure SQL: one struct per row)
                       → PostgreSQL

 service ──► lnbits.Client (hold create/check/settle/cancel, payout)
         ──► lnd.Client (accepted-hold verification on Es via LND REST)
 webhook.HandlePayment ──► deals repo (lookup by checking_id, lock)
                        ──► lnd.Client (accepted hold before locking)
```

Escrow node: `polar-n3-Es` (Alice1/Es). Client: Bob/`polar-n3-Cl`.
Freelancer: `polar-n3-Fre`. `polar-n3-Pay`, if used, is route-only Es → Fre, not
a second Ganji wallet; the Alice2/relay workflow is reverted and not current.

## Module Layout

```
backend/
  cmd/api/            entry point, router wiring, background workers
  internal/
    auth/             JWT + refresh rotation + bcrypt (complete)
    config/           env/config loading (godotenv)
    cv/               Live CV — public profile, hash anchoring + verification,
                      trust-score derivation
    db/               pool + auto-migration on boot
    deals/            deal model, state machine, share link, escrow service,
                      accepted-hold gate, public fund / wallet invoice,
                      milestones (sequential per-milestone holds, canonical
                      ReleaseMilestone, exit, operator resolve),
                      artifacts (streamed upload/download), verifications,
                      expiry sweep
    health/           GET /health
    lnbits/           LNbits HTTP client (hold invoices, check/settle/cancel,
                      pay out, webhook-url attachment)
    lnd/              LND REST client (TLS cert + macaroon) implementing
                      IsAcceptedHold for the accepted-hold checker
    middleware/       auth (done); cors via gin-contrib; ratelimit implemented (in-memory)
    storage/          artifact blob backend (Storage iface + Local disk impl,
                      traversal-safe keys, S3-ready)
    webhook/          LNbits payment webhook + HMAC signature verification
    websocket/        in-memory per-deal event hub (WebSocket transport/auth pending)
  migrations/         numbered SQL schema (golang-migrate, run at boot; 000001–000008 incl. `000008` milestones)
  pkg/                hash/ (sha256 anchor helper), sanitize/ — mostly empty
frontend/             Next.js app (out of scope here)
```

## Key Files

| Concern | File |
|---|---|
| Server entry + graceful shutdown | `backend/cmd/api/main.go` |
| Route wiring + CORS + dependency construction | `backend/cmd/api/router.go` |
| Background workers (hold-expiry sweep) | `backend/cmd/api/workers.go` |
| Deal struct, statuses, valid transitions | `backend/internal/deals/types.go` |
| Deal business logic (escrow, ownership, share link) | `backend/internal/deals/service.go` |
| Artifact upload/download (streamed to storage) | `backend/internal/deals/service.go` + `handler_artifacts.go` |
| Artifact blob backend (`Storage` iface + `Local`) | `backend/internal/storage/` |
| Deal SQL (repos, transactions) | `backend/internal/deals/repository.go` |
| Deal repository interface | `backend/internal/deals/types_interfaces.go` |
| Deal sentinel errors | `backend/internal/deals/errors.go` |
| Deal HTTP handlers + route registration | `backend/internal/deals/handler.go` |
| Hold-expiry sweep worker logic | `backend/internal/deals/worker_sweep.go` |
| LNbits client | `backend/internal/lnbits/client.go` + `models.go` |
| LND accepted-hold checker | `backend/internal/lnd/client.go` (`IsAcceptedHold`) |
| Accepted-hold checker wiring | `backend/internal/deals/service.go` (`AcceptedHoldChecker`, `WithAcceptedHoldChecker`), `backend/internal/webhook/service.go`, `backend/cmd/api/router.go` (`LND_REST_*` from `.env.example`) |
| Webhook endpoint + HMAC | `backend/internal/webhook/` |
| WebSocket event hub | `backend/internal/websocket/hub.go` |
| Deal service tests | `backend/internal/deals/service_test.go` |
| Milestone types/transitions | `backend/internal/deals/types.go` (`Milestone`, `ValidMilestoneTransitions`) |
| Milestones migration (000008) | `backend/migrations/000008_create_milestones_table.up.sql` |
| Password reset migration (000010) | `backend/migrations/000010_create_password_reset_tokens_table.up.sql` |
| Password reset auth service | `backend/internal/auth/service.go`, `backend/internal/auth/repository.go`, `backend/internal/auth/handler.go` |

Milestone mode is the only escrow path inside the same `deals` module:
`Service.CreateDealWithMilestones` → `FundMilestone` (M1) → `ReleaseMilestone` (canonical, idempotent) → `FundMilestone` (next). The webhook calls `CheckPayment`, which refreshes milestone holds via `refreshMilestonePayment` and the accepted-hold checker; public views and freelancer polling use the same refresh path.

## Design Constants

- Constructor-injected dependencies with options (`NewService(repo, lnbitsClient, opts...)`, `WithAcceptedHoldChecker`)
- Narrow consumer interfaces (webhook uses `DealReader`/`PaymentChecker`) so unit tests need no real DB or LNbits
- Sentinel errors + `errors.Is` for HTTP mapping; `ErrVerificationUnavailable` maps to `503`
- Single `DBTX` for transactional operations
- LNbits `paid=true` is not proof of held funds: `locked`/`funded` require the LND accepted-hold checker on `polar-n3-Es`
- Linked-wallet URLs are `http`/`https` host only (no userinfo/query/fragment); private/loopback hosts are blocked except for exact dev-only origins in `DEV_ALLOWED_WALLET_URLS`, which production refuses to load; wallet keys are transient and never stored or logged

## WebSocket Implementation Plan

WebSockets are a notification transport, not a second state machine. REST remains
authoritative: every WebSocket event tells a connected client to refresh the deal
through an existing HTTP endpoint. A missed event must never change money state or
leave the UI inconsistent, because polling, refresh actions, and page reloads remain
the fallback.

### Phase 0 — Contract

Add the following event shape to the API reference before implementation:

```json
{
  "type": "deal.changed",
  "deal_id": "uuid",
  "revision": 123,
  "milestone_id": "uuid",
  "occurred_at": "2026-12-06T18:00:00Z"
}
```

The WebSocket payload carries identifiers and an event type only. It must not carry
escrow preimages, LNbits secrets, payout hashes, payee invoices, or client contact
information. Clients fetch current state with authenticated REST endpoints.

Allowed initial event types:

- `deal.changed`: deal status or public milestone state changed
- `milestone.changed`: a milestone status or hold state changed
- `assist.requested`: a freelancer requested operator assistance
- `assist.resolved`: an operator resolved assistance

### Phase 1 — Hub and Connection Lifecycle (Implemented)

Implemented in `backend/internal/websocket/hub.go`:

- A per-deal set of in-memory subscriptions
- `Add`, `Remove`, `Publish(dealID, event)`, and `Close` operations
- Non-blocking fan-out with a bounded queue (default capacity 16)
- Automatic removal and channel closure for a subscriber whose queue is full
- Idempotent removal and hub shutdown; adding after shutdown returns `ErrHubClosed`
- Metadata-only events; REST remains authoritative for current deal state

The hub is transport-neutral and process-local. It does not own network
connections, authenticate users, publish from deal services, or provide
cross-replica delivery. No protocol library is needed until the HTTP upgrade
handler is implemented. Phase 1 tests cover room isolation, invalid room IDs,
removal, slow-subscriber eviction, close behavior, and concurrent lifecycle
operations (`backend/internal/websocket/hub_test.go`).

### Phase 2 — Authentication and Authorization

Add an approved maintained WebSocket protocol library; do not hand-roll frame
parsing. Mount `/ws/deals/:dealID` under the existing authenticated router. The browser
must send the access token for upgrade. The handler must then verify:

1. The deal exists.
2. The authenticated user is the freelancer, the matching client email, or an
   operator.
3. Public share-link viewers are not admitted unless a later, intentionally
   public subscription contract is designed and reviewed.
4. Authorization is rechecked before the connection is added to the deal room.

A failed upgrade returns a normal HTTP status. WebSocket clients must never infer
ownership from a URL alone. Shared rooms must be isolated by `dealID`; a connection
must never receive another deal's event.

### Phase 3 — Service Integration

Wire `DealNotifier` to a WebSocket implementation using `WithNotifier` in
`cmd/api/router.go`. The existing notification methods are the publication points:

- `PaymentLocked`
- `DealDisputed`
- `DealReleased`
- `DealRefunded`
- `DealExited`
- `MilestoneMoved`
- `AssistRequested`

Publishing remains best-effort. Notification failures must never rollback or
replace a successful deal transition. The WebSocket implementation must not call
LNbits, mutate milestone state, or decide whether funds are released/refunded.

### Phase 4 — Frontend Integration

Add a small hook for the current deal page:

- Resolve `NEXT_PUBLIC_WS_URL` only from environment configuration
- Open only while the authenticated deal page is mounted
- Re-fetch the deal and milestone list on `deal.changed` / `milestone.changed`
- Re-fetch operator assistance state on `assist.*` events
- Reconnect with bounded backoff
- Close and replace stale connections after logout or session changes
- Keep existing refresh buttons and status-poll paths as fallback behavior

The frontend must compare the fetched state rather than rendering event payload
fields directly. If a connection fails or is unavailable, the existing REST UI
remains usable.

### Phase 5 — Tests and Rollout

Required tests:

- Hub isolation: a deal room receives only its own events
- Unauthorized/non-owner upgrade rejection
- Operator upgrade success
- Add/remove/client disconnect cleanup
- Slow-client queue behavior
- Publication after each durable state transition
- Notification failure does not alter service or repository outcome
- Frontend reconnect and fallback refresh behavior
- Real browser test for funding, submit, approve, refund, and dispute updates

Rollout order:

1. Implement the hub and unit tests.
2. Implement the authenticated handler and route.
3. Wire the existing `DealNotifier` notifications.
4. Integrate the deal detail page as the first consumer.
5. Integrate dashboard/operator views only after deal detail behavior is stable.
6. Add public share-link updates only with a separate authorization review.

No production rollout is complete until REST remains fully functional with
WebSockets disabled.
