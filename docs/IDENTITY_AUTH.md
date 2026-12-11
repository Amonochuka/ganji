# Identity & Authorization

## Roles

- **Freelancer** = authenticated user. `deals.freelancer_id` points at `users`.
  Deal creation, artifact/verification upload, submit, payee-invoice and share-
  link rotation are all freelancer-owner-gated.

- **Client** = just an email address. `deals.client_email` (lowercased) is
  captured at deal creation; the share link lets anyone view the deal and fund
  the hold with a transient linked wallet key
  (`POST /public/deals/:shareToken/fund` — the share token is the
  authorization). Payout-attempt reset and milestone accept/reject/exit require
  a Ganji account signed in as that same email; the JWT carries `email` (set by
  `middleware/auth.go`), and `strings.EqualFold(deal.ClientEmail, email)`
  authorizes client actions. Disputing likewise requires that same email.
  Symmetric exit is allowed for both participants via `POST /deals/:dealID/exit`
  (authed) or the public exit endpoint.

- **Operator** = promoted from `OPERATOR_EMAILS` env var at boot. Role rides
  in the access token as `is_operator` claim. Routes sit behind
  `OperatorRequired` middleware.

## Endpoint Access Matrix

| Endpoint | Freelancer | Client (email match) | Operator |
|---|---|---|---|
| `POST /deals` | ✓ | ✗ | ✗ |
| `GET /deals` | ✓ | ✓ | ✓ |
| `GET /deals/:id` | ✓ | ✓ | ✓ |
| `GET /deals/:id/payment` | ✓ | ✗ | ✓ |
| `POST /deals/wallet/invoice` | ✓ (any authenticated) | ✓ (any authenticated) | ✓ (any authenticated) |
| `POST /deals/:id/submit` | ✓ | ✗ | ✗ |
| `POST /deals/:id/assist` | ✓ | ✗ | ✗ |
| `POST /deals/:id/dispute` | ✗ | ✓ | ✗ |
| `PATCH /deals/:id/payee-invoice` | ✓ | ✗ | ✗ |
| `POST /deals/:id/share-link` | ✓ | ✗ | ✗ |
| `GET /auth/me` | ✓ (self) | ✓ (self) | ✓ (self) |
| `PATCH /auth/me` | ✓ (password change) | ✓ (password change) | ✓ (password change) |
| `POST /auth/forgot-password` | public | public | public |
| `POST /auth/reset-password` | public | public | public |
| `GET /public/deals/:shareToken` | public (share token) | public (share token) | public (share token) |
| `GET /public/deals/:shareToken/milestones` | public (share token) | public (share token) | public (share token) |
| `POST /public/deals/:shareToken/fund` | public (share token) | public (share token) | public (share token) |
| `POST /public/deals/:shareToken/payout/reset` | ✗ | client JWT + email match | ✗ |
| `POST /public/deals/:shareToken/milestones/:milestoneID/accept-next` | ✗ | client JWT + email match | ✗ |
| `POST /public/deals/:shareToken/milestones/:milestoneID/reject` | ✗ | client JWT + email match | ✗ |
| `POST /public/deals/:shareToken/exit` | ✗ | client JWT + email match | ✗ |
| `POST /deals/:dealID/milestones` | ✓ | ✗ | ✗ |
| `GET /deals/:dealID/milestones` | ✓ | ✓ | ✓ |
| `PATCH /deals/:dealID/milestones/:milestoneID` | ✓ | ✗ | ✗ |
| `POST /deals/:dealID/exit` | ✓ | ✓ | ✗ |
| `POST /disputes/deals/:dealID/milestones/:milestoneID/resolve` | ✗ | ✗ | ✓ |
| `GET /deals/:id/artifacts` | ✓ | ✓ | ✓ |
| `GET /deals/:id/artifacts/:artifactID` | ✓ | ✓ | ✓ |
| `GET /deals/:id/artifacts/:artifactID/download` | ✓ | ✓ | ✓ |
| `GET /disputes` | ✗ | ✗ | ✓ |
| `POST /disputes/:id/resolve` | ✗ | ✗ | ✓ |
| `GET /assists` | ✗ | ✗ | ✓ |
| `POST /assists/:assist_id/resolve` | ✗ | ✗ | ✓ |
| `POST /deals/:dealID/milestones/:milestoneID/reconcile` | ✗ | ✗ | ✓ |
| `GET /cv/:slug` | public | public | public |
| `GET /cv/:slug/verify/:entryID` | public | public | public |

## Key Implementation Details

- JWT contains: `user_id` (freelancer's UUID), `email` (for client matching), `is_operator` (bool)
- `AuthRequired` middleware validates JWT, sets `userID` and `email` in Gin context
- `OperatorRequired` middleware checks `is_operator` claim
- Client authorization: `strings.EqualFold(deal.ClientEmail, email_from_token)` — case-insensitive
- Freelancer authorization: `deal.FreelancerID == userID_from_token`
- Public share link: no auth, `share_token` only
- Password recovery: forgot-password requests return the same generic response for existing and unknown accounts; raw reset tokens are emailed and only SHA-256 token hashes are stored; reset tokens expire after 30 minutes and are single-use; password reset/change operations revoke refresh tokens
- Linked-wallet endpoints (`POST /public/deals/:shareToken/fund`,
  `POST /deals/wallet/invoice`): `wallet_url` must be `http`/`https` host only
  (no userinfo/query/fragment, no allowlist); `wallet_key` is transient and is
  never stored or logged. Funding still requires accepted-hold verification on
  `polar-n3-Es`.

## Money-State Endpoints

- **Client-scoped**: dispute, milestone accept-next/reject, payout reset, exit (must match `client_email`)
- **Link-bearer-scoped**: public fund (`POST /public/deals/:shareToken/fund`) — share token plus a transient wallet key funds the hold; Es accepted-hold verification is required (`503` if the checker is unavailable). Milestone accept-next/reject/exit and payout reset live under `/public` but require the signed-in client email to match the deal (reject/exit post-submission go to review, not a money move).
- **Freelancer-scoped**: submit, payee-invoice, share-link, milestone create/update (must be deal owner)
- **Participant-scoped (exit)**: `POST /deals/:dealID/exit` accepts freelancer owner **or** client by email match (symmetric exit; pre-submission refunds, post-submission → dispute)
- **Generic status PATCH**: freelancer-only but **blocked** from money states
  (`locked`, `released`, `disputed`, `refunded`)
- **Operator-scoped**: dispute queue, deal resolve, milestone resolve (`POST /disputes/deals/:dealID/milestones/:milestoneID/resolve`), reconcile