package agentadapter

import (
	"errors"
	"testing"
)

func TestNormalizeApprovalItemsKeepsStableOrder(t *testing.T) {
	items, err := NormalizeApprovalItems([]ApprovalItem{
		{OpID: " op-1 ", Operation: "edit", Details: []string{"a"}},
		{OpID: "op-2", Operation: "rm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].OpID != "op-1" || items[1].OpID != "op-2" {
		t.Fatalf("order/identity changed: %#v", items)
	}
	items[0].Details[0] = "mutated"
	if items[0].Details[0] != "mutated" {
		t.Fatal("slices must be copied")
	}
}

func TestNormalizeApprovalItemsRejectsUnaddressableCards(t *testing.T) {
	cases := []struct {
		name  string
		items []ApprovalItem
		want  error
	}{
		{"empty", nil, ErrApprovalEmpty},
		{"missing op id", []ApprovalItem{{Operation: "edit"}}, ErrApprovalInvalid},
		{"missing operation", []ApprovalItem{{OpID: "op-1"}}, ErrApprovalInvalid},
		{"duplicate op id", []ApprovalItem{{OpID: "op-1", Operation: "edit"}, {OpID: "op-1", Operation: "rm"}}, ErrApprovalDuplicateOp},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NormalizeApprovalItems(tc.items); !errors.Is(err, tc.want) {
				t.Fatalf("NormalizeApprovalItems() = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNewApprovalPayloadRequiresKindAndItems(t *testing.T) {
	if _, err := NewApprovalPayload("", "标题", "", []ApprovalItem{{OpID: "op-1", Operation: "edit"}}); !errors.Is(err, ErrApprovalInvalid) {
		t.Fatalf("empty kind = %v, want ErrApprovalInvalid", err)
	}
	payload, err := NewApprovalPayload("canvas_command", "画布命令", "说明", []ApprovalItem{{OpID: "op-1", Operation: "edit"}})
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != "canvas_command" || len(payload.Items) != 1 || payload.Items[0].Operation != "edit" {
		t.Fatalf("payload = %#v", payload)
	}
}
