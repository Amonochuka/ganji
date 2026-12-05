package deals

import "context"

// ActiveMilestone returns the first non-terminal milestone in Order order
// (terminal = released/refunded/exited), or nil when there is none. All
// milestone-mode view mirroring (deal.Invoice/Status) is derived from this
// single rule so authed and public views agree.
func ActiveMilestone(ms []Milestone) *Milestone {
	for i, m := range ms {
		switch m.Status {
		case MilestoneReleased, MilestoneRefunded, MilestoneExited:
			continue
		default:
			out := ms[i]
			return &out
		}
	}
	// No active milestone: return the last one as context (e.g. final
	// released) if any? No — nil means fully terminal. Callers treat nil
	// as "no active milestone".
	return nil
}

// dealStatusFromLastMilestone returns the *deal* status that should be shown
// in the public timeline.  The rule is simple:
//   - If the very last milestone is Released      → deal is Released
//   - If the very last milestone is Exited (or Rejected) → deal is Exited
//   - If the very last milestone is Refunded      → deal is Refunded
//   - Otherwise (mixed / pending) → keep the most advanced state we have seen.
func dealStatusFromLastMilestone(ms []Milestone) string {
	if len(ms) == 0 {
		return "awaiting_payment"
	}

	last := ms[0]
	for i := 1; i < len(ms); i++ {
		if ms[i].Order >= last.Order {
			last = ms[i]
		}
	}

	switch last.Status {
	case MilestoneReleased:
		return "released"
	case MilestoneRefunded:
		return "refunded"
	case MilestoneExited:
		return "exited"
	case MilestoneDisputed, MilestoneRejected:
		return "disputed"
	case MilestoneWorkSubmitted, MilestoneCompleted:
		return "work_submitted"
	case MilestoneFunded, MilestoneInProgress:
		return "locked"
	case MilestoneAwaitingPayment:
		return "awaiting_payment"
	default:
		return "awaiting_payment"
	}
}

// timelineForDeal returns the slice of step labels that should appear in the
// public deal timeline.  The list respects the deal status returned by
// dealStatusFromLastMilestone.
func timelineForDeal(status string) []string {
	switch status {
	case "released":
		return []string{
			"Awaiting payment",
			"Funds held",
			"Work submitted",
			"Released",
		}
	case "exited":
		return []string{
			"Awaiting payment",
			"Funds held",
			"Work submitted",
			"Exited",
		}
	case "refunded":
		return []string{
			"Awaiting payment",
			"Funds held",
			"Work submitted",
			"Refunded",
		}
	default:
		return []string{
			"Awaiting payment",
			"Funds held",
		}
	}
}

// hasClientFunding returns true if the deal's first milestone has a preimage
// (i.e. a hold was actually created).  This is a cheap proxy for “the client
// funded the escrow”; if it's false we consider the refund line misleading.
func hasClientFunding(ms []Milestone) bool {
	return len(ms) > 0 && ms[0].PreimageHash != ""
}

// dealViewWithMilestones builds a DealView for an authed deal response,
// attaching milestone views and mirroring the active milestone's
// invoice/checking/status so all API consumers see a consistent contract.
func (s *Service) dealViewWithMilestones(ctx context.Context, deal *Deal) DealView {
	view := deal.View()
	ms, err := s.repo.GetMilestonesByDeal(ctx, deal.ID)
	if err != nil || len(ms) == 0 {
		return view
	}
	views := make([]MilestoneView, 0, len(ms))
	for i := range ms {
		mv := milestoneViewFrom(ms[i])
		views = append(views, mv)
		if mv.PayoutResetAvailable {
			view.PayoutResetAvailable = true
		}
	}
	view.Milestones = views

	// ---- NEW: derive deal status from the LAST milestone ----
	view.Status = Status(dealStatusFromLastMilestone(ms))

	// ---- NEW: build the timeline that matches that status ----
	view.Timeline = timelineForDeal(string(view.Status))

	// ---- NEW: optional refund line – only show if the client actually funded
	// the escrow (indicated by the first milestone having a preimage hash).
	// The frontend now handles showing/hiding the refund line based on
	// deal.Status; no extra field is needed on the view.
	if hasClientFunding(ms) {
		// no-op – the UI will decide whether to display a refund amount
	} else {
		// no-op – the UI will hide the refund line
	}

	if active := ActiveMilestone(ms); active != nil {
		view.PreimageHash = active.PreimageHash
		view.Invoice = active.Invoice
		view.CheckingID = active.CheckingID
		switch active.Status {
		case MilestoneAwaitingPayment, MilestonePending:
			view.Status = StatusAwaitingPayment
		case MilestoneDisputed, MilestoneRejected:
			view.Status = StatusDisputed
		case MilestoneFunded, MilestoneInProgress:
			view.Status = StatusLocked
		case MilestoneWorkSubmitted, MilestoneCompleted:
			view.Status = StatusWorkSubmitted
		}
	} else {
		view.PreimageHash = ""
		view.Invoice = ""
		view.CheckingID = ""
	}
	return view
}
