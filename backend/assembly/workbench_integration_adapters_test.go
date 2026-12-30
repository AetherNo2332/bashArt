package assembly

import (
	"context"
	"errors"
	"testing"

	channeladminapi "bashart/backend/capability/channeladmin/api"
	providerapi "bashart/backend/capability/provider/api"
	taskapi "bashart/backend/capability/task/api"
)

// These tests cover the private assembly port adapters directly. The public
// surfaces cannot observe each adapter's nil-safety, error-identity and
// receipt-log identity rules without constructing a full workbench and
// database, so the narrowest invariant assertions live beside the adapters.

type stubChannelCredentials struct {
	credentials channeladminapi.ChannelCredentials
	err         error
	channelID   string
}

func (s *stubChannelCredentials) Credentials(_ context.Context, channelID string) (channeladminapi.ChannelCredentials, error) {
	s.channelID = channelID
	return s.credentials, s.err
}

type stubTaskQuerier struct {
	request providerapi.QueryTaskRequest
	result  providerapi.QueryTaskResult
	err     error
	calls   int
}

func (s *stubTaskQuerier) QueryTask(_ context.Context, request providerapi.QueryTaskRequest) (providerapi.QueryTaskResult, error) {
	s.calls++
	s.request = request
	return s.result, s.err
}

func TestTaskUpstreamQuery_MapsCredentialsAndPreservesNotFound(t *testing.T) {
	channels := &stubChannelCredentials{credentials: channeladminapi.ChannelCredentials{
		BaseURL: " https://upstream.example ", APIKey: "secret-key",
	}}
	provider := &stubTaskQuerier{err: providerapi.ErrTaskNotFound}
	query := taskUpstreamQuery{channels: channels, provider: provider}

	_, err := query.QueryTask(context.Background(), taskapi.UpstreamQueryRequest{
		ChannelID: " channel-1 ", Model: "model-1", Protocol: "protocol-1",
		Capability: "image", Operation: "text_to_image", ProviderRequestID: "upstream-1",
	})
	if !errors.Is(err, providerapi.ErrTaskNotFound) {
		t.Fatalf("QueryTask error = %v, want providerapi.ErrTaskNotFound identity", err)
	}
	if channels.channelID != "channel-1" {
		t.Fatalf("Credentials channel id = %q, want trimmed channel-1", channels.channelID)
	}
	if provider.calls != 1 || provider.request.BaseURL != "https://upstream.example" ||
		provider.request.ProviderTaskID != "upstream-1" || provider.request.Protocol != "protocol-1" ||
		provider.request.Model != "model-1" || provider.request.Capability != "image" ||
		provider.request.Operation != "text_to_image" ||
		provider.request.Headers["Authorization"] != "Bearer secret-key" {
		t.Fatalf("provider query request = %+v", provider.request)
	}
}

func TestTaskUpstreamQuery_FailsClosedWithoutPorts(t *testing.T) {
	if _, err := (taskUpstreamQuery{}).QueryTask(context.Background(), taskapi.UpstreamQueryRequest{ChannelID: "c"}); !errors.Is(err, taskapi.ErrRecoveryUnavailable) {
		t.Fatalf("nil ports error = %v, want taskapi.ErrRecoveryUnavailable", err)
	}
}

type stubMediaRecoveryAdmin struct {
	batch     taskapi.MediaRecoveryBatchResult
	query     taskapi.MediaQueryUpstreamResult
	lastActor string
	lastReq   taskapi.MediaRecoveryRequest
}

func (s *stubMediaRecoveryAdmin) AdminRecoverMedia(_ context.Context, actor string, req taskapi.MediaRecoveryRequest) (taskapi.MediaRecoveryResult, error) {
	s.lastActor, s.lastReq = actor, req
	return taskapi.MediaRecoveryResult{TaskID: req.TaskID, Status: "recovered"}, nil
}

func (s *stubMediaRecoveryAdmin) RecoverMediaBatch(_ context.Context, _ string, _ taskapi.MediaRecoveryBatchRequest) (taskapi.MediaRecoveryBatchResult, error) {
	return s.batch, nil
}

func (s *stubMediaRecoveryAdmin) AdminRecoverMediaByURL(_ context.Context, _ string, _ taskapi.MediaRecoverByURLRequest) (taskapi.MediaRecoverURLResult, error) {
	return taskapi.MediaRecoverURLResult{Status: "recovered"}, nil
}

func (s *stubMediaRecoveryAdmin) AdminQueryUpstreamTask(_ context.Context, _ string, _ taskapi.MediaQueryUpstreamRequest) (taskapi.MediaQueryUpstreamResult, error) {
	return s.query, nil
}

