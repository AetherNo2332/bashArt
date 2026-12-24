package policysettings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	"bashart/backend/foundation/credential"
)

// testCodec wraps foundation/credential so the capability's injected codec
// seam is exercised the same way the composition root will wire it.
type testCodec struct {
	key []byte
}

func newTestCodec() *testCodec {
	return &testCodec{key: bytesRepeat(0x42, credential.KeySize)}
}

func (c *testCodec) Seal(association, plaintext string) (string, error) {
	return credential.Seal(c.key, association, plaintext)
}

func (c *testCodec) Open(association, sealed string) (string, error) {
	return credential.Open(c.key, association, sealed)
}

func newModuleWithCodec(t *testing.T) (*Module, *contracttest.Memory, *testCodec) {
	t.Helper()
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	codec := newTestCodec()
	deps.CredentialCodec = codec
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return module, memory, codec
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func s3Input(secret string) api.PlatformStorageConfigInput {
	return api.PlatformStorageConfigInput{
		Driver:         api.DriverS3,
		Bucket:         "media-bucket",
		Endpoint:       "https://s3.example.com",
		Region:         "us-east-1",
		PathPrefix:     "media/",
		PublicBaseURL:  "https://pub.example.com",
		CDNBaseURL:     "https://cdn.example.com",
		CDNAuthMode:    api.CDNAuthPublic,
		RequireCDN:     true,
		PathStyle:      true,
		S3Preset:       api.PresetAWS,
		AccessKeyID:    "AKID-example",
		AccessKeySecret: secret,
	}
}

func TestPlatformStorage_LegacyShapeReadsCompatible(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	legacy := json.RawMessage(`{"bucket":"bashart","endpoint":"https://objects.example","cdn_base_url":"https://cdn.example"}`)
	if _, err := memory.Set(ctx, api.Setting{
		Key: storageSystemKey, Value: legacy, UpdatedBy: "seed", Revision: 1,
	}, 0, nil); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	runtime, ok, err := module.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if runtime.Bucket != "bashart" || runtime.Endpoint != "https://objects.example" {
		t.Fatalf("legacy fields not projected: %+v", runtime)
	}
	if runtime.Driver != "" {
		t.Fatalf("legacy row should keep driver empty, got %q", runtime.Driver)
	}

	masked, err := module.MaskedPlatformStorageConfig(ctx)
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.Bucket != "bashart" || masked.CDNBaseURL != "https://cdn.example" {
		t.Fatalf("legacy masked projection: %+v", masked)
	}
}

func TestPlatformStorage_SaveRoundtripSealsAndReads(t *testing.T) {
	ctx := context.Background()
	module, memory, _ := newModuleWithCodec(t)

	in := s3Input("plain-s3-secret")
	masked, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 0)
	if err != nil {
		t.Fatalf("save: %v", err)
	}

	stored, ok, err := memory.Get(ctx, storageSystemKey)
	if err != nil || !ok {
		t.Fatalf("get stored: ok=%v err=%v", ok, err)
	}
	var row api.PlatformStorageConfig
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode stored: %v", err)
	}
	if !credential.IsSealed(row.AccessKeySecret) {
		t.Fatalf("stored secret is not sealed: %q", row.AccessKeySecret)
	}
	if strings.Contains(string(stored.Value), "plain-s3-secret") {
		t.Fatalf("raw row leaks plaintext secret")
	}
	if row.AccessKeyID != "AKID-example" {
		t.Fatalf("access key id not kept: %+v", row)
	}

	runtime, ok, err := module.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get runtime: ok=%v err=%v", ok, err)
	}
	if runtime.AccessKeySecretPlain != "plain-s3-secret" {
		t.Fatalf("runtime secret does not decrypt: %q", runtime.AccessKeySecretPlain)
	}
	if masked.HasAccessKeySecret != true || masked.HasSessionToken != false {
		t.Fatalf("masked flags: %+v", masked)
	}
	maskedJSON, _ := json.Marshal(masked)
	if strings.Contains(string(maskedJSON), "plain-s3-secret") {
		t.Fatalf("masked projection leaks plaintext")
	}
}

func TestPlatformStorage_PlaintextSecretRejected(t *testing.T) {
	ctx := context.Background()

	// Generic KV write must not persist a readable secret either.
	module, _, _ := newModuleWithCodec(t)
	raw := json.RawMessage(`{"bucket":"b","access_key_secret":"plain-secret"}`)
	if _, err := module.Set(ctx, "admin", storageSystemKey, raw, 0); err == nil {
		t.Fatal("raw Set accepted a plaintext secret")
	}

	// Without a codec the typed axis fails closed instead of storing plaintext.
	memoryNoCodec := contracttest.NewMemory()
	noCodec, err := New(memoryNoCodec.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	_, err = noCodec.SavePlatformStorageConfig(ctx, "admin-1", s3Input("plain-secret"), 0)
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("expected ErrStoreUnavailable without codec, got %v", err)
	}
}

