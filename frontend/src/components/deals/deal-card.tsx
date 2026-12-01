"use client";

import { useState } from "react";
import { DealView, DealStatus } from "@/lib/api/api-client";
import { StatusIcon } from "@/components/ui/status-icon";
import { formatCurrency } from "@/lib/utils/format";
import { copyText } from "@/lib/utils/clipboard";

interface DealCardProps {
  deal: DealView;
  viewerRole?: "client" | "freelancer" | "operator";
  onClick?: () => void;
}

const statusConfig: Record<DealStatus, { label: string; className: string }> = {
  awaiting_payment: { label: "Awaiting Payment", className: "bg-yellow-600/20 text-yellow-400 border-yellow-600/30" },
  locked: { label: "Funds Held", className: "bg-blue-600/20 text-blue-400 border-blue-600/30" },
  work_submitted: { label: "Work Submitted", className: "bg-purple-600/20 text-purple-400 border-purple-600/30" },
  reviewing: { label: "Under Review", className: "bg-indigo-600/20 text-indigo-400 border-indigo-600/30" },
  released: { label: "Released", className: "bg-green-600/20 text-green-400 border-green-600/30" },
  disputed: { label: "Disputed", className: "bg-red-600/20 text-red-400 border-red-600/30" },
  refunded: { label: "Refunded", className: "bg-gray-600/20 text-gray-400 border-gray-600/30" },
};

function isStuckDeal(deal: DealView): boolean {
  if (deal.payout_reset_available) return true;
  return deal.milestones?.some((m) => m.payout_reset_available) ?? false;
}

const milestoneStatusLabels: Record<string, string> = {
  pending: "Pending",
  awaiting_payment: "Awaiting Payment",
  funded: "Funds Held",
  in_progress: "In Progress",
  work_submitted: "Work Submitted",
  completed: "Approved (payout pending)",
  released: "Released",
  exited: "Exited",
  rejected: "Under independent review",
  disputed: "Under independent review",
  refunded: "Refunded",
};

const milestoneStatusClasses: Record<string, string> = {
  pending: "bg-yellow-600/20 text-yellow-400 border-yellow-600/30",
  awaiting_payment: "bg-yellow-600/20 text-yellow-400 border-yellow-600/30",
  funded: "bg-blue-600/20 text-blue-400 border-blue-600/30",
  in_progress: "bg-blue-600/20 text-blue-400 border-blue-600/30",
  work_submitted: "bg-purple-600/20 text-purple-400 border-purple-600/30",
  completed: "bg-indigo-600/20 text-indigo-400 border-indigo-600/30",
  released: "bg-green-600/20 text-green-400 border-green-600/30",
  exited: "bg-gray-600/20 text-gray-400 border-gray-600/30",
  rejected: "bg-orange-600/20 text-orange-400 border-orange-600/30",
  disputed: "bg-red-600/20 text-red-400 border-red-600/30",
  refunded: "bg-gray-600/20 text-gray-400 border-gray-600/30",
};

function iconStatus(status: string): string {
  if (["funded", "in_progress", "completed"].includes(status)) return "locked";
  if (status === "work_submitted") return "work_submitted";
  if (["rejected", "disputed"].includes(status)) return "disputed";
  if (["exited", "refunded"].includes(status)) return "refunded";
  return status;
}

