package deals

import (
	"context"
	"database/sql"
	"time"
)

type DealRepository interface {
	// Deals
	CreateDeal(ctx context.Context, deal *Deal) error
	GetDealByID(ctx context.Context, id string) (*Deal, error)
	GetDealByCheckingID(ctx context.Context, checkingID string) (*Deal, error)
	GetDealByShareToken(ctx context.Context, shareToken string) (*Deal, error)
	ListByFreelancer(ctx context.Context, freelancerID string) ([]Deal, error)
	ListForUser(ctx context.Context, userID, email string) ([]Deal, error)
	ListAllDeals(ctx context.Context) ([]Deal, error)
	UpdateStatus(ctx context.Context, dealID string, status Status) error
	// UpdateStatusIfCurrent atomically changes a status only when the row is
	// still in expected. The boolean reports whether this caller won the
	// transition, which is essential for one-time side effects such as email.
	UpdateStatusIfCurrent(ctx context.Context, dealID string, expected, status Status) (bool, error)
	UpdateDisputeIfCurrent(ctx context.Context, dealID string, expected Status, reason string) (bool, error)
	UpdateDealDisputeReason(ctx context.Context, dealID, reason string) error
	UpdateDisputeResolution(ctx context.Context, dealID string, status Status, resolvedBy string) error
	GetDealForUpdate(ctx context.Context, dealID string) (*Deal, error)
	UpdatePayeeInvoice(ctx context.Context, dealID, payeeInvoice string) error
	UpdateMilestonePayeeInvoices(ctx context.Context, dealID, payeeInvoice string) error
	UpdateMilestonePayeeInvoice(ctx context.Context, milestoneID, payeeInvoice string) error
	UpdateShareToken(ctx context.Context, dealID, shareToken string) error
	ListOpenBefore(ctx context.Context, cutoff time.Time) ([]Deal, error)
	ListDisputed(ctx context.Context) ([]Deal, error)

	// Milestones
	CreateMilestone(ctx context.Context, milestone *Milestone) error
	GetMilestonesByDeal(ctx context.Context, dealID string) ([]Milestone, error)
	GetMilestoneByID(ctx context.Context, milestoneID string) (*Milestone, error)
	GetMilestoneByCheckingID(ctx context.Context, checkingID string) (*Milestone, error)
	GetMilestoneForUpdate(ctx context.Context, milestoneID string) (*Milestone, error)
	UpdateMilestoneStatus(ctx context.Context, milestoneID string, status MilestoneStatus, completedAt *time.Time) error
	UpdateMilestoneStatusIfCurrent(ctx context.Context, milestoneID string, expected, status MilestoneStatus) (bool, error)
	UpdateDealStatusFromMilestones(ctx context.Context, dealID string) (Status, error)
	SyncDealAmountFromMilestones(ctx context.Context, dealID string) error
	UpdateMilestoneEscrow(ctx context.Context, m *Milestone) error
	UpdateMilestonePayout(ctx context.Context, milestoneID, payoutCheckingID string) error
	MarkMilestonePayoutAttempted(ctx context.Context, milestoneID string) error
	ClearMilestonePayoutTracking(ctx context.Context, milestoneID string) error
	DeleteMilestone(ctx context.Context, milestoneID string) error

	// Artifacts
	CreateArtifact(ctx context.Context, artifact *Artifact) error
	GetArtifactByID(ctx context.Context, id string) (*Artifact, error)
	ListArtifactsByDeal(ctx context.Context, dealID string, milestoneID *string) ([]Artifact, error)
	DeleteArtifact(ctx context.Context, id string) error

	// Verifications
	CreateVerification(ctx context.Context, verification *Verification) error
	GetVerificationByID(ctx context.Context, id string) (*Verification, error)
	ListVerificationsByArtifact(ctx context.Context, artifactID string) ([]Verification, error)

	// Operator assists
	CreateOperatorAssist(ctx context.Context, assist *OperatorAssist) error
	GetOperatorAssist(ctx context.Context, assistID string) (*OperatorAssist, error)
	UpdateOperatorAssist(ctx context.Context, assist *OperatorAssist) error
	ListOperatorAssists(ctx context.Context, dealID, freelancerID string) ([]OperatorAssist, error)

	// Transactions
	BeginTx(ctx context.Context) (*sql.Tx, error)
	WithTx(tx *sql.Tx) DealRepository
}
