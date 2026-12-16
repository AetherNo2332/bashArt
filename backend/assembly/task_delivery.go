package assembly

import (
	"context"
	"fmt"
	"strings"

	taskapi "bashart/backend/capability/task/api"
	taskadapters "bashart/backend/capability/taskadapters"
)

// taskSinkTable is the process-level consumer sink registry. Assembly fills it
// from its explicit registration list; an unknown consumer kind fails closed,
// so the delivery stays pending and records its last error for inspection.
type taskSinkTable struct {
	sinks map[string]taskadapters.ResultSink
}

func (t taskSinkTable) Deliver(ctx context.Context, consumer, taskID string, completion taskapi.Completion) error {
	sink, ok := t.sinks[strings.TrimSpace(consumer)]
	if !ok || sink == nil {
		return fmt.Errorf("assembly: no result sink registered for consumer %q", consumer)
	}
	return sink.Deliver(ctx, taskID, completion)
}
