# Ganji in Bitcoin and Lightning Terms

This guide explains what happens to the money in a Ganji deal, what the two
different invoices do, and what the app does—and does not—guarantee.

## The short version

Ganji organizes work and milestone-based payments. A client funds a milestone
through Lightning. The payment is held as an unresolved Lightning payment while
the freelancer does the work. After the client approves, Ganji settles that
hold and pays the freelancer's Lightning invoice.

Ganji does not create an on-chain Bitcoin transaction for each deal. It uses
Lightning hold invoices and the configured escrow node. This is not a
trustless Bitcoin contract or a multisig: the service and escrow-node operator
are trusted to settle, pay, cancel, and handle disputes as described below.

## Bitcoin and Lightning vocabulary

- **Bitcoin (BTC):** The currency and base-layer network. Ganji's deal payments
  use Lightning, not direct on-chain transactions.
- **Satoshi (sat):** One hundred-millionth of a bitcoin (0.00000001 BTC). Deal
  and milestone amounts are stated in sats.
- **Lightning Network:** A payment network built on Bitcoin payment channels.
  Payments route through channels rather than being recorded as individual
  on-chain transactions.
- **BOLT11 invoice:** A Lightning payment request, often shown as text beginning
  with `lnbc` (mainnet) or `lntb`/`lnbcrt` for other networks. It is not a
  Bitcoin address and is not itself a payment. A payer's wallet uses it to
  attempt a Lightning payment.
- **HTLC:** A Hash Time-Locked Contract. In this flow, the recipient can keep a
  payment accepted but unsettled for a limited time, then settle it or cancel
  it. The hold behavior depends on the configured Lightning node; it is not a
  general feature that turns every Lightning invoice into trustless escrow.
- **Preimage and payment hash:** The preimage is a secret value; its SHA-256
  hash is used to tie the hold invoice to that secret. Revealing the preimage
  is part of settling the hold. Ganji stores it on the backend, encrypted when
  `PREIMAGE_ENCRYPTION_KEY` is configured, and does not expose it in deal views.

## There are two different invoices

The invoices have different senders, purposes, and directions. Do not mix them
up.

### 1. The client's hold invoice: funds the milestone

Ganji creates this invoice on the configured escrow node for the milestone's
exact amount. The freelancer shares the deal link; the client can pay the
invoice from a Lightning wallet or use the linked-wallet option when available.

Once paid, the hold must be verified as **accepted and not settled** before
Ganji shows the milestone as funded / **Funds Held**. A wallet or provider
reporting simply “paid” is not enough on its own. The sats have not yet been
released to the freelancer.

In a milestone deal, each milestone has its own hold invoice. M1 is funded
first; the client funds M2 after M1 is released, and so on. Approving M1 does
not automatically charge the client for M2.

### 2. The freelancer's payout invoice: receives the milestone payment

This is a regular, fixed-amount Lightning invoice created by the freelancer's
wallet. The freelancer saves it on the deal as the destination for a future
payout. **Saving the invoice does not charge the client or move any sats.**

The invoice must:

1. Be a valid, fixed-amount Lightning invoice.
2. Match the active milestone's amount exactly, in sats.
3. Stay valid through the milestone's review window and the app's one-day
   allowance.

When replacing an invoice, generate one for the active milestone or paste one
with that milestone's exact amount and sufficient expiry. An invoice for the
whole deal or a different milestone amount will be rejected.

## A deal, step by step

1. **Agree on the work.** The freelancer creates a deal with the client, the
   amount, milestone schedule, and payout invoice. The freelancer shares the
   deal link with the client. Anyone who gets that link can view the public
   deal details and funding invoice.
2. **Fund M1.** The client pays M1's hold invoice over Lightning. Ganji checks
   the escrow node's state before showing the funds as held.
3. **Do the work.** The freelancer uploads or links deliverables and submits
   the milestone. Attaching a link is evidence of work; it does not pay or
   release sats.
4. **Review and decide.** The client reviews the submission. If they approve,
   Ganji settles the hold using the stored preimage and pays the freelancer's
   saved payout invoice over Lightning.
5. **Continue or finish.** Once M1 is released, the client can fund M2. The same
   cycle repeats. The deal is released when its final milestone is released.
6. **If there is a dispute.** A rejection after submission does not automatically
   refund the client or pay the freelancer. The hold remains unresolved for
   operator review. A resolution releases the payment to the freelancer or
   cancels/refunds the hold, depending on the decision.

Lightning routing and provider availability still matter. The receiving wallet
must be able to accept the payout, and a route with sufficient channel liquidity
must be available when payment is made. A timeout does not prove a payout failed;
Ganji tracks ambiguous attempts to avoid accidentally paying twice.

## What that expiry error means

For example:

> invalid input: payee invoice expires `2027-01-08T23:59:58Z`, before the
> milestone review window ends `2027-01-08T23:59:59Z`; generate an invoice
> valid through `2027-01-08T23:59:59Z`

That invoice expires one second too early, so Ganji rejects it rather than risk
reaching the end of the review period with an unpayable payout invoice. BOLT11
expiry uses whole-second timestamps; calculating the remaining lifetime on the
browser and then creating the invoice on a wallet can lose a second to rounding
and request delay.

Invoices generated by Ganji now include a one-minute safety margin, so they
should extend past the required deadline. An invoice that was already generated
with the shorter expiry does not change; generate a fresh invoice and save that
one. The error happens before the invoice is stored.

## What Ganji does not mean

- **Not an on-chain escrow:** the deal does not create a Bitcoin transaction
  every time it is funded or released.
- **Not trustless custody:** the escrow node and service/operator have an
  important role in settling, cancelling, and resolving held payments.
- **Not an invoice-as-payment:** copying, saving, or attaching an invoice does
  not send sats. The payer must make a Lightning payment.
- **Not an automatic refund on rejection:** post-submission rejection freezes
  the hold for review; it does not itself cancel the payment.
- **Not a guarantee of instant payment:** Lightning routing, liquidity, wallet
  uptime, invoice expiry, and node/provider availability can affect timing.

For implementation details, see [Money Flow](./MONEY_FLOW.md) and
[Deal Lifecycle](./DEAL_LIFECYCLE.md).
