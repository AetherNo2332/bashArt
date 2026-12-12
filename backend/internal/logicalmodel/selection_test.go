package logicalmodel

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestSelectionProvided(t *testing.T) {
	for _, raw := range []string{
		`{"selectionId":"x"}`,
		`{"logicalModelId":""}`,
		`{"channelId":null}`,
		`{"channelModelKey":"key"}`,
	} {
		if !SelectionProvided(raw) {
			t.Errorf("SelectionProvided(%s) = false", raw)
		}
	}
	for _, raw := range []string{`{}`, `{"prompt":"hi"}`} {
		if SelectionProvided(raw) {
			t.Errorf("SelectionProvided(%s) = true", raw)
		}
	}
	if !SelectionProvided("{not json") {
		t.Fatal("malformed JSON must count as provided so the caller rejects it")
	}
}

func TestSplitChannelModel(t *testing.T) {
	channelID, key, ok := SplitChannelModel(" channel:: model-key ")
	if !ok || channelID != "channel" || key != "model-key" {
		t.Fatalf("split = %q, %q, %v", channelID, key, ok)
	}
	for _, value := range []string{"", "channel", "::model", "channel::", "channel:model"} {
		if _, _, ok := SplitChannelModel(value); ok {
			t.Errorf("SplitChannelModel(%q) accepted", value)
		}
	}
}

func TestModeLabel(t *testing.T) {
	if ModeLabel("video") != "视频" || ModeLabel("image") != "图片" {
		t.Fatal("mode labels changed")
	}
}

func TestFirstLegacySelectionField(t *testing.T) {
	if got := FirstLegacySelectionField(`{"logicalModelId":null,"channelId":"  ","channelModelKey":"key"}`); got != "channelModelKey" {
		t.Fatalf("legacy field = %q", got)
	}
	if got := FirstLegacySelectionField(`{"selectionId":"s","logicalModelId":"m"}`); got != "logicalModelId" {
		t.Fatalf("legacy field = %q", got)
	}
	if got := FirstLegacySelectionField(`{"selectionId":"s"}`); got != "" {
		t.Fatalf("legacy field = %q", got)
	}
	if got := FirstLegacySelectionFieldIn(map[string]any{"channelId": "channel", "logicalModelId": nil, "channelModelKey": strings.Repeat(" ", 3)}); got != "channelId" {
		t.Fatalf("map legacy field = %q", got)
	}
}

func TestValidateSelectionFields(t *testing.T) {
	if err := ValidateSelectionFields(`{"selectionId":"s"}`); err != nil {
		t.Fatalf("valid selection rejected: %v", err)
	}
	for _, tc := range []struct {
		raw, field, reason string
	}{
		{`{"selectionId":null}`, "selectionId", "type_mismatch"},
		{`{"selectionId":7}`, "selectionId", "type_mismatch"},
		{`{"logicalModelId":null}`, "logicalModelId", "type_mismatch"},
		{`{"channelId":"  "}`, "channelId", "invalid_value"},
	} {
		err := ValidateSelectionFields(tc.raw)
		var issue *SelectionFieldIssue
		if !errors.As(err, &issue) || issue.Field != tc.field || issue.Reason != tc.reason {
			t.Errorf("%s: %#v", tc.raw, err)
		}
	}
	var issue *SelectionFieldIssue
	if err := ValidateSelectionFields("{not json"); errors.As(err, &issue) || err == nil {
		t.Fatalf("syntax error must stay a plain error: %v", err)
	}
}

func TestSelectionTokenRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	token, err := IssueSelectionToken(" user ", " model-record ", key)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := DecodeSelectionToken(token, "user", key)
	if err != nil {
		t.Fatal(err)
	}
	if claims.ChannelModelID != "model-record" || claims.UserID != "user" || claims.Version != SelectionClaimVersion {
		t.Fatalf("claims = %+v", claims)
	}
	for _, tc := range []struct {
		name  string
		user  string
		token string
		key   []byte
		want  SelectionTokenProblem
	}{
		{"cross-user", "other", token, key, SelectionTokenUser},
		{"other-key", "user", token, []byte("ffffffffffffffffffffffffffffffff"), SelectionTokenSignature},
		{"missing-separator", "user", strings.Split(token, ".")[0], key, SelectionTokenMalformed},
		{"empty", "user", "", key, SelectionTokenMalformed},
		{"tampered-signature", "user", strings.Split(token, ".")[0] + ".AAAA", key, SelectionTokenSignature},
	} {
		_, err := DecodeSelectionToken(tc.token, tc.user, tc.key)
		var problem *SelectionTokenError
		if !errors.As(err, &problem) || problem.Problem != tc.want {
			t.Errorf("%s: %#v", tc.name, err)
		}
	}
}

func TestSelectionTokenRejectsLegacyAndMissingRecord(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	legacy, _ := json.Marshal(map[string]any{"v": 1, "u": "user", "m": "model-record"})
	payload := base64.RawURLEncoding.EncodeToString(legacy)
	if _, err := DecodeSelectionToken(payload+"."+SignSelectionPayload(payload, key), "user", key); !strings.Contains(err.Error(), "旧版") {
		t.Fatalf("legacy token error = %v", err)
	}
	missing, _ := json.Marshal(SelectionClaims{Version: SelectionClaimVersion, UserID: "user"})
	payload = base64.RawURLEncoding.EncodeToString(missing)
	var problem *SelectionTokenError
	if _, err := DecodeSelectionToken(payload+"."+SignSelectionPayload(payload, key), "user", key); !errors.As(err, &problem) || problem.Problem != SelectionTokenMissingRecord {
		t.Fatalf("missing record error = %v", err)
	}
}

func TestIssueSelectionTokenRequiresIdentity(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	if _, err := IssueSelectionToken("", "record", key); err == nil {
		t.Fatal("missing user accepted")
	}
	if _, err := IssueSelectionToken("user", "  ", key); err == nil {
		t.Fatal("missing record accepted")
	}
}
