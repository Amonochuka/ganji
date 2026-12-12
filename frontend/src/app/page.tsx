"use client";

import Link from "next/link";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/auth/auth-context";
import { useRouter } from "next/navigation";

export default function Home() {
  const router = useRouter();
  const { user } = useAuth();

  return (
    <main className="flex min-h-screen flex-col bg-vault-bg">
      <header className="border-b border-vault-border bg-vault-bg/95 sticky top-0 z-50">
        <div className="mx-auto flex h-16 max-w-7xl items-center justify-between px-6">
          <Link href="/" className="brand-wordmark" aria-label="Ganji Home">
            ganji
          </Link>
          <nav className="hidden items-center gap-6 text-sm md:flex">
            {user ? (
              <Link href="/dashboard" className="text-ink-300 hover:text-ink-100">Dashboard</Link>
            ) : (
              <>
                <Link href="/login" className="text-ink-300 hover:text-ink-100">Log in</Link>
                <Link href="/signup" className="text-vault-bg">
                  <Button size="sm">Create account</Button>
                </Link>
              </>
            )}
          </nav>
          <button
            className="md:hidden flex items-center gap-2 p-2 rounded-md border border-vault-border text-ink-300"
            onClick={() => router.push(user ? "/dashboard" : "/login")}
            aria-label="Menu"
          >
            <svg className="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
              <line x1="3" y1="6" x2="21" y2="6" />
              <line x1="3" y1="12" x2="21" y2="12" />
              <line x1="3" y1="18" x2="21" y2="18" />
            </svg>
          </button>
        </div>
      </header>

      <section className="mx-auto flex w-full max-w-7xl flex-1 flex-col gap-16 px-6 py-16 md:py-24">
        <div className="grid items-end gap-10 border-b border-vault-border pb-16 md:grid-cols-[minmax(0,1fr)_320px]">
          <div>
            <p className="mb-5 text-sm font-medium text-gold-500">Bitcoin-native freelance escrow</p>
            <h1 className="max-w-3xl font-display text-4xl font-semibold leading-[1.08] text-ink-100 md:text-6xl">
              Work delivered.<br />
              <span className="text-ink-300">Payment protected.</span>
            </h1>
          </div>
          <div className="md:pb-1">
            <p className="mb-6 max-w-sm text-base leading-relaxed text-ink-500">
              Ganji holds a client&apos;s payment on Lightning until work is approved. Clear milestones, dated reviews, and independent dispute resolution.
            </p>
            <div className="flex flex-col gap-3 sm:flex-row md:flex-col">
            <Link href="/signup">
              <Button size="lg" className="w-full">
                Start an escrow
              </Button>
            </Link>
            <Link href="/login">
              <Button variant="outline" size="lg" className="w-full">
                Log in
              </Button>
            </Link>
            </div>
          </div>
        </div>

        <EscrowFlow />

        <div className="w-full">
          <div className="grid grid-cols-1 border-t border-vault-border md:grid-cols-3">
            <FeatureCard
              icon={<path d="M7 10V7a5 5 0 0 1 10 0v3m-11 0h12v10H6V10Zm6 4v2" />}
              title="Protection for Both Sides"
              description="The client funds escrow before work begins. The freelancer gets paid when work is approved; disputes keep funds held for review."
            />
            <FeatureCard
              icon={<><path d="M9 15H7a5 5 0 0 1 0-10h2" /><path d="M15 9h2a5 5 0 0 1 0 10h-2" /><path d="M8 10h8" /></>}
              title="Verifiable Work History"
              description="Completed deals can add a timestamped proof to a freelancer’s Live CV, helping clients verify their track record."
            />
            <FeatureCard
              icon={<path d="m13 2-8 12h6l-1 8 8-12h-6l1-8Z" />}
              title="Lightning Native"
              description="Pay and receive bitcoin over Lightning, with fast settlement and no bank account required."
            />
          </div>
        </div>
      </section>

      <footer className="border-t border-vault-border bg-vault-surface py-12 px-6">
        <div className="mx-auto max-w-7xl text-center">
          <p className="text-sm text-ink-500">
            Built for freelancers. Powered by Bitcoin. No platform lock-in.
          </p>
          <p className="mt-2 text-xs text-ink-700 font-mono">
            ganji — Lightning Escrow Protocol
          </p>
        </div>
      </footer>
    </main>
  );
}

