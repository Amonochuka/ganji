"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState, type FormEvent } from "react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { WalletLinkDialog } from "@/components/deals/wallet-link-dialog";
import { Input } from "@/components/ui/input";
import { FormBanner } from "@/components/ui/form-banner";
import { api, type CreateDealRequest } from "@/lib/api/api-client";
import { useAuth } from "@/lib/auth/auth-context";
import { formatCurrency } from "@/lib/utils/format";

type MilestoneDraft = { title: string; amount_sats: string; review_days: string; payee_invoice?: string; work_start_date: string; work_due_date: string };

function dateInputOffset(days: number) {
  const date = new Date();
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

function scheduleDays(start: string, due: string) {
  const startMs = Date.parse(`${start}T00:00:00.000Z`);
  const dueMs = Date.parse(`${due}T23:59:59.000Z`);
  if (!Number.isFinite(startMs) || !Number.isFinite(dueMs) || dueMs <= startMs) return 0;
  return Math.floor((dueMs - startMs) / 86400000) + 1;
}

// Invoice lifetime = work due date + client review window + one-day allowance,
// so a payout invoice is still payable if the client approves on the final
// review day. The due date alone is only the submission deadline.
function invoiceExpirySeconds(date: string, reviewDays: number) {
  const dueAt = Date.parse(`${date}T23:59:59.000Z`);
  if (!Number.isFinite(dueAt)) return 0;
  const expiresAt = dueAt + (reviewDays + 1) * 86400000;
  const remainingSeconds = Math.ceil((expiresAt - Date.now()) / 1000);
  return remainingSeconds > 0 ? remainingSeconds + 60 : 0;
}

export default function CreateDealPage() {
  const router = useRouter();
  const { user, tokens, isLoading: authLoading } = useAuth();

  const [title, setTitle] = useState("");
  const [sourcePlatform, setSourcePlatform] = useState("");
  const [clientEmail, setClientEmail] = useState("");
  const [payeeInvoice, setPayeeInvoice] = useState("");
  const [walletURL, setWalletURL] = useState("");
  const [walletKey, setWalletKey] = useState("");
  const [invoiceNotice, setInvoiceNotice] = useState<string | null>(null);
  const [isWalletDialogOpen, setIsWalletDialogOpen] = useState(false);
  const [isGeneratingInvoice, setIsGeneratingInvoice] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [milestoneMode, setMilestoneMode] = useState(false);
  const [milestones, setMilestones] = useState<MilestoneDraft[]>([{ title: "", amount_sats: "", review_days: "7", work_start_date: dateInputOffset(0), work_due_date: dateInputOffset(7) }]);

  useEffect(() => {
    if (authLoading) return;
    if (!tokens) router.push("/login");
  }, [authLoading, tokens, router]);

  if (!authLoading && tokens && user?.is_operator) {
    return (
      <main className="flex min-h-screen flex-col bg-vault-bg">
        <header className="border-b border-vault-border bg-vault-bg/95 sticky top-0 z-50">
          <div className="mx-auto flex h-16 max-w-7xl items-center justify-between px-6">
            <Link href="/dashboard" className="brand-wordmark" aria-label="Ganji Dashboard">ganji</Link>
          </div>
        </header>
        <div className="flex-1 px-6 py-12">
          <div className="mx-auto max-w-xl vault-card p-8 text-center">
            <h1 className="font-display text-2xl font-semibold text-ink-100 mb-2">Operator accounts cannot create deals</h1>
            <p className="text-ink-500 mb-6">Use the operator dashboard for triage, disputes, and reconciliation.</p>
            <Link href="/dashboard"><Button>Back to Dashboard</Button></Link>
          </div>
        </div>
      </main>
    );
  }

  const platforms = [
    "Upwork", "Fiverr", "Freelancer.com", "Toptal", "Guru", "PeoplePerHour", "Direct Client", "Other",
  ];

  const milestonesTotal = milestones.reduce((sum, m) => {
    const n = /^\d+$/.test(m.amount_sats.trim()) ? parseInt(m.amount_sats, 10) : 0;
    return sum + n;
  }, 0);

  function updateMilestone(i: number, patch: Partial<MilestoneDraft>) {
    setMilestones((prev) => prev.map((m, idx) => {
      if (idx !== i) return m;
      const next = { ...m, ...patch };
      if (patch.amount_sats !== undefined && patch.amount_sats !== m.amount_sats) next.payee_invoice = undefined;
      return next;
    }));
  }
  function addMilestone() {
    setMilestones((prev) => [...prev, { title: `Milestone ${prev.length + 1}`, amount_sats: "", review_days: "7", work_start_date: dateInputOffset(0), work_due_date: dateInputOffset(7) }]);
  }
  function removeMilestone(i: number) {
    setMilestones((prev) => (prev.length <= 1 ? prev : prev.filter((_, idx) => idx !== i)));
  }

  function openWalletDialog() {
    setError(null);
    setInvoiceNotice(null);
    setWalletURL("");
    setWalletKey("");
    setIsWalletDialogOpen(true);
  }

  function closeWalletDialog() {
    setIsWalletDialogOpen(false);
    setWalletKey("");
    setError(null);
  }

  async function handleGenerateInvoice() {
    setError(null);
    setInvoiceNotice(null);
    if (!walletURL.trim() || !walletKey.trim()) {
      setError("Enter your wallet URL and invoice key");
      return;
    }

    const target = {
      amount: /^\d+$/.test(milestones[0].amount_sats.trim()) ? parseInt(milestones[0].amount_sats, 10) : 0,
      dueDate: milestones[0].work_due_date,
      reviewDays: /^\d+$/.test(milestones[0].review_days.trim()) ? parseInt(milestones[0].review_days, 10) : 0,
      memo: milestoneMode
        ? `${title.trim() || "Ganji payout"} — M1: ${milestones[0].title.trim() || "Milestone 1"}`
        : (title.trim() || "Ganji payout"),
    };

    if (target.amount <= 0) {
      setError("Enter a positive amount for M1 before generating an invoice");
      return;
    }
    if (target.reviewDays < 1 || target.reviewDays > 365) {
      setError("The review window for M1 must be between 1 and 365 days");
      return;
    }
    if (invoiceExpirySeconds(target.dueDate, target.reviewDays) <= 0) {
      setError("The due date for M1 plus its review window must be in the future before generating an invoice");
      return;
    }

    setIsGeneratingInvoice(true);
    try {
      const res = await api.generateInvoice(
        {
          wallet_url: walletURL.trim(),
          wallet_key: walletKey.trim(),
          amount_sats: target.amount,
          memo: target.memo,
          expiry_seconds: invoiceExpirySeconds(target.dueDate, target.reviewDays),
        },
        tokens!.access_token
      );
      if (milestoneMode) {
        setMilestones((prev) =>
          prev.map((m, i) => (i === 0 ? { ...m, payee_invoice: res.invoice.bolt11 } : { ...m, payee_invoice: undefined }))
        );
      } else {
        setMilestones((prev) =>
          prev.map((m, i) => (i === 0 ? { ...m, payee_invoice: res.invoice.bolt11 } : m))
        );
      }
      setPayeeInvoice(res.invoice.bolt11);
      closeWalletDialog();
      setInvoiceNotice(
        milestoneMode
          ? "Generated M1 payout invoice. Later milestones generate their own payout invoices independently when funded."
          : "Payout invoice generated and filled in below."
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to generate invoice. Try again.");
    } finally {
      setIsGeneratingInvoice(false);
    }
  }

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    setError(null);

    if (!title.trim()) return setError("Deal title is required");
    if (!sourcePlatform) return setError("Select the source platform");
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(clientEmail.trim())) return setError("Enter a valid client email");
    if (!/^ln(bc|tb|tbs)/i.test(payeeInvoice.trim())) return setError("Payee invoice must be a valid Lightning invoice");

    const draftMilestones: MilestoneDraft[] = milestones;
    const parsed = draftMilestones.map((m, idx) => {
      const days = scheduleDays(m.work_start_date, m.work_due_date);
      return {
        title: m.title.trim() || `Milestone ${idx + 1}`,
        amount_sats: /^\d+$/.test(m.amount_sats.trim()) ? parseInt(m.amount_sats, 10) : 0,
        delivery_days: days,
        review_days: /^\d+$/.test(m.review_days.trim()) ? parseInt(m.review_days, 10) : 0,
        payee_invoice: idx === 0 ? (m.payee_invoice || payeeInvoice).trim() : (m.payee_invoice || "").trim(),
        work_start_at: `${m.work_start_date}T00:00:00.000Z`,
        work_due_at: `${m.work_due_date}T23:59:59.000Z`,
      };
    });
    if (parsed.length === 0) return setError("Add at least one milestone");
    if (parsed.some((m) => !m.title || m.amount_sats <= 0)) return setError("Each milestone needs a title and positive sats amount");
    if (parsed.some((m) => m.delivery_days < 1 || m.delivery_days > 3650)) return setError("Each milestone needs a start date and a later due date within 3650 days");
    if (parsed.some((m) => m.review_days < 1 || m.review_days > 365)) return setError("Each milestone needs a review window between 1 and 365 days");
    if (parsed.some((m, idx) => invoiceExpirySeconds(draftMilestones[idx].work_due_date, m.review_days) <= 0)) return setError("Every milestone due date plus its review window must be in the future");

    const amount = parsed.reduce((sum, m) => sum + m.amount_sats, 0);
    const effectivePayeeInvoice = parsed[0].payee_invoice || payeeInvoice.trim();
    const msPayload = parsed.map((m, idx) => ({
      ...m,
      payee_invoice: idx === 0 ? effectivePayeeInvoice : (m.payee_invoice || undefined),
    }));

    setIsSubmitting(true);
    try {
      const data: CreateDealRequest = {
        title: title.trim(),
        amount_sats: amount,
        source_platform: sourcePlatform,
        client_email: clientEmail.trim().toLowerCase(),
        payee_invoice: effectivePayeeInvoice,
        milestones: msPayload,
      };
      const res = await api.createDeal(data, tokens!.access_token);
      router.push(`/deals/${res.deal.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create deal. Try again.");
    } finally {
      setIsSubmitting(false);
    }
  }

  if (authLoading) {
    return (
      <main className="flex min-h-screen flex-col items-center justify-center bg-vault-bg px-6">
        <div className="h-8 w-8 animate-spin rounded-full border-2 border-gold-500 border-t-transparent" />
      </main>
    );
  }

  if (!tokens) {
    return (
      <main className="flex min-h-screen flex-col items-center justify-center bg-vault-bg px-6">
        <p className="text-ink-500">Redirecting to login...</p>
      </main>
    );
  }

  return (
    <main className="flex min-h-screen flex-col bg-vault-bg">
      <header className="border-b border-vault-border bg-vault-bg/80 backdrop-blur-sm sticky top-0 z-50">
        <div className="mx-auto flex h-16 max-w-3xl items-center justify-between px-6">
          <Link href="/dashboard" className="brand-wordmark" aria-label="Ganji Dashboard">ganji</Link>
        </div>
      </header>

      <div className="flex-1 flex items-center justify-center px-6 py-12">
        <div className="w-full max-w-2xl">
          <div className="mb-8 text-center">
            <Link href="/dashboard" className="inline-flex items-center gap-2 text-sm text-ink-500 hover:text-ink-300 mb-6 block text-left">← Back to Dashboard</Link>
            <h1 className="font-display text-3xl font-semibold text-ink-100 mb-2">Create New Deal</h1>
            <p className="text-ink-500">Set up Lightning escrow. Every deal has at least one dated milestone — enable splitting for sequential holds (M1 funded/released, then M2, etc.).</p>
          </div>

          <div className="vault-card p-6 md:p-8 vault-seam">
            <form onSubmit={handleSubmit} className="flex flex-col gap-5" noValidate>
              {error && <FormBanner message={error} />}

              <Input label="Deal Title" type="text" name="title" autoComplete="off" required value={title} onChange={(e) => setTitle(e.target.value)} placeholder="e.g., React Dashboard Redesign" />

              <div className="rounded-lg border border-vault-border p-4 space-y-3">
                <label className="flex items-center gap-2 text-sm text-ink-200">
                  <input type="checkbox" checked={milestoneMode} onChange={(e) => setMilestoneMode(e.target.checked)} />
                  Split into sequential milestones (per-milestone escrow holds)
                </label>
                <div className="space-y-3">
                  {milestoneMode && (
                    <p className="text-xs text-ink-500">Client funds M1 first; after release, M2 is funded. Total: <span className="font-mono text-ink-200">{formatCurrency(milestonesTotal)}</span></p>
                  )}
                  {milestones.map((m, i) => (
                    <div key={i} className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-12 gap-2 items-end">
                      {milestoneMode && (
                        <div className="md:col-span-3">
                          <Input label={i === 0 ? "Milestone title" : `Milestone ${i + 1} title`} type="text" value={m.title} onChange={(e) => updateMilestone(i, { title: e.target.value })} placeholder={`Milestone ${i + 1}`} />
                        </div>
                      )}
                      <div className={milestoneMode ? "md:col-span-2" : "md:col-span-4"}>
                        <Input label={milestoneMode && i > 0 ? `Milestone ${i + 1} sats` : "Amount (sats)"} type="number" value={m.amount_sats} onChange={(e) => updateMilestone(i, { amount_sats: e.target.value })} placeholder="250000" min="1" />
                      </div>
                      <div className={milestoneMode ? "md:col-span-2" : "md:col-span-3"}>
                        <Input label="Work start date" type="date" value={m.work_start_date} onChange={(e) => updateMilestone(i, { work_start_date: e.target.value })} />
                      </div>
                      <div className={milestoneMode ? "md:col-span-2" : "md:col-span-3"}>
                        <Input label="Work due date" type="date" value={m.work_due_date} onChange={(e) => updateMilestone(i, { work_due_date: e.target.value })} />
                      </div>
                      <div className="md:col-span-2">
                        <Input label={milestoneMode ? `M${i + 1} review (days)` : "Review (days)"} type="number" value={m.review_days} onChange={(e) => updateMilestone(i, { review_days: e.target.value })} placeholder="7" min="1" max="365" />
                      </div>
                      {milestoneMode && (
                        <div className="md:col-span-1">
                          <Button type="button" variant="ghost" size="sm" onClick={() => removeMilestone(i)} disabled={milestones.length <= 1}>Remove</Button>
                        </div>
                      )}
                      {m.payee_invoice && <p className="md:col-span-12 text-xs text-green-400">Payout invoice ready{milestoneMode ? ` for M${i + 1}` : ""}.</p>}
                    </div>
                  ))}
                  <p className="text-xs text-ink-500">
                    Work start/due dates define the submission window ({scheduleDays(milestones[0].work_start_date, milestones[0].work_due_date) || "—"} days). After the due date the client has the review window above to approve or reject. Escrow hold and payout invoices stay valid until due date + review window + 1 day allowance.
                  </p>
                  {milestoneMode && (
                    <Button type="button" variant="outline" size="sm" onClick={addMilestone}>Add milestone</Button>
                  )}
                </div>
              </div>

              <div>
                <label className="block text-sm font-medium text-ink-300 mb-1.5">Source Platform</label>
                <select name="source_platform" required value={sourcePlatform} onChange={(e) => setSourcePlatform(e.target.value)} className="w-full rounded-lg border border-vault-border bg-vault-raised px-4 py-2.5 text-sm text-ink-100 placeholder-ink-500 focus:border-gold-500 focus:outline-none focus:ring-2 focus:ring-gold-500/30 appearance-none">
                  <option value="">Select platform</option>
                  {platforms.map((p) => (<option key={p} value={p}>{p}</option>))}
                </select>
              </div>

              <Input label="Client Email" type="email" name="client_email" autoComplete="email" required value={clientEmail} onChange={(e) => setClientEmail(e.target.value)} placeholder="client@company.com" />

              <div>
                <label className="block text-sm font-medium text-ink-300 mb-1.5">{milestoneMode ? "Your Payee Invoice (Lightning, M1)" : "Your Payee Invoice (Lightning)"}</label>
                <textarea name="payee_invoice" required value={payeeInvoice} onChange={(e) => setPayeeInvoice(e.target.value)} placeholder="lnbc500000u1p3... (your Lightning invoice for receiving payment)" rows={3} className="w-full rounded-lg border border-vault-border bg-vault-raised px-4 py-2.5 text-sm text-ink-100 placeholder-ink-500 focus:border-gold-500 focus:outline-none focus:ring-2 focus:ring-gold-500/30 font-mono text-xs resize-none" />
                <p className="mt-1.5 text-xs text-ink-500">{milestoneMode ? "Payout invoice for Milestone 1 only. Later milestones generate their own payout invoices independently once funded." : "Generate a receive invoice from your Lightning wallet (Zap, Phoenix, Breez, etc.)"}</p>
              </div>

              <div className="rounded-lg border border-vault-border p-4 space-y-3">
                <p className="text-sm font-medium text-ink-200">Generate payout invoice with LNbits</p>
                <p className="text-xs text-ink-500">Link your wallet when you are ready; Ganji creates one exact-amount invoice {milestoneMode ? "for M1" : "for the deal"} and fills the field below.</p>
                <Button type="button" variant="outline" size="sm" onClick={openWalletDialog} disabled={isSubmitting}>
                  {milestoneMode ? "Generate M1 payout invoice" : "Generate payout invoice"}
                </Button>
                {invoiceNotice && <p className="text-xs text-green-400">{invoiceNotice}</p>}
              </div>

              <Button type="submit" isLoading={isSubmitting} size="lg" className="w-full">Create Deal</Button>
            </form>
          </div>

          <p className="mt-6 text-center text-xs text-ink-700">Every deal is backed by a dated Lightning escrow hold. Single-milestone deals use one hold; splitting creates sequential holds — M1 is funded and released before M2 is funded.</p>
        </div>
      </div>

      <WalletLinkDialog
        open={isWalletDialogOpen}
        title="Link wallet to generate payout invoice"
        walletURL={walletURL}
        walletKey={walletKey}
        keyLabel="Wallet invoice key"
        keyPlaceholder="LNbits invoice key"
        submitLabel="Generate invoice"
        error={error}
        isSubmitting={isGeneratingInvoice}
        onClose={closeWalletDialog}
        onWalletURLChange={setWalletURL}
        onWalletKeyChange={setWalletKey}
        onSubmit={handleGenerateInvoice}
      />
    </main>
  );
}
