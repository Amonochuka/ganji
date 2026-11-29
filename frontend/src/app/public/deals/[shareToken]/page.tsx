"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { WalletLinkDialog } from "@/components/deals/wallet-link-dialog";
import { StatusIcon } from "@/components/ui/status-icon";
import { api, type PublicDeal, type Artifact } from "@/lib/api/api-client";
import { useAuth } from "@/lib/auth/auth-context";
import { MilestoneRow, getStatusClass, getStatusLabel, msStatusClass, msStatusLabel } from "./deal-ui";
import { formatCurrency } from "@/lib/utils/format";

export default function PublicDealPage() {
  const params = useParams();
  const shareToken = params.shareToken as string;
  const { tokens, user, isLoading: authLoading } = useAuth();
  const signInHref = `/login?role=client&next=${encodeURIComponent(`/public/deals/${shareToken}`)}`;

  const [deal, setDeal] = useState<PublicDeal | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionLoading, setActionLoading] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [escrowNotice, setEscrowNotice] = useState<string | null>(null);
  const [clientAuthorized, setClientAuthorized] = useState(false);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [fundTarget, setFundTarget] = useState<{ milestoneId?: string; label: string } | null>(null);
  const [walletURL, setWalletURL] = useState("");
  const [walletKey, setWalletKey] = useState("");
  const [walletError, setWalletError] = useState<string | null>(null);

  useEffect(() => {
    fetchDeal();
  }, [shareToken]);

  useEffect(() => {
    if (!deal) return;
    if (["released", "refunded", "disputed"].includes(deal.status)) return;
    const interval = setInterval(() => fetchDeal(true), 5000);
    return () => clearInterval(interval);
  }, [deal?.status, shareToken]);

  useEffect(() => {
    let active = true;
    if (!tokens?.access_token) {
      setClientAuthorized(false);
      return;
    }
    api
      .publicDealAuthorization(shareToken, tokens.access_token)
      .then(() => {
        if (active) setClientAuthorized(true);
      })
      .catch(() => {
        if (active) setClientAuthorized(false);
      });
    return () => {
      active = false;
    };
  }, [shareToken, tokens?.access_token]);

  async function fetchDeal(silent = false) {
    try {
      if (!silent) setIsLoading(true);
      const res = await api.getPublicDeal(shareToken);
      setDeal(res.deal);
      setError(null);
      void fetchArtifacts(silent);
    } catch (err) {
      if (!silent) setError(err instanceof Error ? err.message : "Failed to load deal");
    } finally {
      if (!silent) setIsLoading(false);
    }
  }

  async function fetchArtifacts(silent = true) {
    try {
      const res = await api.listPublicArtifacts(shareToken);
      setArtifacts(res.artifacts);
    } catch (err) {
      if (!silent) {
        setActionError(
          err instanceof Error ? err.message : "Failed to load deliverables",
        );
      }
    }
  }

  function requireClientToken(): string {
    if (!tokens?.access_token) {
      throw new Error("Sign in with the deal's client email to authorize this action.");
    }
    return tokens.access_token;
  }

  async function runAction(key: string, fn: () => Promise<void>) {
    setActionLoading(key);
    setActionError(null);
    try {
      await fn();
      await fetchDeal(true);
      setActionError(null);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : `Failed: ${key}`);
      await fetchDeal(true);
    } finally {
      setActionLoading(null);
    }
  }

  function openFundDialog(milestoneId?: string, label = "this deal") {
    setFundTarget({ milestoneId, label });
    setWalletURL("");
    setWalletKey("");
    setWalletError(null);
    setActionError(null);
  }

  function closeFundDialog() {
    setFundTarget(null);
    setWalletKey("");
    setWalletError(null);
  }

  async function handleFund() {
    if (!fundTarget) return;
    const key = fundTarget.milestoneId ? `fund-${fundTarget.milestoneId}` : "fund";
    setActionLoading(key);
    setActionError(null);
    setWalletError(null);
    try {
      const res = await api.fundPublicDeal(shareToken, {
        wallet_url: walletURL.trim(),
        wallet_key: walletKey.trim(),
        ...(fundTarget.milestoneId ? { milestone_id: fundTarget.milestoneId } : {}),
      });
      setDeal(res.deal);
      closeFundDialog();
    } catch (err) {
      const message = err instanceof Error ? err.message : "Funding failed";
      setActionError(message);
      setWalletError(message);
      await fetchDeal(true);
    } finally {
      setActionLoading(null);
    }
  }

  async function handleApprove() {
    await runAction("approve", async () => {
      const res = await api.publicApproveDeal(shareToken, requireClientToken());
      setDeal(res.deal);
    });
  }

  async function handleResetPayout(milestoneId?: string) {
    const message = milestoneId
      ? "Clear the failed payout attempt for this milestone? This only removes the internal attempt marker. It does not move funds, settle escrow, or change the milestone status. Continue only after confirming the freelancer was not paid."
      : "Clear the failed payout attempt for this deal? This only removes the internal attempt marker. It does not move funds, settle escrow, or change the deal status. Continue only after confirming the freelancer was not paid.";
    if (!window.confirm(message)) return;
    await runAction(milestoneId ? `reset-${milestoneId}` : "reset", async () => {
      const res = await api.publicResetPayout(shareToken, milestoneId, requireClientToken());
      setDeal(res.deal);
    });
  }

  async function handleAcceptNext(milestoneId: string) {
    await runAction(`accept-${milestoneId}`, async () => {
      await api.publicAcceptNextMilestone(shareToken, milestoneId, requireClientToken());
    });
  }

  async function handlePrepareInvoice(milestoneId: string) {
    await runAction(`prepare-${milestoneId}`, async () => {
      const res = await api.preparePublicMilestone(shareToken, milestoneId);
      setDeal(res.deal);
    });
  }

  async function handleCheckEscrowStatus() {
    setActionLoading("check-escrow");
    setActionError(null);
    setEscrowNotice(null);
    try {
      const res = await api.getPublicDeal(shareToken);
      setDeal(res.deal);
      const ms = res.deal.milestones || [];
      if (ms.length > 0) {
        const held = ms.filter((m) =>
          ["funded", "in_progress", "work_submitted", "completed"].includes(m.status),
        );
        const released = ms.filter((m) => m.status === "released");
        if (held.length > 0) {
          setEscrowNotice(
            `Escrow verified: ${held.map((m) => `M${m.order}`).join(", ")} held on the Lightning Network.`,
          );
        } else if (released.length === ms.length) {
          setEscrowNotice("All milestones have been released.");
        } else {
          setEscrowNotice("Escrow check complete: no active hold verified yet for pending milestones.");
        }
      } else if (["locked", "work_submitted", "reviewing"].includes(res.deal.status)) {
        setEscrowNotice("Escrow verified: funds are held on the Lightning Network.");
      } else if (res.deal.status === "released") {
        setEscrowNotice("Escrow already released.");
      } else {
        setEscrowNotice("Escrow check complete: awaiting Lightning hold.");
      }
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Failed to check escrow status");
    } finally {
      setActionLoading(null);
    }
  }

  async function handleReject(milestoneId: string) {
    const reason = prompt("Reason for rejection (required):");
    if (!reason?.trim()) return;
    await runAction(`reject-${milestoneId}`, async () => {
      await api.publicRejectMilestone(shareToken, milestoneId, reason.trim(), requireClientToken());
    });
  }

  async function handleExit() {
    const hasMilestones = (deal?.milestones || []).length > 0;
    const message = hasMilestones
      ? "Exit this deal? If the current milestone has not been submitted/approved, its escrow for that milestone will not be released to the freelancer (refunded/cancelled per policy)."
      : "Exit this deal? The held escrow will be cancelled or refunded, and no payout will be sent to the freelancer.";
    if (!window.confirm(message)) return;
    await runAction("exit", async () => {
      await api.publicExitDeal(shareToken, requireClientToken());
    });
  }

  async function handleDownloadArtifact(artifact: Artifact) {
    setActionLoading(`download-${artifact.id}`);
    setActionError(null);
    try {
      const blob = await api.downloadPublicArtifact(shareToken, artifact.id);
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = artifact.storage_key.split("/").pop() || "artifact";
      document.body.appendChild(anchor);
      anchor.click();
      anchor.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Failed to download artifact");
    } finally {
      setActionLoading(null);
    }
  }

  if (isLoading) {
    return (
      <main className="flex min-h-screen flex-col items-center justify-center bg-vault-bg px-6">
        <div className="w-full max-w-xl text-center">
          <Link href="/" className="logo-gnj inline-block mb-8" aria-label="Ganji Home">ganji</Link>
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-gold-500 border-t-transparent mx-auto" />
          <p className="mt-4 text-ink-500">Loading deal...</p>
        </div>
      </main>
    );
  }

  if (error || !deal) {
    return (
      <main className="flex min-h-screen flex-col items-center justify-center bg-vault-bg px-6">
        <div className="w-full max-w-xl text-center">
          <Link href="/" className="logo-gnj inline-block mb-8" aria-label="Ganji Home">ganji</Link>
          <div className="vault-card p-8 vault-seam">
            <StatusIcon status="search" className="mx-auto mb-4 h-10 w-10 text-ink-500" />
            <h1 className="font-display text-2xl font-semibold text-ink-100 mb-2">Deal Not Found</h1>
            <p className="text-ink-500 mb-6">{error || "This deal link is invalid or has expired."}</p>
            <div className="flex items-center justify-center gap-3">
              <Button variant="ghost" onClick={() => { setError(null); fetchDeal(); }}>Try Again</Button>
              <Link href="/"><Button variant="ghost">Go to Ganji</Button></Link>
            </div>
          </div>
        </div>
      </main>
    );
  }

  const milestones = deal.milestones || [];
  const hasMilestones = milestones.length > 0;
  const isPaid = deal.status === "released";
  const isRefunded = deal.status === "refunded";
  const hasDisputedMilestone = milestones.some(
    (ms) => ms.status === "disputed" || ms.status === "rejected",
  );
  const isDisputed =
    deal.status === "disputed" || (hasMilestones && hasDisputedMilestone);
  const hasExitableMilestone =
    !hasMilestones ||
    milestones.some(
      (ms) =>
        !["released", "refunded", "exited", "disputed"].includes(ms.status),
    );
  const canApproveDeal = deal.status === "work_submitted" || deal.status === "reviewing";
  const fundsHeld = ["locked", "work_submitted", "reviewing"].includes(deal.status);
  const canResetDealPayout = !!deal.payout_reset_available;
  const activeMilestone =
    milestones.find((ms) => !["released", "refunded", "exited"].includes(ms.status)) ||
    milestones[milestones.length - 1];
  const displayMilestoneStatus = hasMilestones ? activeMilestone?.status : undefined;
  const displayStatus = displayMilestoneStatus || deal.status;
  const displayStatusClass = displayMilestoneStatus
    ? `${msStatusClass(displayMilestoneStatus)} border-vault-border`
    : getStatusClass(deal.status);
  const awaitingMilestone = milestones.find(
    (ms) => ms.status === "awaiting_payment",
  );
  const fundableMilestone =
    awaitingMilestone ||
    (activeMilestone && activeMilestone.status === "pending"
      ? activeMilestone
      : undefined);
  const showInvoiceBox = hasMilestones
    ? !!awaitingMilestone?.invoice
    : deal.status === "awaiting_payment" && !!deal.invoice;
  const terminal =
    isPaid ||
    isRefunded ||
    (hasMilestones &&
      milestones.every((ms) =>
        ["released", "refunded", "exited"].includes(ms.status),
      ));

  return (
    <main className="flex min-h-screen flex-col bg-vault-bg">
      <header className="border-b border-vault-border bg-vault-bg/80 backdrop-blur-sm sticky top-0 z-50">
        <div className="mx-auto flex h-16 max-w-3xl items-center justify-between px-6">
          <Link href="/" className="brand-wordmark" aria-label="Ganji Home">ganji</Link>
          <span className="text-xs text-ink-500">Client review (share link)</span>
        </div>
      </header>

      <div className="flex-1 px-6 py-10">
        <div className="mx-auto w-full max-w-xl space-y-6">
          <div className="text-center">
            <span className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-full text-xs font-medium border ${displayStatusClass}`}>
              <StatusIcon status={displayStatus} /> {displayMilestoneStatus ? msStatusLabel(displayMilestoneStatus) : getStatusLabel(deal.status)}
            </span>
          </div>

          <div className="vault-card p-6 md:p-8 vault-seam">
            <h1 className="font-display text-2xl md:text-3xl font-semibold text-ink-100 mb-2">{deal.title}</h1>
            <p className="text-ink-500 mb-6 font-mono">{deal.source_platform}</p>

            <div className="mb-6 p-4 rounded-lg bg-vault-raised border border-vault-border">
              <p className="text-xs text-ink-500 uppercase tracking-wide mb-1">Total Amount</p>
              <p className="font-mono text-3xl font-medium text-ink-100 mono-tabular">{formatCurrency(deal.amount_sats)}</p>
            </div>

            {isDisputed && deal.dispute_reason && (
              <div className="mb-6 p-4 rounded-lg bg-red-600/10 border border-red-600/30">
                <p className="flex items-center justify-center gap-1.5 font-medium text-red-400 mb-1"><StatusIcon status="disputed" /> Dispute / Issue</p>
                <p className="text-sm text-ink-300">{deal.dispute_reason}</p>
              </div>
            )}

            {isPaid && (
              <div className="mb-6 p-4 rounded-lg bg-green-600/10 border border-green-600/30 text-center">
                <p className="flex items-center justify-center gap-1.5 font-medium text-green-400 mb-1"><StatusIcon status="released" /> Payment Released</p>
                <p className="text-sm text-ink-300">Payment confirmed to the freelancer.</p>
              </div>
            )}
            {isRefunded && (
              <div className="mb-6 p-4 rounded-lg bg-gray-600/10 border border-gray-600/30 text-center">
                <p className="flex items-center justify-center gap-1.5 font-medium text-gray-400 mb-1"><StatusIcon status="refunded" /> Refunded / Cancelled</p>
                <p className="text-sm text-ink-300">Funds returned per policy for the exited/unfunded portion.</p>
              </div>
            )}
            {fundsHeld && (
              <div className="mb-6 p-4 rounded-lg bg-blue-600/10 border border-blue-600/30 text-center">
                <p className="flex items-center justify-center gap-1.5 font-medium text-blue-400 mb-1"><StatusIcon status="locked" /> Funds held in escrow</p>
                <p className="text-sm text-ink-300">Ganji verified the Lightning hold. The freelancer can see that funding is committed.</p>
                <p className="mt-1 text-xs text-ink-400">The hold is verified on the Lightning Network and remains held until you approve or an operator resolves a dispute.</p>
              </div>
            )}

            {!terminal && (
              <div className="mb-6 flex flex-col gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  className="w-full"
                  onClick={handleCheckEscrowStatus}
                  isLoading={actionLoading === "check-escrow"}
                  disabled={!!actionLoading}
                >
                  Check escrow status
                </Button>
                {escrowNotice && (
                  <p className="text-xs text-blue-300 text-center" role="status">{escrowNotice}</p>
                )}
              </div>
            )}

            {!terminal && !isDisputed && fundableMilestone && (
              <div className="mb-6 p-4 rounded-lg border border-gold-500/40 bg-gold-500/10">
                <p className="font-medium text-gold-400">
                  {`Fund M${fundableMilestone.order} escrow`}
                </p>
                <p className="mt-1 text-sm text-ink-300">
                  {fundableMilestone.invoice
                    ? "Pay this invoice from any Lightning wallet, or use your linked wallet. Work starts only after the hold is verified."
                    : `M${fundableMilestone.order} has not been funded yet. Fund it independently whenever you are ready for the freelancer to start this milestone.`}
                </p>
                <Button
                  className="mt-3 w-full"
                  onClick={() =>
                    openFundDialog(
                      fundableMilestone.id,
                      `milestone ${fundableMilestone.order}`,
                    )
                  }
                  isLoading={actionLoading === `fund-${fundableMilestone.id}`}
                  disabled={!!actionLoading}
                >
                  Fund M{fundableMilestone.order} escrow from linked wallet
                </Button>
              </div>
            )}

            {actionError && <p className="mb-4 text-sm text-red-400">{actionError}</p>}

            {!authLoading && !clientAuthorized && !terminal && (
              <div className="mb-4 rounded-lg border border-yellow-600/30 bg-yellow-600/10 p-3 text-sm text-yellow-300">
                {!tokens ? (
                  <>
                    Viewing and funding are public. Approving, rejecting, resetting, or exiting requires signing in as the deal&apos;s client.{" "}
                    <Link href={signInHref} className="font-medium underline underline-offset-2">Sign in</Link>
                  </>
                ) : (
                  <>
                    You are signed in as <span className="font-mono">{user?.email || "this account"}</span>, which cannot approve or reject this deal. Switch to the deal&apos;s client account.{" "}
                    <Link href={signInHref} className="font-medium underline underline-offset-2">Sign in as client</Link>
                  </>
                )}
              </div>
            )}

            {deal.payout_reset_available && !hasMilestones && (
              <p className="mb-4 rounded-lg border border-yellow-600/30 bg-yellow-600/10 p-3 text-sm text-yellow-300">
                Payout outcome needs operator confirmation before retry. Refreshing this page will not resend payment.
              </p>
            )}

            {!terminal && !isDisputed && (
              <div className="space-y-4">
                {showInvoiceBox && (
                  <div className="p-4 rounded-lg bg-vault-raised border border-vault-border">
                    <p className="text-xs text-ink-500 uppercase tracking-wide mb-2">
                      Lightning Invoice ({awaitingMilestone ? `M${awaitingMilestone.order} escrow` : "current escrow"})
                    </p>
                    <p className="text-sm text-ink-300 mb-3">
                      The invoice is ready. Copy it to pay from any Lightning wallet, or use the linked-wallet funding button {awaitingMilestone ? "above" : "below"}.
                    </p>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => navigator.clipboard.writeText(awaitingMilestone?.invoice || deal.invoice)}
                      disabled={!(awaitingMilestone?.invoice || deal.invoice)}
                    >
                      Copy invoice
                    </Button>
                    {!hasMilestones && deal.status === "awaiting_payment" && (
                      <Button className="mt-3 w-full" onClick={() => openFundDialog(undefined, "this deal")} isLoading={actionLoading === "fund"} disabled={!!actionLoading}>
                        Fund from linked wallet
                      </Button>
                    )}
                    {hasMilestones ? (
                      <p className="mt-2 text-xs text-ink-500">
                        Each milestone has its own escrow invoice and is funded, delivered, and approved independently.
                      </p>
                    ) : (
                      <p className="mt-2 text-xs text-ink-500">
                        Single-step deal: this invoice holds the full amount. Approve &amp; Release Payment settles it to the freelancer.
                      </p>
                    )}
                  </div>
                )}

                {clientAuthorized && canResetDealPayout && !hasMilestones && (
                  <div className="p-4 rounded-lg bg-yellow-600/10 border border-yellow-600/30">
                    <p className="font-medium text-yellow-400 mb-1">Payout needs a retry</p>
                    <p className="text-xs text-ink-300 mb-3">
                      A payout attempt was recorded but no payment was confirmed. Clear it before approving again. This does not move funds or change the deal status.
                    </p>
                    <Button
                      variant="outline"
                      className="w-full"
                      onClick={() => handleResetPayout()}
                      isLoading={actionLoading === "reset"}
                      disabled={!!actionLoading}
                    >
                      Clear failed payout attempt
                    </Button>
                  </div>
                )}

                {clientAuthorized && canApproveDeal && !hasMilestones && !canResetDealPayout && (
                  <Button size="lg" className="w-full py-3.5" onClick={handleApprove} isLoading={actionLoading === "approve"}>
                    Approve & Release Payment
                  </Button>
                )}
              </div>
            )}

            {isDisputed && (
              <p className="text-xs text-ink-500 text-center">This deal is under dispute. An operator will resolve it.</p>
            )}
          </div>

          <div className="vault-card p-6 vault-seam">
            <h2 className="font-display text-lg font-semibold text-ink-100 mb-1">Milestones</h2>
            <p className="text-xs text-ink-500 mb-4">
              {hasMilestones
                ? "Each milestone is funded, delivered, and approved independently as its own escrow unit."
                : "This single-step deal is shown as one final milestone."}
            </p>
            {hasMilestones ? (
              <div className="space-y-3">
                {milestones.map((ms, i) => (
                  <MilestoneRow
                    key={ms.id}
                    ms={ms}
                    isLast={i === milestones.length - 1}
                    canAct={clientAuthorized && !terminal}
                    canFund={!terminal && !isDisputed && fundableMilestone?.id === ms.id}
                    actionLoading={actionLoading}
                    onFund={() => openFundDialog(ms.id, `milestone ${ms.order}`)}
                    onPrepareInvoice={() => handlePrepareInvoice(ms.id)}
                    onAcceptNext={() => handleAcceptNext(ms.id)}
                    onReject={() => handleReject(ms.id)}
                    onResetPayout={() => handleResetPayout(ms.id)}
                  />
                ))}
              </div>
            ) : (
              <div className="p-4 rounded-lg border border-vault-border bg-vault-raised/40">
                <div className="flex justify-between items-start gap-3">
                  <div>
                    <h3 className="font-medium text-ink-100">#1 Final delivery</h3>
                    <p className="text-sm text-ink-500">{formatCurrency(deal.amount_sats)}</p>
                    <p className="mt-1 text-xs text-gold-400">Work submitted on the deal is recorded here.</p>
                  </div>
                  <span className={`inline-flex items-center px-2 py-1 rounded text-xs font-medium border ${getStatusClass(deal.status)}`}>
                    <StatusIcon status={deal.status} /> {getStatusLabel(deal.status)}
                  </span>
                </div>
              </div>
            )}
            {!terminal && clientAuthorized && hasExitableMilestone && (
              <div className="mt-5 pt-4 border-t border-vault-border">
                <Button variant="danger" className="w-full" onClick={handleExit} isLoading={actionLoading === "exit"} disabled={!!actionLoading}>
                  Exit Deal
                </Button>
                <p className="mt-2 text-xs text-ink-500">
                  {hasMilestones
                    ? "Exit mid-milestone (work not submitted/approved): that milestone is not paid to the freelancer; funds refunded/cancelled per policy. Same symmetry applies to freelancer exits."
                    : "Exit before approval: this single-step deal is not paid to the freelancer; funds are refunded/cancelled per policy. Same symmetry applies to freelancer exits."}
                </p>
              </div>
            )}
          </div>

          <div className="vault-card p-6 vault-seam">
            <h2 className="font-display text-lg font-semibold text-ink-100 mb-1">Deliverables</h2>
            <p className="text-xs text-ink-500 mb-4">Files uploaded by the freelancer for this deal.</p>
            {artifacts.length === 0 ? (
              <p className="text-sm text-ink-500">No deliverables attached yet.</p>
            ) : (
              <ul className="space-y-2">
                {artifacts.map((artifact) => (
                  <li key={artifact.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-vault-border bg-vault-raised px-3 py-2">
                    <div className="min-w-0">
                      <p className="truncate font-mono text-sm text-ink-200">{artifact.storage_key.split("/").pop()}</p>
                      <p className="text-xs text-ink-500">
                        {artifact.kind} • {new Date(artifact.uploaded_at).toLocaleString()}
                      </p>
                    </div>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => handleDownloadArtifact(artifact)}
                      isLoading={actionLoading === `download-${artifact.id}`}
                      disabled={!!actionLoading}
                    >
                      Download
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <div className="text-center text-xs text-ink-500">
            Powered by <span className="font-mono font-semibold text-gold-500">Ganji</span> — viewing/funding by share link; client actions require sign-in.
          </div>
        </div>
      </div>

      <WalletLinkDialog
        open={!!fundTarget}
        title={`Link wallet to fund ${fundTarget?.label ?? "this deal"}`}
        walletURL={walletURL}
        walletKey={walletKey}
        keyLabel="Wallet admin key"
        keyPlaceholder="LNbits admin key"
        submitLabel="Pay hold invoice"
        error={walletError}
        isSubmitting={!!actionLoading}
        onClose={closeFundDialog}
        onWalletURLChange={setWalletURL}
        onWalletKeyChange={setWalletKey}
        onSubmit={handleFund}
      />
    </main>
  );
}
