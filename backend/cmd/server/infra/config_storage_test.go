package infra

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Storage defaults to the local volume when BASHART_STORAGE_DRIVER is unset,
// and the S3 block stays zero.
func TestLoadConfig_StorageDefaultsToLocal(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Storage.Driver != "local" {
		t.Fatalf("Driver = %q, want %q", cfg.Storage.Driver, "local")
	}
	if !reflect.DeepEqual(cfg.Storage.S3, S3Config{}) {
		t.Fatalf("S3 = %+v, want the zero value", cfg.Storage.S3)
	}
}

// A complete S3 block parses field by field; the https:// scheme derives
// Secure=true and an explicit PathStyle=false is kept.
func TestLoadConfig_StorageS3FromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "s3",
		"BASHART_STORAGE_S3_ENDPOINT":          "https://s3.example.com:9000",
		"BASHART_STORAGE_S3_BUCKET":            "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID":     "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_S3_REGION":            "eu-west-1",
		"BASHART_STORAGE_S3_PATH_STYLE":        "false",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := S3Config{
		Endpoint:          "https://s3.example.com:9000",
		Region:            "eu-west-1",
		Bucket:            "assets",
		AccessKeyID:       "ak",
		SecretAccessKey:   "sk",
		Secure:            true,
		PathStyle:         false,
		PathStyleExplicit: true,
	}
	if !reflect.DeepEqual(cfg.Storage.S3, want) {
		t.Fatalf("S3 = %+v, want %+v", cfg.Storage.S3, want)
	}
}

// An unset region falls back to us-east-1; an http:// scheme derives Secure
// even when no BASHART_STORAGE_S3_SECURE override is set.
func TestLoadConfig_StorageS3Defaults(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "s3",
		"BASHART_STORAGE_S3_ENDPOINT":          "http://127.0.0.1:9000",
		"BASHART_STORAGE_S3_BUCKET":            "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID":     "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Storage.S3.Region != DefaultS3Region {
		t.Fatalf("Region = %q, want %q", cfg.Storage.S3.Region, DefaultS3Region)
	}
	if cfg.Storage.S3.Secure {
		t.Fatalf("Secure = true, want false for http:// endpoint")
	}
	if !cfg.Storage.S3.PathStyle {
		t.Fatalf("PathStyle = false, want true by default")
	}
}