export function DealCard({ deal, viewerRole, onClick }: DealCardProps) {
  const [copyMessage, setCopyMessage] = useState("");
  const config = statusConfig[deal.status];
  const activeMilestone =
    deal.milestones?.find((m) =>
      !["released", "refunded", "exited"].includes(m.status) &&
      m.status !== "pending",
    ) ??
    deal.milestones?.find((m) => m.status === "refunded") ??
    deal.milestones?.[deal.milestones.length - 1];
  const statusLabel = activeMilestone
    ? milestoneStatusLabels[activeMilestone.status] ?? config.label
    : config.label;
  const statusClassName = activeMilestone
    ? milestoneStatusClasses[activeMilestone.status] ?? config.className
    : config.className;
  const displayStatus = activeMilestone
    ? iconStatus(activeMilestone.status)
    : deal.status;
  const activeMilestoneLabel = activeMilestone
    ? `M${activeMilestone.order}${activeMilestone.title ? ` — ${activeMilestone.title}` : ""}`
    : null;
  const isTerminalDeal = ["released", "refunded", "exited"].includes(deal.status);
  const amount = formatCurrency(deal.amount_sats);
  const stuck = isStuckDeal(deal);

  async function copyShareLink() {
    if (!deal.share_token) return;
    try {
      await copyText(`${window.location.origin}/public/deals/${deal.share_token}`);
      setCopyMessage("Link copied");
    } catch (error) {
      setCopyMessage(error instanceof Error ? error.message : "Could not copy link");
    }
    window.setTimeout(() => setCopyMessage(""), 3000);
  }

  return (
    <article
      className={`vault-card p-6 transition-all hover:border-gold-500/50 ${onClick ? "cursor-pointer hover:shadow-[0_0_0_1px_rgba(196,150,50,0.2)]" : ""}`}
      onClick={onClick}
      onKeyDown={(event) => {
        if (onClick && (event.key === "Enter" || event.key === " ") && event.target === event.currentTarget) {
          event.preventDefault();
          onClick();
        }
      }}
      role={onClick ? "link" : undefined}
      tabIndex={onClick ? 0 : undefined}
    >
      <div className="flex items-start justify-between gap-4 mb-4">
        <div className="flex-1 min-w-0">
          <h3 className="font-display text-lg font-semibold text-ink-100 truncate">{deal.title}</h3>
          <p className="mt-1 text-sm text-ink-500 font-mono">{deal.source_platform}</p>
        </div>
        <div className="flex items-center gap-2">
          {viewerRole && (
            <span className="inline-flex items-center px-2.5 py-1 rounded-full text-xs font-medium border bg-vault-raised text-ink-300 border-vault-border whitespace-nowrap">
              {viewerRole === "operator" ? "Operator" : viewerRole === "client" ? "Client" : "Freelancer"}
            </span>
          )}
          {stuck && (
            <span className="inline-flex items-center px-2.5 py-1 rounded-full text-xs font-medium border bg-red-600/20 text-red-400 border-red-600/30 whitespace-nowrap">
              Stuck
            </span>
          )}
          <span className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-medium border ${statusClassName} whitespace-nowrap`}>
            <StatusIcon status={displayStatus} /> {statusLabel}
          </span>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-4 mb-4">
        <div>
          <p className="text-xs text-ink-500 uppercase tracking-wide">Total amount</p>
          <p className="font-mono text-xl font-medium text-ink-100 mono-tabular">{amount}</p>
          {!isTerminalDeal && activeMilestone && activeMilestoneLabel && (
            <p className="mt-1 text-xs text-gold-400">
              {activeMilestoneLabel} — {formatCurrency(activeMilestone.amount_sats)}
            </p>
          )}
        </div>
        <div>
          <p className="text-xs text-ink-500 uppercase tracking-wide">Client</p>
          <p className="text-sm text-ink-300 truncate font-mono">{deal.client_email}</p>
        </div>
      </div>

      <div className="flex items-center justify-between pt-4 border-t border-vault-border">
        <p className="text-xs text-ink-500 font-mono">
          Created {formatRelativeTime(deal.created_at)}
        </p>
        {deal.share_token && viewerRole !== "client" && (
          <button
            type="button"
            className="text-xs text-gold-500 hover:text-gold-400 font-medium underline underline-offset-1"
            onClick={(e) => {
              e.stopPropagation();
              void copyShareLink();
            }}
          >
            {copyMessage || "Copy share link"}
          </button>
        )}
      </div>
      {copyMessage && <p className="mt-2 text-right text-xs text-ink-500" role="status">{copyMessage}</p>}
    </article>
  );
}

function formatRelativeTime(dateString: string): string {
  const date = new Date(dateString);
  const now = new Date();
  const diffMs = now.getTime() - date.getTime();
  const diffMins = Math.floor(diffMs / 60000);
  const diffHours = Math.floor(diffMs / 3600000);
  const diffDays = Math.floor(diffMs / 86400000);

  if (diffMins < 1) return "just now";
  if (diffMins < 60) return `${diffMins}m ago`;
  if (diffHours < 24) return `${diffHours}h ago`;
  if (diffDays < 7) return `${diffDays}d ago`;
  return date.toLocaleDateString("en-US", { month: "short", day: "numeric" });
}
