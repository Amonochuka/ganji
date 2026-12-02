ALTER TABLE milestones
    ADD COLUMN IF NOT EXISTS payout_payment_hash TEXT;
