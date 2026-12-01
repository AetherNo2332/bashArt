package app

import (
	"context"
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

// Removing group multipliers, reference seconds or durable selection must break
// this public query -> approval -> task reservation contract.
func TestCloudAgentModelQueryGroupReferenceBillingRoundTrip(t *testing.T) {
	requireFFmpegTools(t)
	for _, tc := range []struct {
		name                                        string
		vip, billed                                 bool
		amount, multiplier, quantity, billedSeconds int64
	}{
		{"default_reference_off", false, false, 500, 10000, 5, 0},
		{"default_reference_on", false, true, 1200, 10000, 6, 1},
		{"vip_reference_off", true, false, 200, 4000, 5, 0},
		{"vip_reference_on", true, true, 480, 4000, 6, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, args := agentMediaFixture(t)
			if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("reference_video_billing", tc.billed).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-tier").Updates(map[string]any{
				"unit_price_microcredits": 100, "reference_video_unit_price_microcredits": 200,
			}).Error; err != nil {
				t.Fatal(err)
			}
			if tc.vip {
				admin := &model.User{ID: "billing-admin", Role: model.UserRoleAdmin}
				request := UserGroupRequest{Code: "billing-vip", Name: "Billing VIP", BadgeStyle: model.UserGroupBadgeNone,
					RatioBasisPoints: 8000, PointsPerUSD: 7 * CreditScale, PointsPerCNY: CreditScale,
					ChannelIDs: []string{"channel"}, ModelOverrides: []model.UserGroupModelOverride{{ModelKey: "seedance-test", RatioBasisPoints: 5000}}}
				if _, err := s.CreateUserGroup(admin, request); err != nil {
					t.Fatal(err)
				}
				if _, err := s.UpdateUser(admin, "user", UpdateUserRequest{UserGroup: &request.Code}); err != nil {
					t.Fatal(err)
				}
			}
			resource := seedLocalVideoResource(t, s, "user", 320, 240, nil)
			info, err := s.probeStoredResourceMedia(context.Background(), resource)
			if err != nil || info.DurationMs != 1000 {
				t.Fatalf("expected measured 1s video, got %+v: %v", info, err)
			}
			if err := db.Model(resource).Updates(map[string]any{"duration_ms": info.DurationMs, "width": info.Width, "height": info.Height}).Error; err != nil {
				t.Fatal(err)
			}
			canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := creationDocument(canvas.PayloadJSON)
			if err != nil {
				t.Fatal(err)
			}
			doc["nodes"] = append(creationMaps(doc["nodes"]), map[string]any{
				"id": "motion", "type": "video", "title": "动作参考",
				"position": map[string]any{"x": 800, "y": 300},
				"metadata": map[string]any{"status": "success", "storageKey": "resource:" + resource.ID, "durationMs": info.DurationMs},
			})
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			canvas.PayloadJSON = string(raw)
			if err := s.repo.UpsertCanvasProject(canvas); err != nil {
				t.Fatal(err)
			}
			before := cloudAgentRevocationCounts(t, db)
			out, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video","referenceNodeIds":["hero","motion"],"size":"9:16","quality":"720p","durationSeconds":5,"videoGenerateAudio":true}`)
			if err != nil {
				t.Fatal(err)
			}
			result, ok := out.(*cloudAgentModelQueryResult)
			if !ok || len(result.Models) != 1 || result.Models[0].Quote == nil {
				t.Fatalf("query did not return a quote: %#v", out)
			}
			candidate := result.Models[0]
			quote := candidate.Quote
			ref := quote.ReferenceVideo
			if quote.AmountMicrocredits != tc.amount || quote.Quantity != tc.quantity || quote.Estimated ||
				ref == nil || ref.Count != 1 || ref.Billed != tc.billed || ref.Estimated ||
				ref.GeneratedSeconds != 5 || ref.ReferenceSeconds != 1 || ref.BilledSeconds != tc.billedSeconds {
				t.Fatalf("wrong public billing: quote=%+v reference=%+v", quote, ref)
			}
			if after := cloudAgentRevocationCounts(t, db); after != before {
				t.Fatalf("query had financial side effects: before=%+v after=%+v", before, after)
			}
			wire, err := json.Marshal(candidate.EffectiveSpecs)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(wire, &args); err != nil {
				t.Fatal(err)
			}
			args.SelectionID, args.ChannelID, args.ChannelModelKey = candidate.SelectionID, "", ""
			args.ReferenceNodeIDs, args.SnapshotHash = []string{"hero", "motion"}, cloudAgentCanvasHash(doc)
			run, state := agentMediaRun(t, s, args, "request_approval")
			approvalBaseline := cloudAgentRevocationCounts(t, db)
			if err := s.executeCloudAgentToolCall(run, &state); err != nil {
				t.Fatal(err)
			}
			run, state = agentMediaBatchState(t, s, run.ID)
			requireCloudAgentPreparedRecord(t, &state, "video-cm")
			if state.Approval.Prepared.Quote.AmountMicrocredits != tc.amount {
				t.Fatalf("prepared quote differs: %+v", state.Approval.Prepared.Quote)
			}
			if err := s.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err != nil {
				t.Fatal(err)
			}
			if after := cloudAgentRevocationCounts(t, db); after != approvalBaseline {
				t.Fatalf("approval reserved before submission: before=%+v after=%+v", approvalBaseline, after)
			}
			run, state = agentMediaBatchState(t, s, run.ID)
			if err := s.executeCloudAgentToolCall(run, &state); err != nil {
				t.Fatal(err)
			}
			_, state = agentMediaBatchState(t, s, run.ID)
			if state.MediaTaskID == "" {
				t.Fatalf("no generated task: %+v", state.Events)
			}
			task, err := s.repo.TaskForUser("user", state.MediaTaskID)
			if err != nil || task.Type != "canvas_video" || task.Model != "seedance-test" {
				t.Fatalf("wrong generated task: %+v %v", task, err)
			}
			orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{task.ID})
			if err != nil || len(orders) != 1 {
				t.Fatalf("billing orders: %+v %v", orders, err)
			}
			order := orders[task.ID]
			if order.AmountMicrocredits != quote.AmountMicrocredits || order.MultiplierBasisPoints != tc.multiplier ||
				order.Quantity != tc.quantity || order.ReferenceVideoBilled != tc.billed || order.ReferenceVideoMillis != 1000 {
				t.Fatalf("reservation differs from public quote: %+v", order)
			}
			after := cloudAgentRevocationCounts(t, db)
			if after.tasks != approvalBaseline.tasks+1 || after.orders != approvalBaseline.orders+1 ||
				after.available != approvalBaseline.available-tc.amount || after.reserved != approvalBaseline.reserved+tc.amount {
				t.Fatalf("reservation accounting differs: before=%+v after=%+v", approvalBaseline, after)
			}
		})
	}
}