// The S3 driver fails closed on a missing required field; a partial block
// must not start up and fail only at the first object write.
func TestLoadConfig_StorageS3MissingRequiredRejected(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"no endpoint", map[string]string{
			"BASHART_STORAGE_DRIVER": "s3", "BASHART_STORAGE_S3_BUCKET": "assets",
			"BASHART_STORAGE_S3_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		}},
		{"no bucket", map[string]string{
			"BASHART_STORAGE_DRIVER": "s3", "BASHART_STORAGE_S3_ENDPOINT": "http://127.0.0.1:9000",
			"BASHART_STORAGE_S3_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		}},
		{"no access key", map[string]string{
			"BASHART_STORAGE_DRIVER": "s3", "BASHART_STORAGE_S3_ENDPOINT": "http://127.0.0.1:9000",
			"BASHART_STORAGE_S3_BUCKET": "assets", "BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		}},
		{"no secret key", map[string]string{
			"BASHART_STORAGE_DRIVER": "s3", "BASHART_STORAGE_S3_ENDPOINT": "http://127.0.0.1:9000",
			"BASHART_STORAGE_S3_BUCKET": "assets", "BASHART_STORAGE_S3_ACCESS_KEY_ID": "ak",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadConfig(lookupFrom(tc.env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

// A driver other than local/s3 is rejected before anything is wired.
func TestLoadConfig_StorageUnknownDriverRejected(t *testing.T) {
	_, err := LoadConfig(lookupFrom(map[string]string{"BASHART_STORAGE_DRIVER": "ftp"}))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
	if !strings.Contains(err.Error(), "BASHART_STORAGE_DRIVER") {
		t.Fatalf("err = %v, want it to name the driver variable", err)
	}
}

// driver=local must not carry any BASHART_STORAGE_S3_* variable: a stray S3
// setting would otherwise be silently ignored on a local deployment.
func TestLoadConfig_StorageLocalMustNotSetS3Vars(t *testing.T) {
	for _, name := range s3EnvNames {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"BASHART_STORAGE_DRIVER": "local", name: "x"}
			_, err := LoadConfig(lookupFrom(env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
			if !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want it to name %s", err, name)
			}
		})
	}
}

// A scheme-less endpoint reads the SECURE override; a malformed bool fails.
func TestLoadConfig_StorageSecureOverrideAndInvalidBool(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "s3",
		"BASHART_STORAGE_S3_ENDPOINT":          "127.0.0.1:9000",
		"BASHART_STORAGE_S3_BUCKET":            "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID":     "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_S3_SECURE":            "false",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Storage.S3.Secure {
		t.Fatalf("Secure = true, want false from override")
	}

	_, err = LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "s3",
		"BASHART_STORAGE_S3_ENDPOINT":          "127.0.0.1:9000",
		"BASHART_STORAGE_S3_BUCKET":            "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID":     "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_S3_SECURE":            "not-a-bool",
	}))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

// The S3 driver parses the optional CDN base URL; the local driver must not
// carry a CDN base URL (either from env or a hand-built config).
func TestLoadConfig_StorageS3CDNBaseURL(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "s3",
		"BASHART_STORAGE_S3_ENDPOINT":          "https://s3.example.com:9000",
		"BASHART_STORAGE_S3_BUCKET":            "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID":     "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_CDN_BASE_URL":         "https://cdn.example.com",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Storage.S3.CDNBaseURL != "https://cdn.example.com" {
		t.Fatalf("CDNBaseURL = %q, want https://cdn.example.com", cfg.Storage.S3.CDNBaseURL)
	}

	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{Driver: "local", S3: S3Config{CDNBaseURL: "https://cdn.example.com"}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("local driver with CDN base URL: err = %v, want ErrInvalidConfig", err)
	}
}

// The public base URL validator accepts http/https roots and path prefixes,
// and rejects empty, scheme-less, non-http(s), userinfo, query, fragment and
// /api-suffix values.
func TestValidatePublicResourceBaseURLMatrix(t *testing.T) {
	valid := map[string]string{
		"http://example.com":              "http://example.com",
		"https://cdn.example.com":         "https://cdn.example.com",
		"https://example.com/assets":      "https://example.com/assets",
		"https://example.com/":             "https://example.com",
		"http://127.0.0.1:8080":           "http://127.0.0.1:8080",
		"  https://cdn.example.com/a/b  ": "https://cdn.example.com/a/b",
	}
	for raw, want := range valid {
		got, err := ValidatePublicResourceBaseURL(raw)
		if err != nil {
			t.Errorf("ValidatePublicResourceBaseURL(%q): %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ValidatePublicResourceBaseURL(%q) = %q, want %q", raw, got, want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"ftp://example.com",
		"example.com",
		"https://user:pass@example.com",
		"https://example.com?q=1",
		"https://example.com#frag",
		"https://example.com/api",
		"https:///nohost",
	}
	for _, raw := range invalid {
		if _, err := ValidatePublicResourceBaseURL(raw); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("ValidatePublicResourceBaseURL(%q) = %v, want ErrInvalidConfig", raw, err)
		}
	}
}

// driver=local parses the optional public base URL from the environment and
// normalizes a trailing slash away; a malformed value fails closed at load.
func TestLoadConfig_StorageLocalPublicBaseURL(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":                     "local",
		"BASHART_STORAGE_LOCAL_PUBLIC_BASE_URL": "https://cdn.example.com/",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Storage.Local.PublicBaseURL != "https://cdn.example.com" {
		t.Fatalf("PublicBaseURL = %q, want https://cdn.example.com", cfg.Storage.Local.PublicBaseURL)
	}

	_, err = LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":                     "local",
		"BASHART_STORAGE_LOCAL_PUBLIC_BASE_URL": "https://user:pass@cdn.example.com",
	}))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("malformed local public base URL: err = %v, want ErrInvalidConfig", err)
	}
}

// A hand-built local config carrying an invalid public base URL is rejected by
// Validate too; a missing one stays a bootstrap-zero value (the local wiring
// seam NewStorage fails closed on the missing base URL).
func TestConfig_ValidateRejectsInvalidLocalPublicBaseURL(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{Driver: "local", Local: LocalConfig{PublicBaseURL: "https://example.com/api"}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid local public base URL: err = %v, want ErrInvalidConfig", err)
	}
}

// The local driver wiring requires a public base URL; a missing or malformed
// one fails closed instead of producing relative browser links.
func TestNewStorage_LocalRequiresPublicBaseURL(t *testing.T) {
	if _, err := NewStorage(StorageConfig{Driver: "local"}, t.TempDir(), 0); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("local without public base URL: err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewStorage(StorageConfig{Driver: "local", Local: LocalConfig{PublicBaseURL: "https://example.com?q=1"}}, t.TempDir(), 0); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("local with malformed public base URL: err = %v, want ErrInvalidConfig", err)
	}
}

// A hand-built zero StorageConfig is the local backend and stays valid; it
// adds no new Validate failure beyond the other required Config fields.
func TestConfig_ValidateAcceptsZeroStorage(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{}
	if err := base.Validate(); err != nil {
		t.Fatalf("zero StorageConfig rejected: %v", err)
	}
}

// A hand-built S3 block with a missing field is rejected by Validate too.
func TestConfig_ValidateRejectsPartialS3(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{Driver: "s3", S3: S3Config{Bucket: "assets"}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

// A complete Tencent COS block parses field by field, including the optional
// region and CDN base URL.
func TestLoadConfig_StorageTencentFromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "tencent",
		"BASHART_STORAGE_TENCENT_ENDPOINT":     "https://cos.ap-guangzhou.myqcloud.com",
		"BASHART_STORAGE_TENCENT_REGION":       "ap-guangzhou",
		"BASHART_STORAGE_TENCENT_BUCKET":       "assets",
		"BASHART_STORAGE_TENCENT_ACCESS_KEY_ID": "ak",
		"BASHART_STORAGE_TENCENT_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_TENCENT_CDN_BASE_URL": "https://cdn.example.com",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := TencentConfig{
		Endpoint:        "https://cos.ap-guangzhou.myqcloud.com",
		Region:          "ap-guangzhou",
		Bucket:          "assets",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		CDNBaseURL:      "https://cdn.example.com",
	}
	if cfg.Storage.Tencent != want {
		t.Fatalf("Tencent = %+v, want %+v", cfg.Storage.Tencent, want)
	}
}

// The Tencent driver fails closed on a missing required field; a partial block
// must not start up and fail only at the first object write.
func TestLoadConfig_StorageTencentMissingRequiredRejected(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"no endpoint", map[string]string{
			"BASHART_STORAGE_DRIVER": "tencent", "BASHART_STORAGE_TENCENT_BUCKET": "assets",
			"BASHART_STORAGE_TENCENT_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_TENCENT_SECRET_ACCESS_KEY": "sk",
		}},
		{"no bucket", map[string]string{
			"BASHART_STORAGE_DRIVER": "tencent", "BASHART_STORAGE_TENCENT_ENDPOINT": "https://cos.ap-guangzhou.myqcloud.com",
			"BASHART_STORAGE_TENCENT_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_TENCENT_SECRET_ACCESS_KEY": "sk",
		}},
		{"no access key", map[string]string{
			"BASHART_STORAGE_DRIVER": "tencent", "BASHART_STORAGE_TENCENT_ENDPOINT": "https://cos.ap-guangzhou.myqcloud.com",
			"BASHART_STORAGE_TENCENT_BUCKET": "assets", "BASHART_STORAGE_TENCENT_SECRET_ACCESS_KEY": "sk",
		}},
		{"no secret key", map[string]string{
			"BASHART_STORAGE_DRIVER": "tencent", "BASHART_STORAGE_TENCENT_ENDPOINT": "https://cos.ap-guangzhou.myqcloud.com",
			"BASHART_STORAGE_TENCENT_BUCKET": "assets", "BASHART_STORAGE_TENCENT_ACCESS_KEY_ID": "ak",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadConfig(lookupFrom(tc.env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

// driver=local must not carry any BASHART_STORAGE_TENCENT_* variable: a stray
// Tencent setting would otherwise be silently ignored on a local deployment.
func TestLoadConfig_StorageLocalMustNotSetTencentVars(t *testing.T) {
	for _, name := range tencentEnvNames {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"BASHART_STORAGE_DRIVER": "local", name: "x"}
			_, err := LoadConfig(lookupFrom(env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
			if !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want it to name %s", err, name)
			}
		})
	}
}

// A hand-built partial Tencent block is rejected by Validate too.
func TestConfig_ValidateRejectsPartialTencent(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{Driver: "tencent", Tencent: TencentConfig{Bucket: "assets"}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

// A complete Volcengine TOS block parses field by field; the console native
// endpoint is normalized to the S3-compatible host and the region is kept.
func TestLoadConfig_StorageVolcengineFromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":                     "volcengine",
		"BASHART_STORAGE_VOLCENGINE_ENDPOINT":       "tos-cn-beijing.volces.com",
		"BASHART_STORAGE_VOLCENGINE_REGION":         "cn-beijing",
		"BASHART_STORAGE_VOLCENGINE_BUCKET":         "assets",
		"BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID":  "ak",
		"BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_VOLCENGINE_CDN_BASE_URL":  "https://cdn.example.com",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := VolcengineConfig{
		Endpoint:        "https://tos-s3-cn-beijing.volces.com",
		Region:          "cn-beijing",
		Bucket:          "assets",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		CDNBaseURL:      "https://cdn.example.com",
	}
	if cfg.Storage.Volcengine != want {
		t.Fatalf("Volcengine = %+v, want %+v", cfg.Storage.Volcengine, want)
	}
}

// The Volcengine driver fails closed on a missing required field; a partial
// block must not start up and fail only at the first object write.
func TestLoadConfig_StorageVolcengineMissingRequiredRejected(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"no endpoint", map[string]string{
			"BASHART_STORAGE_DRIVER": "volcengine", "BASHART_STORAGE_VOLCENGINE_BUCKET": "assets",
			"BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY": "sk",
		}},
		{"no bucket", map[string]string{
			"BASHART_STORAGE_DRIVER": "volcengine", "BASHART_STORAGE_VOLCENGINE_ENDPOINT": "https://tos-s3-cn-beijing.volces.com",
			"BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY": "sk",
		}},
		{"no access key", map[string]string{
			"BASHART_STORAGE_DRIVER": "volcengine", "BASHART_STORAGE_VOLCENGINE_ENDPOINT": "https://tos-s3-cn-beijing.volces.com",
			"BASHART_STORAGE_VOLCENGINE_BUCKET": "assets", "BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY": "sk",
		}},
		{"no secret key", map[string]string{
			"BASHART_STORAGE_DRIVER": "volcengine", "BASHART_STORAGE_VOLCENGINE_ENDPOINT": "https://tos-s3-cn-beijing.volces.com",
			"BASHART_STORAGE_VOLCENGINE_BUCKET": "assets", "BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID": "ak",
		}},
		{"custom domain rejected", map[string]string{
			"BASHART_STORAGE_DRIVER": "volcengine", "BASHART_STORAGE_VOLCENGINE_ENDPOINT": "https://tos.example.com",
			"BASHART_STORAGE_VOLCENGINE_REGION": "cn-beijing", "BASHART_STORAGE_VOLCENGINE_BUCKET": "assets",
			"BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY": "sk",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadConfig(lookupFrom(tc.env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

// driver=local must not carry any BASHART_STORAGE_VOLCENGINE_* variable: a
// stray Volcengine setting would otherwise be silently ignored on a local
// deployment.
func TestLoadConfig_StorageLocalMustNotSetVolcengineVars(t *testing.T) {
	for _, name := range volcengineEnvNames {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"BASHART_STORAGE_DRIVER": "local", name: "x"}
			_, err := LoadConfig(lookupFrom(env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
			if !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want it to name %s", err, name)
			}
		})
	}
}

// A hand-built partial Volcengine block is rejected by Validate too.
func TestConfig_ValidateRejectsPartialVolcengine(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{Driver: "volcengine", Volcengine: VolcengineConfig{Bucket: "assets"}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

// A complete Qiniu Kodo block parses field by field from the environment.
func TestLoadConfig_StorageQiniuFromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":                  "qiniu",
		"BASHART_STORAGE_QINIU_ENDPOINT":          "https://up-z0.qiniup.com",
		"BASHART_STORAGE_QINIU_REGION":            "z0",
		"BASHART_STORAGE_QINIU_BUCKET":            "assets",
		"BASHART_STORAGE_QINIU_ACCESS_KEY_ID":     "ak",
		"BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_QINIU_CDN_BASE_URL":      "https://cdn.example.com",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := QiniuConfig{
		Endpoint:        "https://up-z0.qiniup.com",
		Region:          "z0",
		Bucket:          "assets",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		CDNBaseURL:      "https://cdn.example.com",
	}
	if cfg.Storage.Qiniu != want {
		t.Fatalf("Qiniu = %+v, want %+v", cfg.Storage.Qiniu, want)
	}
}

// The Qiniu driver fails closed on a missing required field or an illegal zone;
// a half-configured block must not start up and fail only at the first IO.
func TestLoadConfig_StorageQiniuMissingRequiredRejected(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"no access key", map[string]string{
			"BASHART_STORAGE_DRIVER": "qiniu", "BASHART_STORAGE_QINIU_REGION": "z0",
			"BASHART_STORAGE_QINIU_BUCKET": "assets", "BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY": "sk",
		}},
		{"no secret key", map[string]string{
			"BASHART_STORAGE_DRIVER": "qiniu", "BASHART_STORAGE_QINIU_REGION": "z0",
			"BASHART_STORAGE_QINIU_BUCKET": "assets", "BASHART_STORAGE_QINIU_ACCESS_KEY_ID": "ak",
		}},
		{"no bucket", map[string]string{
			"BASHART_STORAGE_DRIVER": "qiniu", "BASHART_STORAGE_QINIU_REGION": "z0",
			"BASHART_STORAGE_QINIU_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY": "sk",
		}},
		{"no region", map[string]string{
			"BASHART_STORAGE_DRIVER": "qiniu", "BASHART_STORAGE_QINIU_BUCKET": "assets",
			"BASHART_STORAGE_QINIU_ACCESS_KEY_ID": "ak", "BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY": "sk",
		}},
		{"illegal region", map[string]string{
			"BASHART_STORAGE_DRIVER": "qiniu", "BASHART_STORAGE_QINIU_REGION": "mars-1",
			"BASHART_STORAGE_QINIU_BUCKET": "assets", "BASHART_STORAGE_QINIU_ACCESS_KEY_ID": "ak",
			"BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY": "sk",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadConfig(lookupFrom(tc.env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

// driver=local must not carry any BASHART_STORAGE_QINIU_* variable: a stray
// Qiniu setting would otherwise be silently ignored on a local deployment.
func TestLoadConfig_StorageLocalMustNotSetQiniuVars(t *testing.T) {
	for _, name := range qiniuEnvNames {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"BASHART_STORAGE_DRIVER": "local", name: "x"}
			_, err := LoadConfig(lookupFrom(env))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
			if !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want it to name %s", err, name)
			}
		})
	}
}

// The generic read-exit delivery switches parse from env: the auth mode must be
// "", public or qiniu; RequireCDN and AllowPrivateProxy default to false. An
// unknown auth mode fails closed at load.
func TestLoadConfig_StorageDeliverySwitches(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":               "s3",
		"BASHART_STORAGE_S3_ENDPOINT":          "https://s3.example.com",
		"BASHART_STORAGE_S3_BUCKET":           "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID":    "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_CDN_AUTH_MODE":        "public",
		"BASHART_STORAGE_REQUIRE_CDN":          "true",
		"BASHART_STORAGE_ALLOW_PRIVATE_PROXY": "true",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := Delivery{
		CDNAuthMode:       CDNAuthModePublic,
		RequireCDN:       true,
		AllowPrivateProxy: true,
	}
	if cfg.Storage.Delivery != want {
		t.Fatalf("Delivery = %+v, want %+v", cfg.Storage.Delivery, want)
	}

	_, err = LoadConfig(lookupFrom(map[string]string{
		"BASHART_STORAGE_DRIVER":        "s3",
		"BASHART_STORAGE_S3_ENDPOINT":  "https://s3.example.com",
		"BASHART_STORAGE_S3_BUCKET":    "assets",
		"BASHART_STORAGE_S3_ACCESS_KEY_ID": "ak",
		"BASHART_STORAGE_S3_SECRET_ACCESS_KEY": "sk",
		"BASHART_STORAGE_CDN_AUTH_MODE": "v2",
	}))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("unknown auth mode: err = %v, want ErrInvalidConfig", err)
	}
}

// NewStorage attaches the resolved Delivery policy to every returned backend;
// the read-exit switches travel with the Storage rather than living as a second
// wiring layer.
func TestNewStorage_AttachesDelivery(t *testing.T) {
	delivery := Delivery{
		Provider:          "local",
		CDNBaseURL:        "https://cdn.example.com",
		CDNAuthMode:       CDNAuthModePublic,
		RequireCDN:        true,
		AllowPrivateProxy: true,
		PathPrefix:        "assets",
	}
	st, err := NewStorage(StorageConfig{
		Driver:  "local",
		Local:   LocalConfig{PublicBaseURL: "https://origin.example.com"},
		Delivery: delivery,
	}, t.TempDir(), 0)
	if err != nil {
		t.Fatalf("new storage: %v", err)
	}
	if st.Delivery != delivery {
		t.Fatalf("Delivery = %+v, want %+v", st.Delivery, delivery)
	}
}

// A hand-built partial or illegal-zone Qiniu block is rejected by Validate too.
func TestConfig_ValidateRejectsPartialQiniu(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	base.Storage = StorageConfig{Driver: "qiniu", Qiniu: QiniuConfig{Bucket: "assets"}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}

	base.Storage = StorageConfig{Driver: "qiniu", Qiniu: QiniuConfig{
		Region: "mars-1", Bucket: "assets", AccessKeyID: "ak", SecretAccessKey: "sk",
	}}
	if err := base.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("illegal region err = %v, want ErrInvalidConfig", err)
	}
}