function EscrowFlow() {
  return (
    <section aria-label="How Ganji escrow works" className="w-full">
      <div className="mb-7 flex items-end justify-between border-b border-vault-border pb-4">
        <div>
          <p className="text-sm font-medium text-gold-500">The escrow flow</p>
          <h2 className="mt-1 font-display text-2xl font-semibold text-ink-100">One hold. Clear decisions.</h2>
        </div>
      </div>
      <div className="grid grid-cols-1 border-l border-vault-border sm:grid-cols-5 sm:border-l-0">
        <FlowStep
          label="Invoice ready"
          detail="Freelancer shares a payout invoice"
          icon={<path d="m13 2-8 12h6l-1 8 8-12h-6l1-8Z" />}
        />
        <FlowStep
          label="Client funds"
          detail="Pays the Lightning hold"
          icon={<><path d="M3 7h18v12H3V7Z" /><path d="M3 11h18" /><path d="M16 15h2" /></>}
        />
        <FlowStep
          label="Work delivered"
          detail="Funds stay held while work is reviewed"
          featured
          icon={<><path d="M7 10V7a5 5 0 0 1 10 0v3m-11 0h12v10H6V10Z" /><path d="m9 15 2 2 4-4" /></>}
        />
        <FlowStep
          label="Client approves"
          detail="Escrow pays the freelancer"
          icon={<path d="m5 12 4 4L19 6" />}
        />
        <FlowStep
          label="Client rejects"
          detail="Funds stay held for independent review"
          alternate
          icon={<path d="m7 7 10 10M17 7 7 17" />}
        />
      </div>
      <p className="mt-5 text-center text-xs text-ink-500">
        Independent review resolves a rejection: funds are released to the freelancer or refunded to the client.
      </p>
    </section>
  );
}

function FlowStep({ label, detail, icon, featured = false, alternate = false }: {
  label: string;
  detail: string;
  icon: React.ReactNode;
  featured?: boolean;
  alternate?: boolean;
}) {
  return (
    <div className="relative flex items-start gap-4 border-b border-vault-border py-5 pl-5 sm:min-h-36 sm:flex-col sm:border-b-0 sm:border-r sm:px-4 sm:last:border-r-0 sm:first:pl-0">
      <div className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-md border ${featured ? "border-gold-500/60 text-gold-400" : alternate ? "border-amber-700/50 text-amber-300" : "border-vault-border text-ink-300"}`}>
        <svg className="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          {icon}
        </svg>
      </div>
      <div className="text-left sm:text-center">
        <p className={`text-sm font-medium ${featured ? "text-gold-400" : alternate ? "text-amber-300" : "text-ink-100"}`}>{label}</p>
        <p className="mt-1 text-xs leading-relaxed text-ink-500">{detail}</p>
      </div>
    </div>
  );
}

function FeatureCard({
  icon,
  title,
  description,
}: {
  icon: React.ReactNode;
  title: string;
  description: string;
}) {
  return (
    <div
      className="border-b border-vault-border py-7 md:border-b-0 md:border-r md:px-7 md:first:pl-0 md:last:border-r-0 md:last:pr-0"
    >
      <div className="mb-4 flex h-9 w-9 items-center justify-center text-gold-400">
        <svg className="h-7 w-7" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          {icon}
        </svg>
      </div>
      <h3 className="mb-2 font-display text-lg font-semibold text-ink-100">{title}</h3>
      <p className="text-sm text-ink-500 leading-relaxed">{description}</p>
    </div>
  );
}
