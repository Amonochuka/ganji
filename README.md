# Ganji

**Bitcoin Lightning hold-invoice escrow + a cryptographically anchored freelancer reputation layer.**

Ganji ("money" in Sheng) helps freelancers and clients manage milestone-based work over channels they already use — WhatsApp, Telegram, X, LinkedIn, or email. Released work is hashed (`SHA-256`) and anchored via **OpenTimestamps** onto the freelancer's public **Live CV**.

## Bitcoin & Lightning

Each milestone is funded with a Lightning **hold invoice**. When the client
approves the work, Ganji settles that hold and pays the freelancer's separate
Lightning invoice. This is not on-chain Bitcoin escrow or trustless multisig:
the configured escrow node and its operator/backend are trusted to resolve
holds correctly.

Read the [plain-language Bitcoin and Lightning guide](./docs/BITCOIN_LIGHTNING_GUIDE.md)
for the two invoice types and deal flow, or the technical references for
[money movement](./docs/MONEY_FLOW.md) and the [deal lifecycle](./docs/DEAL_LIFECYCLE.md).

---

## Core Architecture

- **Sequential per-milestone escrow:** Every deal requires one or more milestones, each with its own hold invoice (`M1` funded at creation, `M2+` funded sequentially after the prior milestone is `released`).
- **Accepted-hold verification:** LNbits `paid=true` is never treated as proof of locked escrow; funding requires LND `/v1/invoice/{payment_hash}` verification (`ACCEPTED`, `settled=false`, matching amount and hash).
- **Deterministic outbound payout tracking:** Before paying a freelancer invoice, Ganji persists the decoded `payout_payment_hash` and reconciles ambiguous timeouts/crash windows against LND `TrackPaymentV2` (`/v2/router/track/{payment_hash}`) to prevent double payouts and protect in-flight MPP shards.
- **Disputes, symmetric exits, and operator assists:** Clients can exit pre-submission (cancelling open holds) or reject post-submission (freezing held funds for arbitration). Freelancers can request operator assistance (`POST /deals/:dealID/assist`), which notifies both parties and queues the request for operator resolution (`release` or `refund`).
- **Live CV & OpenTimestamps anchoring:** Released milestone deliverables are SHA-256 hashed, anchored to Bitcoin via OpenTimestamps, and publicly verifiable at `/cv/[slug]/verify/[entryId]`.

---

## Repository Structure

```
ganji/
├── backend/      # Go API (Gin + PostgreSQL + LNbits + LND REST + OpenTimestamps)
├── frontend/     # Next.js App Router (TypeScript + Tailwind v4)
├── docs/         # Detailed technical guides and API reference
├── scripts/      # Local development and test helper scripts
├── explained.md  # Quick documentation index & architecture summary
└── Makefile      # Common dev/test shortcuts
```

---

## Frontend Routes

| Route | Page | Description |
|---|---|---|
| `/` | Home | Landing page and value proposition |
| `/login` | Login | Email/password authentication (JWT) |
| `/signup` | Signup | Account registration |
| `/dashboard` | Dashboard | Authenticated deal list for freelancers and clients |
| `/deals/new` | Create Deal | Milestone-based deal creation with work schedules and payout invoice generation |
| `/deals/[dealId]` | Deal Detail | Deliverables upload/download, submit work, payout invoice rotation, exit, and Request Assistance |
| `/public/deals/[shareToken]` | Public Deal | Client share link: hold invoice funding, escrow verification, milestone approval/rejection, and exit |
| `/settings` | Settings | Profile, default payout invoice, and password management |
| `/cv/[slug]` | Live CV | Public verified milestone deliverables and trust score |
| `/cv/[slug]/verify/[entryId]` | Verify Entry | Recomputed SHA-256 and OpenTimestamps proof verification |
| `/operator/disputes` | Operator Queue | Arbitration for disputed milestones and freelancer assistance requests |
| `/operator/deals/[dealId]/reconcile` | Payout Reconciliation | Operator confirmation or reset of ambiguous payouts |

---

## Local Development

### Prerequisites

