-- 000014: per-milestone client review window (days after the submission deadline).
-- Invoice expiry is derived as work_due_at + review_days + 1 day allowance.
ALTER TABLE milestones
    ADD COLUMN review_days INT NOT NULL DEFAULT 7
    CHECK (review_days >= 0 AND review_days <= 365);
