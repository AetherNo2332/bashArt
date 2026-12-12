package bootstrap

import (
	"yingce/backend/internal/agent/pi"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	agentschedulerstore "yingce/backend/internal/agent/scheduler/store"
	"yingce/backend/internal/repository"
)

func newStep17AgentOperations(repo *repository.Repository, svc *Host) (*agentscheduler.Operations, error) {
	if repo == nil || svc == nil || svc.Process.Worker() == nil {
		return nil, agentscheduler.ErrUnavailable
	}
	host := agentscheduler.HostPorts{
		LeaseRowFn:             svc.AgentOperationLeaseRow,
		LeasedRunFn:            svc.AgentOperationLeasedRun,
		TerminalAfterFailureFn: svc.AgentOperationTerminal,
		ParseOwnerFn: func(owner string) (string, int64, error) {
			workerID, epoch, _, err := pi.ParseLeaseOwner(owner)
			return workerID, epoch, err
		},
		ViewFn:           svc.AgentOperationView,
		AdvanceFn:        svc.AgentOperationAdvance,
		AppendEventFn:    svc.AgentOperationAppendEvent,
		TimeoutReceiptFn: svc.AgentOperationTimeoutReceipt,
	}
	return agentscheduler.NewOperations(agentschedulerstore.NewOperations(repo), host, host, svc.Process.Worker(), svc.ResourceWorkerID()), nil
}
