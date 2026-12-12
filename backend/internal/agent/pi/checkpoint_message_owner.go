package pi

// MessageCheckpointPorts are function fields only. Mutate opens the host run
// CAS transaction and borrows it for every stage below; Records reloads the Pi
// transcript inside that transaction. No port may open a second transaction or
// publish before the mutation commits.
type MessageCheckpointPorts struct {
	Mutate                   func(func() error) error
	Records                  func() ([]CheckpointRecord, error)
	Apply                    func(CheckpointCommitPlan) error
	AcknowledgeInterjections func(CheckpointCommitPlan) error
	Save                     func() error
	AppendTranscript         func(CheckpointCommitPlan)
	Publish                  func(CheckpointCommitPlan) error
	AppendSession            func(CheckpointSessionAppend) (int64, error)
	DeliveredInterjections   func() ([]string, error)
}

// MessageCheckpointCommit is the validated plan and the session revision the
// transaction produced. Revision stays zero when the plan owns no session
// change.
type MessageCheckpointCommit struct {
	Plan     CheckpointCommitPlan
	Revision int64
}

type MessageCheckpointOwner struct {
	Input MessageCheckpoint
	Ports MessageCheckpointPorts
}

// Run validates the worker envelope before any read, then executes the message
// checkpoint state machine inside one host mutation: apply, acknowledge
// interjections, save, append transcript, publish, then advance the session.
func (o MessageCheckpointOwner) Run() (MessageCheckpointCommit, error) {
	if err := o.ready(); err != nil {
		return MessageCheckpointCommit{}, err
	}
	plan, err := PlanMessageCheckpoint(o.Input)
	if err != nil {
		return MessageCheckpointCommit{}, err
	}
	outcome := MessageCheckpointCommit{Plan: plan}
	err = o.Ports.Mutate(func() error {
		records, err := o.Ports.Records()
		if err != nil {
			return err
		}
		return CommitMessage(plan.Input, records, CheckpointCommitPorts{
			Apply: func() error { return o.Ports.Apply(plan) },
			AcknowledgeInterjections: func() error {
				return o.Ports.AcknowledgeInterjections(plan)
			},
			Save:             o.Ports.Save,
			AppendTranscript: func() { o.Ports.AppendTranscript(plan) },
			Publish:          func() error { return o.Ports.Publish(plan) },
			AppendSession: func() error {
				revision, err := AppendCheckpointSession(plan, CheckpointSessionPorts{Append: o.Ports.AppendSession})
				outcome.Revision = revision
				return err
			},
			DeliveredInterjections: o.Ports.DeliveredInterjections,
		})
	})
	if err != nil {
		return MessageCheckpointCommit{}, err
	}
	return outcome, nil
}

func (o MessageCheckpointOwner) ready() error {
	p := o.Ports
	if p.Mutate == nil || p.Records == nil || p.Apply == nil || p.AcknowledgeInterjections == nil || p.Save == nil ||
		p.AppendTranscript == nil || p.Publish == nil || p.AppendSession == nil || p.DeliveredInterjections == nil {
		return ErrOwnerUnavailable
	}
	return nil
}
