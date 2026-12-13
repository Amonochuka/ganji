"use client";

import { useEffect, useState } from "react";
import { useParams, useRouter } from "next/navigation";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { api, type DealView, type MilestoneView } from "@/lib/api/api-client";
import { useAuth } from "@/lib/auth/auth-context";

export default function ReconcilePage() {
  const params = useParams();
  const router = useRouter();
  const dealId = params.dealId as string;
  const { tokens, user, isLoading: authLoading } = useAuth();
  const [deal, setDeal] = useState<DealView | null>(null);
  const [milestones, setMilestones] = useState<MilestoneView[]>([]);
  const [milestoneId, setMilestoneId] = useState("");
  const [action, setAction] = useState<"confirm_payout" | "reset_payout">("reset_payout");
  const [payoutId, setPayoutId] = useState("");
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (authLoading) return;
    if (!tokens) { router.push("/login"); return; }
    if (user && !user.is_operator) { router.push("/dashboard"); return; }
    (async () => {
      try {
        setIsLoading(true);
        const [dRes, mRes] = await Promise.all([
          api.getDeal(dealId, tokens.access_token),
          api.listMilestones(dealId, tokens.access_token),
        ]);
        setDeal(dRes.deal);
        setMilestones(mRes.milestones || []);
        const candidate = (mRes.milestones || []).find((m) => m.payout_reset_available || m.status === "work_submitted" || m.status === "completed");
        setMilestoneId(candidate?.id || mRes.milestones?.[0]?.id || "");
      } catch (err) {
        setError(err instanceof Error ? err.message : "Failed to load deal");
      } finally {
        setIsLoading(false);
      }
    })();
  }, [authLoading, tokens, user, dealId, router]);

  async function handleSubmit() {
    if (!tokens || !milestoneId) return;
    setSubmitting(true); setError(null); setSuccess(null);
    try {
      await api.reconcileMilestonePayout(dealId, milestoneId, action, action === "confirm_payout" ? payoutId : undefined, tokens.access_token);
      const [dRes, mRes] = await Promise.all([api.getDeal(dealId, tokens.access_token), api.listMilestones(dealId, tokens.access_token)]);
      setDeal(dRes.deal); setMilestones(mRes.milestones || []);
      setSuccess("Milestone reconciled successfully");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Reconcile failed");
    } finally { setSubmitting(false); }
  }

  return (
    <main className="flex min-h-screen flex-col bg-vault-bg">
      <header className="border-b border-vault-border bg-vault-bg/80 backdrop-blur-sm sticky top-0 z-50">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between px-6">
          <Link href="/dashboard" className="brand-wordmark" aria-label="Ganji Dashboard">ganji</Link>
        </div>
      </header>
      <div className="flex-1 px-6 py-10 md:py-16">
        <div className="mx-auto max-w-2xl">
          <Link href="/operator/disputes" className="inline-flex items-center gap-2 text-sm text-ink-500 hover:text-ink-300 mb-6 block">← Disputes</Link>
          <h1 className="font-display text-3xl font-semibold text-ink-100 mb-6">Reconcile Milestone Payout</h1>
          {isLoading && <div className="flex items-center justify-center py-12"><div className="h-8 w-8 animate-spin rounded-full border-2 border-gold-500 border-t-transparent" /></div>}
          {error && <div className="vault-card p-6 border-red-600/30 text-red-400 mb-6">{error}</div>}
          {success && <div className="vault-card p-6 border-green-600/30 text-green-400 mb-6">{success}</div>}
          {deal && (
            <div className="vault-card p-6 vault-seam space-y-4">
              <h2 className="font-display text-lg font-semibold text-ink-100">{deal.title}</h2>
              <p className="text-sm text-ink-500 font-mono">Deal status: {deal.status}</p>
              <div className="space-y-3">
                <label className="block text-sm text-ink-300">Milestone</label>
                <select value={milestoneId} onChange={(e) => setMilestoneId(e.target.value)} className="w-full rounded-lg border border-vault-border bg-vault-raised px-3 py-2 text-sm text-ink-100">
                  {milestones.map((m) => <option key={m.id} value={m.id}>#{m.order} {m.title} — {m.status}</option>)}
                </select>
              </div>
              <div className="space-y-3">
                <label className="block text-sm text-ink-300">Action</label>
                <select value={action} onChange={(e) => setAction(e.target.value as "confirm_payout" | "reset_payout")} className="w-full rounded-lg border border-vault-border bg-vault-raised px-3 py-2 text-sm text-ink-100">
                  <option value="reset_payout">reset_payout — clear unconfirmed attempt marker</option>
                  <option value="confirm_payout">confirm_payout — record verified payout, release</option>
                </select>
              </div>
              {action === "confirm_payout" && (
                <div className="space-y-3">
                  <label htmlFor="payout-checking-id" className="block text-sm text-ink-300">Payout checking ID (from LNbits)</label>
                  <input id="payout-checking-id" type="text" value={payoutId} onChange={(e) => setPayoutId(e.target.value)} className="w-full rounded-lg border border-vault-border bg-vault-raised px-3 py-2 text-sm font-mono text-ink-300" />
                  <p className="text-xs text-ink-500">
                    Leave blank to verify the saved payment hash when LND tracking is configured; otherwise enter the outgoing payment&apos;s LNbits checking ID.
                  </p>
                </div>
              )}
              <Button onClick={handleSubmit} disabled={submitting || !milestoneId} isLoading={submitting}>Submit</Button>
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