func TestPlatformStorage_BlankSecretKeepsStored(t *testing.T) {
	ctx := context.Background()
	module, _, _ := newModuleWithCodec(t)

	in := s3Input("stored-secret")
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 0); err != nil {
		t.Fatalf("first save: %v", err)
	}

	// Blank secret: keep the stored sealed credential, same driver.
	in.AccessKeySecret = ""
	in.AccessKeyID = ""
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 1); err != nil {
		t.Fatalf("second save: %v", err)
	}

	runtime, ok, err := module.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if runtime.AccessKeySecretPlain != "stored-secret" {
		t.Fatalf("stored secret was not kept: %q", runtime.AccessKeySecretPlain)
	}
}

func TestPlatformStorage_SwitchProviderArchivesAndRestores(t *testing.T) {
	ctx := context.Background()
	module, memory, _ := newModuleWithCodec(t)

	aliyun := api.PlatformStorageConfigInput{
		Driver:         api.DriverAliyun,
		Bucket:         "oss-bucket",
		Endpoint:       "https://oss-cn-hangzhou.aliyuncs.com",
		AccessKeyID:    "AKID-aliyun",
		AccessKeySecret: "aliyun-secret",
	}
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", aliyun, 0); err != nil {
		t.Fatalf("save aliyun: %v", err)
	}

	// Switch to s3: the aliyun sealed credentials move to the archive.
	s3 := s3Input("s3-secret")
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3, 1); err != nil {
		t.Fatalf("save s3: %v", err)
	}
	stored, _, _ := memory.Get(ctx, storageSystemKey)
	var row api.PlatformStorageConfig
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode: %v", err)
	}
	archived, ok := row.ArchivedCredentials[api.DriverAliyun]
	if !ok {
		t.Fatalf("aliyun credentials not archived: %+v", row.ArchivedCredentials)
	}
	if !credential.IsSealed(archived.AccessKeySecret) {
		t.Fatalf("archived secret is not sealed")
	}

	// Switch back to aliyun with a blank secret: the archived entry is restored
	// and removed from the archive map.
	aliyun.AccessKeySecret = ""
	aliyun.AccessKeyID = ""
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", aliyun, 2); err != nil {
		t.Fatalf("restore aliyun: %v", err)
	}
	runtime, ok, err := module.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if runtime.AccessKeySecretPlain != "aliyun-secret" {
		t.Fatalf("archived secret not restored: %q", runtime.AccessKeySecretPlain)
	}
	stored, _, _ = memory.Get(ctx, storageSystemKey)
	row = api.PlatformStorageConfig{}
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, stillArchived := row.ArchivedCredentials[api.DriverAliyun]; stillArchived {
		t.Fatalf("restored provider still listed in archive: %+v", row.ArchivedCredentials)
	}
}

func TestPlatformStorage_KeywordChangeClearsTestDigest(t *testing.T) {
	ctx := context.Background()
	module, memory, _ := newModuleWithCodec(t)

	in := s3Input("secret")
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 0); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := module.RecordPlatformStorageTest(ctx, "admin-1", "digest-1", 1); err != nil {
		t.Fatalf("record test: %v", err)
	}

	// Unchanged configuration keeps the recorded digest.
	in.AccessKeySecret = ""
	in.AccessKeyID = ""
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 2); err != nil {
		t.Fatalf("re-save unchanged: %v", err)
	}
	stored, _, _ := memory.Get(ctx, storageSystemKey)
	var row api.PlatformStorageConfig
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if row.TestedDigest != "digest-1" || row.TestedAt == "" {
		t.Fatalf("digest should be preserved on unchanged config: %+v", row)
	}

	// A keyword field change clears the test result.
	in.Bucket = "renamed-bucket"
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 3); err != nil {
		t.Fatalf("re-save changed: %v", err)
	}
	stored, _, _ = memory.Get(ctx, storageSystemKey)
	row = api.PlatformStorageConfig{}
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if row.TestedDigest != "" || row.TestedAt != "" {
		t.Fatalf("digest should be cleared after keyword change: %+v", row)
	}

	if _, err := module.RecordPlatformStorageTest(ctx, "admin-1", "digest-2", 4); err != nil {
		t.Fatalf("record test again: %v", err)
	}
	stored, _, _ = memory.Get(ctx, storageSystemKey)
	row = api.PlatformStorageConfig{}
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if row.TestedDigest != "digest-2" {
		t.Fatalf("second digest not recorded: %+v", row)
	}
}

