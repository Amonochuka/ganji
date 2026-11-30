# Ganji Frontend

Next.js 16 (App Router) + TypeScript + Tailwind v4 frontend for the Ganji Lightning escrow platform.

## Stack

- **Framework:** Next.js 16 with App Router, React 19
- **Language:** TypeScript (strict mode)
- **Styling:** Tailwind CSS v4 (CSS-first config via `@theme` in `globals.css`)
- **Fonts:** Space Grotesk (display), Inter (body), IBM Plex Mono (mono), Orbitron + Share Tech Mono (digital/stopwatch ganji logo)
- **Auth:** JWT in localStorage (access + refresh tokens), `AuthContext` provider
- **API:** `lib/api/api-client.ts` — typed fetch wrapper with credentials

## Design System

**Colors (CSS variables in `globals.css`):**
- Vault surfaces: `#0a0c0e` → `#181b1f` (near-black matte, cool)
- Gold: `#c49632` (500) → `#d4a843` (400) — matte, sophisticated
- Ink: `#faf9f6` (100) → `#5a5852` (700)
- Status colors per deal state

**Utilities:**
- `.vault-card` — hover gold border glow
- `.logo-gnj` / `.logo-gnj-sm` — stopwatch-style ganji logo with gold glow pulse
- `.font-digital` — Orbitron, tabular-nums, wide tracking
- `.hero-gradient` — ink → gold → ink text gradient
- `.gold-accent` — gradient underline
- Focus rings: gold, always visible

## Pages

| Route | File | Description |
|---|---|---|
| `/` | `app/page.tsx` | Marketing home |
| `/login` | `app/login/page.tsx` | Email/password login |
| `/signup` | `app/signup/page.tsx` | Registration with validation |
| `/dashboard` | `app/dashboard/page.tsx` | Authenticated deal list |
| `/deals/new` | `app/deals/new/page.tsx` | Create deal form |
| `/deals/[id]` | `app/deals/[dealId]/page.tsx` | Deal detail + actions |
| `/public/deals/[shareToken]` | `app/public/deals/[shareToken]/page.tsx` | Client-facing view |
| `/settings` | `app/settings/page.tsx` | Profile, default payee invoice, password |
| `/cv/[slug]` | `app/cv/[slug]/page.tsx` | Live CV profile with verified entries |
| `/cv/[slug]/verify/[entryId]` | `app/cv/[slug]/verify/[entryId]/page.tsx` | Entry verification with OTS proof |
| `/operator/disputes` | `app/operator/disputes/page.tsx` | Admin dispute arbitration queue |
| `/operator/deals/[id]/reconcile` | `app/operator/deals/[dealId]/reconcile/page.tsx` | Reconcile deal payout |

## Components

| Component | Path | Props |
|---|---|---|
| `Button` | `components/ui/button.tsx` | `variant: primary\|ghost\|outline\|danger`, `size: sm\|md\|lg`, `isLoading` |
| `Input` | `components/ui/input.tsx` | `label`, `error`, standard HTML attrs |
| `PasswordInput` | `components/ui/password-input.tsx` | `label`, `error`, password visibility toggle |
| `StatusIcon` | `components/ui/status-icon.tsx` | `status`, `className?`, inline SVG deal/result icons |
| `FormBanner` | `components/ui/form-banner.tsx` | `message`, `type: error\|success` |
| `AuthShell` | `components/auth/auth-shell.tsx` | `eyebrow`, `title`, `subtitle`, `children`, `footer` |
| `DealCard` | `components/deals/deal-card.tsx` | `deal: DealView`, `onClick?` |
| `WalletLinkDialog` | `components/deals/wallet-link-dialog.tsx` | Shared LNbits URL/key prompt for funding and payout invoice generation |

## API Client

`lib/api/api-client.ts` is a compatibility barrel. The implementation is split
between `lib/api/client.ts` (API methods), `lib/api/session.ts` (fetch, token
refresh, and `ApiError`), and `lib/api/types.ts` (request/response types).
The `api` object provides:

