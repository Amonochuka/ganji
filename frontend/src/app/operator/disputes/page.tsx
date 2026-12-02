"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { api, type DealView, type OperatorAssist } from "@/lib/api/api-client";
import { getMilestoneStatusClass, getMilestoneStatusLabel } from "@/app/deals/[dealId]/deal-ui";
import { useAuth } from "@/lib/auth/auth-context";
import { formatCurrency } from "@/lib/utils/format";

export default function OperatorDisputesPage() {
  const router = useRouter();
  const { tokens, user, isLoading: authLoading } = useAuth();
  const [disputes, setDisputes] = useState<DealView[]>([]);
  const [assists, setAssists] = useState<OperatorAssist[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionLoading, setActionLoading] = useState<string | null>(null);

  useEffect(() => {
    if (authLoading) return;
    if (!tokens) {
      router.push("/login");
      return;
    }
    if (user && !user.is_operator) {
      router.push("/dashboard");
      return;
    }
    fetchDisputes();
  }, [authLoading, tokens, user, router]);

  async function fetchDisputes() {
    if (!tokens) return;
    try {
      setIsLoading(true);
      setError(null);
      const [disputeRes, assistRes] = await Promise.all([
        api.listDisputes(tokens.access_token),
        api.listAssists(tokens.access_token),
      ]);
      setDisputes(disputeRes.disputes);
      setAssists(assistRes.assists ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load disputes");
    } finally {
      setIsLoading(false);
    }
  }

  async function handleResolveAssist(assistId: string, resolution: "release" | "refund") {
    if (!tokens) return;
    if (
      resolution === "release" &&
      !window.confirm(
        "Confirm the client was notified and had a reasonable window to respond (or hold expiry is imminent) before releasing escrow to the freelancer?",
      )
    ) {
      return;
    }
    setActionLoading("assist-" + assistId + resolution);
    setError(null);
    try {
      await api.resolveAssist(assistId, resolution, tokens.access_token);
      await fetchDisputes();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Assist resolve failed");
    } finally {
      setActionLoading(null);
    }
  }

  async function handleResolve(dealId: string, resolution: "release" | "refund") {
    if (!tokens) return;
    setActionLoading(dealId + resolution);
    setError(null);
    try {
      await api.resolveDispute(dealId, resolution, tokens.access_token);
      await fetchDisputes();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Resolve failed");
    } finally {
      setActionLoading(null);
    }
  }

  async function handleResolveMilestone(
    dealId: string,
    milestoneId: string,
    resolution: "release" | "refund",
  ) {
    if (!tokens) return;
    setActionLoading(milestoneId + resolution);
    setError(null);
    try {
      await api.resolveMilestone(dealId, milestoneId, resolution, tokens.access_token);
      await fetchDisputes();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Milestone resolve failed");
    } finally {
      setActionLoading(null);
    }
  }

  return (
    <main className="flex min-h-screen flex-col bg-vault-bg">
      <header className="border-b border-vault-border bg-vault-bg/80 backdrop-blur-sm sticky top-0 z-50">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between px-6">
          <Link href="/dashboard" className="brand-wordmark" aria-label="Ganji Dashboard">ganji</Link>
          <nav className="flex items-center gap-4">
            <span className="text-sm text-ink-300 hidden sm:block">{user?.display_name}</span>
          </nav>
        </div>
      </header>
      <div className="flex-1 px-6 py-10 md:py-16">
        <div className="mx-auto max-w-5xl">
          <Link href="/dashboard" className="inline-flex items-center gap-2 text-sm text-ink-500 hover:text-ink-300 mb-6 block">
            ← Dashboard
          </Link>
          <h1 className="font-display text-3xl font-semibold text-ink-100 mb-6">Dispute Queue</h1>

          {error && <div className="vault-card p-6 border-red-600/30 text-red-400 mb-6">{error}</div>}

          {isLoading ? (
            <div className="flex items-center justify-center py-12">
              <div className="h-8 w-8 animate-spin rounded-full border-2 border-gold-500 border-t-transparent" />
            </div>
          ) : disputes.length === 0 ? (
            <div className="vault-card p-8 text-center text-ink-500">No disputed deals.</div>
          ) : (
            <div className="space-y-4">
              {disputes.map((d) => {
                const milestones = d.milestones ?? [];
                const disputedMilestones = milestones.filter(
                  (m) => m.status === "disputed" || m.status === "rejected",
                );
                return (
                  <div key={d.id} className="vault-card p-6 vault-seam">
                    <div className="flex items-start justify-between gap-4 mb-3">
                      <div>
                        <h3 className="font-display text-lg font-semibold text-ink-100">{d.title}</h3>
                        <p className="text-sm text-ink-500 font-mono">{d.client_email}</p>
                      </div>
                      <span className="text-sm font-mono text-ink-300">{formatCurrency(d.amount_sats)}</span>
                    </div>
                    {d.dispute_reason && (
                      <p className="text-sm text-ink-300 mb-4">Reason: {d.dispute_reason}</p>
                    )}

                    {milestones.length > 0 && (
                      <div className="mb-4 space-y-2">
                        {milestones.map((m) => {
                          const needsResolution =
                            m.status === "disputed" || m.status === "rejected";
                          return (
                            <div
                              key={m.id}
                              className="rounded-lg border border-vault-border bg-vault-raised/40 p-3"
                            >
                              <div className="flex flex-wrap items-center justify-between gap-2">
                                <div>
                                  <span className="text-sm font-medium text-ink-100">
                                    M{m.order}: {m.title}
                                  </span>
                                  <span className="ml-2 text-xs font-mono text-ink-400">
                                    {formatCurrency(m.amount_sats)}
                                  </span>
                                </div>
                                <span
                                  className={`inline-flex items-center px-2 py-0.5 rounded text-xs font-medium border ${getMilestoneStatusClass(m.status)}`}
                                >
                                  {getMilestoneStatusLabel(m.status)}
                                </span>
                              </div>
                              {needsResolution && (
                                <div className="mt-3 flex flex-wrap gap-2">
                                  <Button
                                    size="sm"
                                    onClick={() =>
                                      handleResolveMilestone(d.id, m.id, "release")
                                    }
                                    disabled={!!actionLoading}
                                    isLoading={actionLoading === m.id + "release"}
                                  >
                                    Release M{m.order} to freelancer
                                  </Button>
                                  <Button
                                    size="sm"
                                    variant="danger"
                                    onClick={() =>
                                      handleResolveMilestone(d.id, m.id, "refund")
                                    }
                                    disabled={!!actionLoading}
                                    isLoading={actionLoading === m.id + "refund"}
                                  >
                                    Refund M{m.order} to client
                                  </Button>
                                </div>
                              )}
                            </div>
                          );
                        })}
                      </div>
                    )}

                    <div className="flex flex-wrap gap-3">
                      {disputedMilestones.length === 0 && (
                        <>
                          <Button
                            onClick={() => handleResolve(d.id, "release")}
                            disabled={!!actionLoading}
                            isLoading={actionLoading === d.id + "release"}
                          >
                            Release to freelancer
                          </Button>
                          <Button
                            variant="danger"
                            onClick={() => handleResolve(d.id, "refund")}
                            disabled={!!actionLoading}
                            isLoading={actionLoading === d.id + "refund"}
                          >
                            Refund to client
                          </Button>
                        </>
                      )}
                      <Link href={`/operator/deals/${d.id}/reconcile`}>
                        <Button variant="ghost" size="sm">Reconcile payout</Button>
                      </Link>
                    </div>
                  </div>
                );
              })}
            </div>
          )}

          <h2 className="font-display text-2xl font-semibold text-ink-100 mt-12 mb-4">
            Freelancer Assistance Requests
          </h2>
          {assists.length === 0 ? (
            <div className="vault-card p-6 text-center text-ink-500">
              No operator assistance requests.
            </div>
          ) : (
            <div className="space-y-4">
              {assists.map((a) => (
                <div key={a.id} className="vault-card p-6 vault-seam">
                  <div className="flex flex-wrap items-start justify-between gap-4 mb-2">
                    <div>
                      <Link
                        href={`/deals/${a.deal_id}`}
                        className="font-mono text-sm text-gold-400 hover:underline"
                      >
                        Deal {a.deal_id}
                      </Link>
                      <p className="text-xs text-ink-500 font-mono mt-1">
                        Requested {new Date(a.created_at).toLocaleString()}
                      </p>
                    </div>
                    <span
                      className={`inline-flex items-center px-2.5 py-0.5 rounded text-xs font-medium border ${
                        a.status === "pending"
                          ? "bg-yellow-600/20 text-yellow-400 border-yellow-600/30"
                          : "bg-green-600/20 text-green-400 border-green-600/30"
                      }`}
                    >
                      {a.status}
                    </span>
                  </div>
                  <p className="text-sm text-ink-200 mb-3">{a.reason}</p>
                  {a.status === "pending" ? (
                    <div className="space-y-2">
                      <p className="text-xs text-ink-400">
                        The client was notified when this request was submitted. Verify client response or hold expiry before releasing.
                      </p>
                      <div className="flex flex-wrap gap-2">
                        <Button
                          size="sm"
                          onClick={() => handleResolveAssist(a.id, "release")}
                          disabled={!!actionLoading}
                          isLoading={actionLoading === "assist-" + a.id + "release"}
                        >
                          Release to freelancer
                        </Button>
                        <Button
                          size="sm"
                          variant="danger"
                          onClick={() => handleResolveAssist(a.id, "refund")}
                          disabled={!!actionLoading}
                          isLoading={actionLoading === "assist-" + a.id + "refund"}
                        >
                          Refund to client
                        </Button>
                      </div>
                    </div>
                  ) : (
                    <p className="text-xs text-ink-500 font-mono">
                      Resolved{a.resolved_by ? ` by ${a.resolved_by}` : ""}
                      {a.resolved_at ? ` at ${new Date(a.resolved_at).toLocaleString()}` : ""}
                    </p>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