func TestPlatformStorage_InvalidShapeRejected(t *testing.T) {
	ctx := context.Background()
	module, _, _ := newModuleWithCodec(t)

	// Unknown field on the generic KV path.
	raw := json.RawMessage(`{"bucket":"b","surprise":true}`)
	if err := validateStorage(raw); err == nil {
		t.Fatal("unknown field accepted by validateStorage")
	}
	if _, err := module.Set(ctx, "admin", storageSystemKey, raw, 0); err == nil {
		t.Fatal("unknown field accepted")
	}

	cases := []struct {
		name string
		in   api.PlatformStorageConfigInput
	}{
		{"unsupported driver", func() api.PlatformStorageConfigInput {
			v := s3Input("s")
			v.Driver = "ftp"
			return v
		}()},
		{"s3 missing region", func() api.PlatformStorageConfigInput {
			v := s3Input("s")
			v.Region = ""
			return v
		}()},
		{"local missing public base url", api.PlatformStorageConfigInput{Driver: api.DriverLocal}},
		{"qiniu cdn auth on s3", func() api.PlatformStorageConfigInput {
			v := s3Input("s")
			v.CDNAuthMode = api.CDNAuthQiniu
			return v
		}()},
		{"s3 preset on aliyun", func() api.PlatformStorageConfigInput {
			v := aliyunInput()
			v.S3Preset = api.PresetAWS
			return v
		}()},
		{"volcengine bad region", api.PlatformStorageConfigInput{
			Driver: api.DriverVolcengine, Bucket: "b", Region: "bad region",
			AccessKeyID: "ak", AccessKeySecret: "sk",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", tc.in, 0); !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("expected ErrInvalidValue, got %v", err)
			}
		})
	}

	// Fresh row with a blank required secret is rejected.
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3Input(""), 0); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("expected ErrInvalidValue for blank secret, got %v", err)
	}
}

func TestPlatformStorage_AllowUserS3StaysIndependent(t *testing.T) {
	ctx := context.Background()
	module, memory, _ := newModuleWithCodec(t)

	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3Input("secret"), 0); err != nil {
		t.Fatalf("save: %v", err)
	}
	stored, _, _ := memory.Get(ctx, storageSystemKey)
	if strings.Contains(string(stored.Value), "allow_user_s3") {
		t.Fatalf("allow_user_s3 leaked into storage.system: %s", stored.Value)
	}

	if _, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("set allow_user_s3: %v", err)
	}
	setting, ok, err := module.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok || string(setting.Value) != "true" {
		t.Fatalf("allow_user_s3 read: ok=%v value=%s err=%v", ok, setting.Value, err)
	}
	stored, _, _ = memory.Get(ctx, storageSystemKey)
	if strings.Contains(string(stored.Value), "allow_user_s3") {
		t.Fatalf("allow_user_s3 still leaked into storage.system: %s", stored.Value)
	}
}

func aliyunInput() api.PlatformStorageConfigInput {
	return api.PlatformStorageConfigInput{
		Driver:         api.DriverAliyun,
		Bucket:         "oss-bucket",
		Endpoint:       "https://oss-cn-hangzhou.aliyuncs.com",
		AccessKeyID:    "AKID-aliyun",
		AccessKeySecret: "aliyun-secret",
	}
}

func TestPlatformStorage_S8BaseURLAndEndpointValidation(t *testing.T) {
	ctx := context.Background()
	module, _, _ := newModuleWithCodec(t)

	cases := []struct {
		name string
		in   api.PlatformStorageConfigInput
	}{
		{"local public base url not a URL", api.PlatformStorageConfigInput{
			Driver: api.DriverLocal, PublicBaseURL: "not a url",
		}},
		{"local public base url carries query", api.PlatformStorageConfigInput{
			Driver: api.DriverLocal, PublicBaseURL: "https://pub.example.com?q=1",
		}},
		{"aliyun endpoint ftp scheme", func() api.PlatformStorageConfigInput {
			v := aliyunInput()
			v.Endpoint = "ftp://oss.example.com"
			return v
		}()},
		{"tencent endpoint explicit, not derived", api.PlatformStorageConfigInput{
			Driver: api.DriverTencent, Bucket: "cos-bucket", AccessKeyID: "ak", AccessKeySecret: "sk",
		}},
		{"cdn base url carries query", func() api.PlatformStorageConfigInput {
			v := s3Input("s")
			v.CDNBaseURL = "https://cdn.example.com?q=1"
			return v
		}()},
		{"public base url carries fragment", func() api.PlatformStorageConfigInput {
			v := s3Input("s")
			v.PublicBaseURL = "https://pub.example.com#frag"
			return v
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", tc.in, 0); !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("expected ErrInvalidValue, got %v", err)
			}
		})
	}
}

func TestPlatformStorage_FreshRemoteRequiresAccessKeyID(t *testing.T) {
	ctx := context.Background()
	module, _, _ := newModuleWithCodec(t)

	in := s3Input("s3-secret")
	in.AccessKeyID = ""
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 0); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("fresh remote blank AKID err = %v, want ErrInvalidValue", err)
	}
}

func TestPlatformStorage_VolcenginePathStyleForcedFalse(t *testing.T) {
	ctx := context.Background()
	module, _, _ := newModuleWithCodec(t)

	in := api.PlatformStorageConfigInput{
		Driver:          api.DriverVolcengine,
		Bucket:          "tos-bucket",
		Region:          "cn-beijing",
		AccessKeyID:     "ak",
		AccessKeySecret: "sk",
		PathStyle:       true,
	}
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", in, 0); err != nil {
		t.Fatalf("save volcengine: %v", err)
	}
	runtime, ok, err := module.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get runtime: ok=%v err=%v", ok, err)
	}
	if runtime.PathStyle {
		t.Fatalf("volcengine runtime PathStyle = true, want forced false: %+v", runtime)
	}
}
