package pi

type VisionFlushFacts struct {
	Available, Tail        bool
	Pending                int
	BatchID, QueuedBatchID string
}
type VisionFlushPlan struct {
	ClearPending, Queue, Legacy bool
	QueuedBatchID               string
}

func PlanVisionFlush(f VisionFlushFacts) VisionFlushPlan {
	if !f.Available || f.Pending == 0 && !f.Tail {
		return VisionFlushPlan{}
	}
	plan := VisionFlushPlan{ClearPending: true}
	if !f.Tail {
		plan.Legacy = true
		return plan
	}
	if f.BatchID != "" && f.BatchID == f.QueuedBatchID {
		return plan
	}
	plan.Queue, plan.QueuedBatchID = true, f.BatchID
	return plan
}

type VisionLegacyFacts struct {
	ImageCount        int
	Scoped, CanRedact bool
	Budget            VisionBudget
}
type VisionLegacyPorts struct {
	Authorize        func() error
	RedactHistorical func() error
	Budget           func() (VisionBudget, error)
	Project          func(VisionBudget)
	Resolve          func() error
}

func ProjectLegacyVision(f VisionLegacyFacts, p VisionLegacyPorts) error {
	if p.Authorize == nil || p.RedactHistorical == nil || p.Budget == nil || p.Project == nil || p.Resolve == nil {
		return ErrOwnerUnavailable
	}
	if f.ImageCount == 0 {
		return nil
	}
	if f.Scoped {
		if err := p.Authorize(); err != nil {
			return err
		}
		if f.CanRedact {
			if err := p.RedactHistorical(); err != nil {
				return err
			}
		}
	}
	budget := f.Budget
	if budget.MaxImages == 0 && budget.MaxCost == 0 {
		if configured, err := p.Budget(); err == nil {
			budget = configured
		}
	}
	p.Project(budget)
	return p.Resolve()
}

type VisionTailPorts struct {
	Legacy      func() error
	Load        func() error
	Budget      func() (VisionBudget, error)
	LegacyUsage func() (int, int, error)
	Limits      func() error
	Validate    func(int) string
	Apply       func([]VisionImagePosition, []string, int) error
	Resolve     func() error
}

func ProjectVisionTail(groups []VisionGroupFacts, imageCount int, p VisionTailPorts) error {
	if p.Legacy == nil || p.Load == nil || p.Budget == nil || p.LegacyUsage == nil || p.Limits == nil || p.Validate == nil || p.Apply == nil || p.Resolve == nil {
		return ErrOwnerUnavailable
	}
	if len(groups) == 0 {
		if imageCount == 0 {
			return nil
		}
		return p.Legacy()
	}
	if err := p.Load(); err != nil {
		return err
	}
	budget, err := p.Budget()
	if err != nil {
		return err
	}
	images, cost, err := p.LegacyUsage()
	if err != nil {
		return err
	}
	if err := p.Limits(); err != nil {
		return err
	}
	batch, notes, consumed := SelectVisionTail(groups, budget, images, cost, p.Validate)
	if err := p.Apply(batch, notes, consumed); err != nil {
		return err
	}
	return p.Resolve()
}

func VisionRefresh(refresh, tail bool, purpose string) bool {
	return refresh || tail && purpose == "compare"
}
func ReuseDeliveredImage(reads int, deliveredSHA, sha string, tail bool, observation string) bool {
	return reads > 0 && deliveredSHA == sha && (!tail || observation != "")
}
