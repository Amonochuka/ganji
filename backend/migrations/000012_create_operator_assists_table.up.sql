CREATE TABLE operator_assists (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    deal_id UUID NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
    freelancer_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ,
    resolved_by TEXT
);

CREATE INDEX idx_operator_assists_deal_id ON operator_assists(deal_id);
CREATE INDEX idx_operator_assists_freelancer_id ON operator_assists(freelancer_id);
CREATE INDEX idx_operator_assists_status ON operator_assists(status);
