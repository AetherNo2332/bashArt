package infra

import (
	"errors"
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
	if cfg.Storage.S3 != (S3Config{}) {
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
		Endpoint:        "https://s3.example.com:9000",
		Region:          "eu-west-1",
		Bucket:          "assets",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Secure:          true,
		PathStyle:       false,
	}
	if cfg.Storage.S3 != want {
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
