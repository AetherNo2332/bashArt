package infra

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDelivery_PublicModeBareCDNLink(t *testing.T) {
	d := Delivery{
		Provider:    "aliyun",
		CDNBaseURL:  "https://cdn.example.com/",
		CDNAuthMode: CDNAuthModePublic,
	}
	if !d.CDNEnabled() {
		t.Fatal("public mode with a CDN base should be CDN enabled")
	}
	got, err := d.SignCDNURL("objects/u1/k1.png", time.Now(), time.Hour, "", "")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if got != "https://cdn.example.com/objects/u1/k1.png" {
		t.Fatalf("url = %q", got)
	}
}

func TestDelivery_QiniuSignedURLVector(t *testing.T) {
	const (
		ak        = "ak-test"
		sk        = "sk-test"
		cdnBase   = "https://media.example.com"
		objectKey = "users/u-1/a b.png"
	)
	deadline := time.Now().Add(time.Hour).Unix()
	d := Delivery{Provider: providerQiniu, CDNBaseURL: cdnBase, CDNAuthMode: CDNAuthModeQiniu}

	got, err := d.SignCDNURL(objectKey, time.Unix(deadline, 0), 0, ak, sk)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("e") != strconv.FormatInt(deadline, 10) {
		t.Fatalf("e = %q", query.Get("e"))
	}
	token := query.Get("token")
	parts := strings.SplitN(token, ":", 2)
	if len(parts) != 2 || parts[0] != ak {
		t.Fatalf("token = %q", token)
	}
	signSource := cdnBase + "/" + objectKey + "?e=" + strconv.FormatInt(deadline, 10)
	mac := hmac.New(sha1.New, []byte(sk))
	_, _ = mac.Write([]byte(signSource))
	wantSign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	if parts[1] != wantSign {
		t.Fatalf("sign = %q, want %q", parts[1], wantSign)
	}
	if strings.Contains(got, sk) {
		t.Fatal("signed URL leaked the secret key")
	}
}

func TestDelivery_InvalidCombinationsFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		d       Delivery
		ak, sk  string
		wantErr error
	}{
		{
			name:    "qiniu mode on non-kodo provider",
			d:       Delivery{Provider: "aliyun", CDNBaseURL: "https://cdn.example.com", CDNAuthMode: CDNAuthModeQiniu},
			wantErr: ErrInvalidConfig,
		},
		{
			name:    "unknown auth mode",
			d:       Delivery{Provider: "qiniu", CDNBaseURL: "https://cdn.example.com", CDNAuthMode: "v2"},
			wantErr: ErrInvalidConfig,
		},
		{
			name:    "qiniu mode without credentials",
			d:       Delivery{Provider: "qiniu", CDNBaseURL: "https://cdn.example.com", CDNAuthMode: CDNAuthModeQiniu},
			wantErr: ErrInvalidConfig,
		},
		{
			name:    "empty object key",
			d:       Delivery{Provider: "aliyun", CDNBaseURL: "https://cdn.example.com", CDNAuthMode: CDNAuthModePublic},
			wantErr: ErrInvalidObjectKey,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := "objects/k1.png"
			if tc.wantErr == ErrInvalidObjectKey {
				key = ""
			}
			_, err := tc.d.SignCDNURL(key, time.Now(), time.Hour, tc.ak, tc.sk)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("want %v, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestDelivery_RequireCDNRefusesOriginFallback(t *testing.T) {
	// RequireCDN with no usable CDN: SignCDNURL must not mint an origin link.
	d := Delivery{Provider: "s3", RequireCDN: true, CDNAuthMode: ""}
	if d.CDNEnabled() {
		t.Fatal("empty mode with no CDN base must not be CDN enabled")
	}
	if _, err := d.SignCDNURL("objects/k1.png", time.Now(), time.Hour, "", ""); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}

	// A RequireCDN placement backed by a public CDN still signs through the CDN.
	pub := Delivery{Provider: "aliyun", CDNBaseURL: "https://cdn.example.com", CDNAuthMode: CDNAuthModePublic, RequireCDN: true}
	got, err := pub.SignCDNURL("objects/k1.png", time.Now(), time.Hour, "", "")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !strings.HasPrefix(got, "https://cdn.example.com/") {
		t.Fatalf("required CDN URL = %q", got)
	}
}

func TestDelivery_PublicOriginExcludesInternalAndPrivate(t *testing.T) {
	cases := []struct {
		endpoint string
		public   bool
	}{
		{"https://oss.example.com", true},
		{"https://bucket.ivolces.com", false},
		{"https://tos-internal-cn-beijing.ivolces.com", false},
		{"http://oss.example.com", false},
		{"http://localhost:9000", false},
		{"http://127.0.0.1:9000", false},
		{"http://10.0.0.5:9000", false},
		{"", false},
		{"not a url", false},
	}
	for _, tc := range cases {
		if got := IsPublicOrigin(tc.endpoint); got != tc.public {
			t.Errorf("IsPublicOrigin(%q) = %v, want %v", tc.endpoint, got, tc.public)
		}
	}
}

func TestDelivery_ParamsDiff(t *testing.T) {
	a := DeliveryParams{CDNAuthMode: "public", RequireCDN: true, AllowPrivateProxy: false}
	b := DeliveryParams{CDNAuthMode: "qiniu", RequireCDN: true, AllowPrivateProxy: true}
	diff := DiffDeliveryParams(a, b)
	if len(diff) != 2 {
		t.Fatalf("diff = %v", diff)
	}
	if !DeliveryParamsEqual(a, a) {
		t.Fatal("equal params reported different")
	}
}