func TestCallLogMediaRecovery_BatchKeepsLogIDAndTaskErrorCode(t *testing.T) {
	target := &stubMediaRecoveryAdmin{batch: taskapi.MediaRecoveryBatchResult{Items: []taskapi.MediaRecoveryReceipt{
		{TaskID: "task-1", Result: &taskapi.MediaRecoveryResult{TaskID: "task-1", OrderID: "order-1", Status: "recovered"}},
		{TaskID: "task-2", Error: taskapi.RecoveryErrorCodeStateConflict},
	}}}
	adapter := callLogMediaRecovery{holder: &taskRecoveryHolder{target: target}}
	result, err := adapter.RecoverMediaBatch(context.Background(), "admin-1", channeladminapi.CallLogMediaRecoveryBatchRequest{Items: []channeladminapi.CallLogMediaRecoveryBatchItem{
		{LogID: "log-1", TaskID: "task-1"}, {LogID: "log-2", TaskID: "task-2"},
	}})
	if err != nil {
		t.Fatalf("RecoverMediaBatch error = %v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("receipt count = %d, want 2", len(result.Items))
	}
	if result.Items[0].LogID != "log-1" || result.Items[0].Result == nil || result.Items[0].Result.LogID != "log-1" ||
		result.Items[0].TaskID != "task-1" || result.Items[0].Result.OrderID != "order-1" {
		t.Fatalf("first receipt = %+v result=%+v", result.Items[0], result.Items[0].Result)
	}
	if result.Items[1].LogID != "log-2" || result.Items[1].Error != taskapi.RecoveryErrorCodeStateConflict {
		t.Fatalf("second receipt = %+v, want log-2 and verbatim task error code", result.Items[1])
	}
}

func TestCallLogMediaRecovery_QueryMapsTaskAndResourceFacts(t *testing.T) {
	target := &stubMediaRecoveryAdmin{query: taskapi.MediaQueryUpstreamResult{
		TaskID: "task-1", OrderID: "order-1", TaskStatus: "succeeded", UpstreamStatus: "succeeded",
		Recovered: true, Replayed: true,
		Resource: &taskapi.TaskResource{ID: "res-1", Kind: "image", Role: "output", Name: "out.png"},
	}}
	adapter := callLogMediaRecovery{holder: &taskRecoveryHolder{target: target}}
	result, err := adapter.AdminQueryUpstreamTask(context.Background(), "admin-1", channeladminapi.CallLogQueryUpstreamRequest{TaskID: "task-1"})
	if err != nil {
		t.Fatalf("AdminQueryUpstreamTask error = %v", err)
	}
	if result.TaskID != "task-1" || result.OrderID != "order-1" || result.Status != "succeeded" ||
		result.ProviderStatus != "succeeded" || !result.Recovered || !result.Replayed ||
		result.Resource == nil || result.Resource.ID != "res-1" || result.Resource.Kind != "image" ||
		result.Resource.Role != "output" || result.Resource.Name != "out.png" {
		t.Fatalf("query result = %+v resource=%+v", result, result.Resource)
	}
}

func TestCallLogMediaRecovery_NilPortFailsClosed(t *testing.T) {
	adapter := callLogMediaRecovery{holder: &taskRecoveryHolder{}}
	if _, err := adapter.RecoverMedia(context.Background(), "admin", channeladminapi.CallLogMediaRecoveryRequest{}); !errors.Is(err, channeladminapi.ErrOutboundUnavailable) {
		t.Fatalf("nil recovery port error = %v, want channeladminapi.ErrOutboundUnavailable", err)
	}
}

func TestIntegrationAdapters_NilHoldersAnswerExplicitEmpty(t *testing.T) {
	ctx := context.Background()
	billingNames := billingModelNames{}
	if got, err := billingNames.ModelNamesByIDs(ctx, []string{"m-1"}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("billing model names with nil holder = %#v err=%v, want explicit empty slice", got, err)
	}
	callLogNames := callLogModelNames{}
	if got, err := callLogNames.ModelNamesByIDs(ctx, []string{"m-1"}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("call log model names with nil holder = %#v err=%v, want explicit empty slice", got, err)
	}
	if enabled, err := newFrontendModelsGate(nil).FrontendModelsEnabled(ctx); err != nil || enabled {
		t.Fatalf("frontend gate with nil policy = %v err=%v, want false,nil", enabled, err)
	}
	if got, err := (callLogTaskFacts{}).TaskFactsByIDs(ctx, []string{"t-1"}); err != nil || len(got) != 0 {
		t.Fatalf("task facts with nil store = %#v err=%v, want empty map", got, err)
	}
	if got, err := (callLogUserNames{}).DisplayNamesByIDs(ctx, []string{"u-1"}); err != nil || len(got) != 0 {
		t.Fatalf("user names with nil identity = %#v err=%v, want empty map", got, err)
	}
	if got, err := (billingOrderProjectionReader{}).BillingOrdersByIDs(ctx, []string{"o-1"}); err != nil || len(got) != 0 {
		t.Fatalf("billing orders with nil billing = %#v err=%v, want empty map", got, err)
	}
}