```typescript
api.listDeals(token)
api.createDeal(data, token)
api.getDeal(id, token)
api.checkPayment(id, token)
api.listArtifacts(id, token)
api.uploadArtifact(id, kind, file, token)
api.downloadArtifact(id, artifactId, token)
api.deleteArtifact(id, artifactId, token)
api.submitWork(id, token)
api.disputeDeal(id, reason, token)
api.updatePayeeInvoice(id, data, token)
api.rotateShareLink(id, token)
api.getPublicDeal(shareToken)
api.fundPublicDeal(shareToken, data)
api.generateInvoice(data, token)
api.publicResetPayout(shareToken, milestoneId?, token)
api.publicAcceptNextMilestone(shareToken, milestoneId, token)
api.publicRejectMilestone(shareToken, milestoneId, reason, token)
api.publicExitDeal(shareToken, token)
```

Full TypeScript interfaces for all requests/responses: `DealView`, `DealStatus`, `PublicDeal`, `CreateDealRequest`, etc. `logout()` currently clears client-side state and local storage; although the backend has a logout endpoint, the frontend does not call it.

## Local Development

```bash
cd frontend
cp .env.example .env.local   # NEXT_PUBLIC_API_URL=http://localhost:8080
npm install
npm run dev
```

Runs on `http://localhost:3000`. Use `npm run dev:lan` when opening the dev
server from another device; it detects the current private-LAN IP/hostname on
every start, so Wi-Fi changes do not require editing `.env.local`. Stop any
existing `npm run dev` process first—Next.js allows only one dev server per
project directory.

For a phone/tablet, set `NEXT_PUBLIC_API_URL` to the computer's reachable LAN
address and backend port (for example, `http://192.168.1.149:8080`) before
starting Next.js. `localhost` on the phone points to the phone itself, and
`dev:lan` only configures Next.js dev origins; it does not rewrite the API URL.
The backend must also allow the browser origin through its CORS configuration.

## Build

```bash
npm run build   # production build (Turbopack)
```

## Environment Variables

| Variable | Default | Description |
|---|---|---|
| `NEXT_PUBLIC_API_URL` | `http://localhost:8080` | Backend API base URL |
| `NEXT_PUBLIC_WS_URL` | — | WebSocket URL (not implemented yet) |
| `GANJI_ALLOWED_DEV_ORIGINS` | — | Comma-separated LAN hostnames/IPs allowed to request Next.js dev resources; `npm run dev:lan` sets this automatically from the current network |

## Known Issues

- **Operator WebSocket** — Real-time deal state updates not yet wired (see `docs/ARCHITECTURE.md` §9).
- **E2E test suite** — Full flow test (signup → generate payout invoice → create deal → fund accepted hold → submit → approve → verify on CV) not yet written.

## File Structure

```
frontend/
├ src/
│   ├── app/
│   │   ├── page.tsx                    # Home
│   │   ├── layout.tsx                  # Fonts, AuthProvider
│   │   ├── globals.css                 # Tailwind v4 @theme, design tokens
│   │   ├── login/page.tsx
│   │   ├── signup/page.tsx
│   │   ├── dashboard/page.tsx
│   │   ├── deals/
│   │   │   ├── new/page.tsx
│   │   │   └── [dealId]/page.tsx
│   │   ├── public/deals/[shareToken]/page.tsx
│   │   ├── settings/page.tsx
│   │   ├── cv/
│   │   │   ├── [slug]/page.tsx
│   │   │   └── [slug]/verify/[entryId]/page.tsx
│   │   └── operator/
│   │       ├── disputes/page.tsx
│   │       └── deals/
│   │           └── [dealId]/reconcile/page.tsx
│   ├── components/
│   │   ├── ui/                         # Button, Input, PasswordInput, StatusIcon, FormBanner
│   │   ├── auth/                       # AuthShell
│   │   └── deals/                      # DealCard, WalletLinkDialog
│   └── lib/
│       ├── api/api-client.ts           # API client + types
│       ├── auth/auth-context.tsx       # AuthContext + useAuth
│       └── utils/format.ts             # Currency, relative time
```

## Documentation

- [`FRONTEND_REPORT.md`](../docs/FRONTEND_REPORT.md) — Full implementation status
- [`../README.md`](../README.md) — Project overview
- [`../docs/`](../docs/) — Backend architecture, deal lifecycle, money flow, etc.