- **Go** (1.24+) and **Node.js** (20+)
- **PostgreSQL** and [`golang-migrate`](https://github.com/golang-migrate/migrate)
- **Polar + LNbits** (three local wallets for regtest Lightning: escrow `:5000`, client `:5001`, freelancer `:5002`) — see [`docs/POLAR_LNBITS_SETUP.md`](./docs/POLAR_LNBITS_SETUP.md)

### 1. Start Local Lightning Stack (Optional for unit tests, required for live escrow)

```bash
docker compose -f ~/.polar/networks/3/docker-compose.yml up -d   # Polar
docker compose -f lnbits-docker-compose.yml up -d                # LNbits
```

If LNbits falls back to `VoidWallet`, restart the LNbits container(s) and probe invoice creation per [`docs/POLAR_LNBITS_SETUP.md`](./docs/POLAR_LNBITS_SETUP.md#lnbits-says-this-backend-does-nothing-voidwallet).

### 2. Backend

```bash
cd backend
cp .env.example .env        # fill in DATABASE_URL, JWT secrets, LNBITS_*, LND_REST_*
go mod download
migrate -path migrations -database "$DATABASE_URL" up
go run ./cmd/api
```

The API runs on `http://localhost:8080` by default.

### 3. Frontend

```bash
cd frontend
cp .env.example .env.local   # set NEXT_PUBLIC_API_URL=http://localhost:8080
npm install
npm run dev
```

The frontend runs on `http://localhost:3000`.

### 4. Verification & Checks

```bash
cd backend && go vet ./... && go test -count=1 ./...
cd frontend && npx tsc --noEmit && npm run build
```

---

## Environment Configuration

Key backend environment variables (see `backend/.env.example` and [`docs/ENVIRONMENT.md`](./docs/ENVIRONMENT.md) for the full reference):

- **Core:** `DATABASE_URL`, `JWT_SECRET`, `JWT_REFRESH_SECRET` (32+ chars), `PREIMAGE_ENCRYPTION_KEY` (32+ chars in production)
- **LNbits:** `LNBITS_URL`, `LNBITS_API_KEY`, `LNBITS_ADMIN_KEY` (required for settle/cancel/payout), `LNBITS_WEBHOOK_SECRET`, `LNBITS_HOLD_INVOICE_EXPIRY_SECONDS` (fallback 30-day hold expiry when a milestone has no work due date), `LNBITS_HOLD_SWEEP_INTERVAL_SECONDS` (default 6 hours). Milestone holds and payout invoices expire at `work_due_at + review_days + 1 day`.
- **LND REST:** `LND_REST_URL`, `LND_REST_CERT_PATH`, `LND_REST_MACAROON_PATH` — enables deterministic accepted-hold verification (`/v1/invoice/...`) and outbound payout tracking (`TrackPaymentV2` via `/v2/router/track/...`)
- **Operators & Verification:** `OPERATOR_EMAILS` (comma-separated operator promotion at boot), `OTS_ESPLORA_URL` (optional live chain check for OpenTimestamps), `OTS_UPGRADE_INTERVAL_SECONDS` (default 6 hours)
- **Frontend:** `NEXT_PUBLIC_API_URL` (in `frontend/.env.local`)

For Lightning testing, always use Polar/regtest with dedicated test keys — never point development environments at mainnet or expose admin keys.

---

## Database Migrations

```bash
migrate create -ext sql -dir backend/migrations -seq <description>
```

Never edit a migration already applied to a shared or production environment — create a new sequential migration instead.

---

## Documentation

| Document | Contents |
|---|---|
| [`explained.md`](./explained.md) & [`backend/explained.md`](./backend/explained.md) | Architecture walkthrough: money paths, state machine, escrow design |
| [`docs/BITCOIN_LIGHTNING_GUIDE.md`](./docs/BITCOIN_LIGHTNING_GUIDE.md) | Plain-language Bitcoin/Lightning guide for deals, hold invoices, payouts, and expiry |
| [`docs/STORAGE_AND_BACKUPS.md`](./docs/STORAGE_AND_BACKUPS.md) | Persistent artifact storage, backups, restore tests, and operational monitoring |
| [`docs/API_REFERENCE.md`](./docs/API_REFERENCE.md) | Endpoints, request/response shapes, error codes |
| [`docs/DEAL_LIFECYCLE.md`](./docs/DEAL_LIFECYCLE.md) | Milestone state machine, transitions, money-move rules |
| [`docs/MONEY_FLOW.md`](./docs/MONEY_FLOW.md) | Hold invoices, LNbits/LND endpoints, webhook/poll/release/dispute/sweep |
| [`docs/IDENTITY_AUTH.md`](./docs/IDENTITY_AUTH.md) | Freelancer, client, and operator auth + endpoint access matrix |
| [`docs/SHARE_LINK.md`](./docs/SHARE_LINK.md) | Share token design, rotation, and public routes |
| [`docs/OTS_ANCHORING.md`](./docs/OTS_ANCHORING.md) | OpenTimestamps SHA-256 anchoring and verification pipeline |
| [`docs/ENVIRONMENT.md`](./docs/ENVIRONMENT.md) | All environment variables and defaults |
| [`docs/TESTING.md`](./docs/TESTING.md) | Test suites and how to run them |
| [`docs/LNBITS_SETUP.md`](./docs/LNBITS_SETUP.md) & [`docs/POLAR_LNBITS_SETUP.md`](./docs/POLAR_LNBITS_SETUP.md) | Local LNbits + Polar regtest setup and webhook configuration |
| [`docs/MILESTONE_REDESIGN_NOTES.md`](./docs/MILESTONE_REDESIGN_NOTES.md) | Milestone & exit redesign rules and status |
| [`docs/KNOWN_ISSUES.md`](./docs/KNOWN_ISSUES.md) | Fixed issues, remaining hardening debt, and roadmap |
| [`docs/FRONTEND_REPORT.md`](./docs/FRONTEND_REPORT.md) | Frontend implementation status and component overview |
| [`docs/CONTRIBUTING.md`](./docs/CONTRIBUTING.md) | Team ownership, build order, git conventions |

---

## Status

Pre-launch (`main`). See [`docs/KNOWN_ISSUES.md`](./docs/KNOWN_ISSUES.md) for resolved bugs and remaining roadmap items, and [`docs/BACKEND_STATUS.md`](./docs/BACKEND_STATUS.md) for backend build status.
