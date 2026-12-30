package policysettings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	auditapi "bashart/backend/capability/audit/api"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/tx"
)

// Codec associations bind a sealed token to its domain and field. The platform
// row has no owner id; archived credentials carry their provider in the
// association so a token cannot be moved between providers.
const (
	codecAssociationPlatformSecret = "policysettings:storage.system:access_key_secret"
	codecAssociationPlatformToken  = "policysettings:storage.system:session_token"
)

// GetPlatformStorageConfig reads the platform storage configuration for the
// composition root: the active credentials are decrypted through the injected
// codec. A missing row reports ok=false; a corrupt row or an unopenable sealed
// credential fails closed instead of projecting a zero configuration.
func (m *Module) GetPlatformStorageConfig(ctx context.Context) (api.PlatformStorageRuntime, bool, error) {
	_, row, ok, err := m.readPlatformSetting(ctx)
	if err != nil {
		return api.PlatformStorageRuntime{}, false, err
	}
	if !ok {
		return api.PlatformStorageRuntime{}, false, nil
	}
	secret, err := m.openSecret(codecAssociationPlatformSecret, row.AccessKeySecret)
	if err != nil {
		return api.PlatformStorageRuntime{}, false, err
	}
	token, err := m.openSecret(codecAssociationPlatformToken, row.SessionToken)
	if err != nil {
		return api.PlatformStorageRuntime{}, false, err
	}
	return api.PlatformStorageRuntime{
		PlatformStorageConfig: row,
		AccessKeySecretPlain:  secret,
		SessionTokenPlain:     token,
	}, true, nil
}

// MaskedPlatformStorageConfig reads the admin-safe projection. A missing row
// projects as the zero value; sealed secret material is never echoed, only
// whether a credential is configured.
func (m *Module) MaskedPlatformStorageConfig(ctx context.Context) (api.MaskedPlatformStorageConfig, error) {
	setting, row, ok, err := m.readPlatformSetting(ctx)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}
	if !ok {
		return api.MaskedPlatformStorageConfig{}, nil
	}
	return maskPlatformStorage(row, setting.Revision), nil
}

// SavePlatformStorageConfig validates the submission, keeps blank submitted
// credentials, archives the previous provider's secrets on a driver switch,
// seals submitted plaintext secrets through the injected codec and persists the
// row under the revision CAS. A change to a connection keyword field clears the
// test digest (stale). It returns the admin-safe projection of the stored row.
func (m *Module) SavePlatformStorageConfig(ctx context.Context, actorID string, in api.PlatformStorageConfigInput, expectedRevision int64) (api.MaskedPlatformStorageConfig, error) {
	actor, err := normaliseActor(actorID)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}
	if expectedRevision < 0 {
		return api.MaskedPlatformStorageConfig{}, fmt.Errorf("%w: expected_revision must be >= 0", api.ErrInvalidValue)
	}
	if err := validatePlatformStorageInput(in); err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}

	_, current, _, err := m.readPlatformSetting(ctx)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}

	candidate, err := m.mergePlatformStorage(current, in)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}

	// Keyword-field changes invalidate the prior test result; otherwise the
	// stored digest and timestamp are kept.
	currentSecret, err := m.openSecret(codecAssociationPlatformSecret, current.AccessKeySecret)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}
	currentToken, err := m.openSecret(codecAssociationPlatformToken, current.SessionToken)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}
	// Open the candidate's effective sealed credentials: a blank submission
	// keeps the stored sealed token, so the fingerprint compares plaintext.
	candidateSecret, err := m.openSecret(codecAssociationPlatformSecret, candidate.AccessKeySecret)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}
	candidateToken, err := m.openSecret(codecAssociationPlatformToken, candidate.SessionToken)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, err
	}
	if !platformStorageFingerprintEqual(current, currentSecret, currentToken, candidate, candidateSecret, candidateToken) {
		candidate.TestedDigest = ""
		candidate.TestedAt = ""
	} else {
		candidate.TestedDigest = current.TestedDigest
		candidate.TestedAt = current.TestedAt
	}

	now := m.deps.Now().UTC()
	candidate.UpdatedAt = now.Format(time.RFC3339Nano)
	candidate.UpdatedBy = actor

	value, err := json.Marshal(candidate)
	if err != nil {
		return api.MaskedPlatformStorageConfig{}, fmt.Errorf("%w: storage.system could not be encoded", api.ErrInvalidValue)
	}
	nextRevision := expectedRevision + 1
	requestID := ""
	if m.deps.NewID != nil {
		requestID, err = m.deps.NewID()
		if err != nil {
			return api.MaskedPlatformStorageConfig{}, err
		}
	}
	setting := api.Setting{
		Key:       storageSystemKey,
		Value:     value,
		UpdatedBy: actor,
		CreatedAt: now,
		UpdatedAt: now,
		Revision:  nextRevision,
	}
	then := func(txn tx.Tx) error {
		return m.deps.Audit.AppendTx(ctx, txn, auditapi.Entry{
			ActorUserID: actor,
			Action:      "policysettings.set",
			TargetType:  "system_setting",
			TargetID:    storageSystemKey,
			Summary:     fmt.Sprintf("set %s revision %d", storageSystemKey, nextRevision),
			RequestID:   requestID,
			TraceID:     requestID,
			Metadata: map[string]string{
				"key":      storageSystemKey,
				"revision": strconv.FormatInt(nextRevision, 10),
			},
		})
	}
	stored, err := m.deps.Values.Set(ctx, setting, expectedRevision, then)
	if err != nil {
		if errors.Is(err, api.ErrRevisionConflict) {
			return api.MaskedPlatformStorageConfig{}, err
		}
		return api.MaskedPlatformStorageConfig{}, storeError(err)
	}
	return maskPlatformStorage(candidate, stored.Revision), nil
}

// RecordPlatformStorageTest writes the connection-test digest and timestamp onto
// the existing platform storage row. An unconfigured row fails closed; the
// probe object itself is never persisted here.
func (m *Module) RecordPlatformStorageTest(ctx context.Context, actorID, digest string, expectedRevision int64) (api.Setting, error) {
	actor, err := normaliseActor(actorID)
	if err != nil {
		return api.Setting{}, err
	}
	digest = strings.TrimSpace(digest)
	if digest == "" {
		return api.Setting{}, fmt.Errorf("%w: tested digest is required", api.ErrInvalidValue)
	}
	if expectedRevision < 0 {
		return api.Setting{}, fmt.Errorf("%w: expected_revision must be >= 0", api.ErrInvalidValue)
	}
	_, row, hasCurrent, err := m.readPlatformSetting(ctx)
	if err != nil {
		return api.Setting{}, err
	}
	if !hasCurrent {
		return api.Setting{}, fmt.Errorf("%w: storage.system has no row", api.ErrMissingKey)
	}
	now := m.deps.Now().UTC()
	row.TestedDigest = digest
	row.TestedAt = now.Format(time.RFC3339Nano)
	row.UpdatedAt = row.TestedAt
	row.UpdatedBy = actor

	value, err := json.Marshal(row)
	if err != nil {
		return api.Setting{}, fmt.Errorf("%w: storage.system could not be encoded", api.ErrInvalidValue)
	}
	nextRevision := expectedRevision + 1
	requestID := ""
	if m.deps.NewID != nil {
		requestID, err = m.deps.NewID()
		if err != nil {
			return api.Setting{}, err
		}
	}
	setting := api.Setting{
		Key:       storageSystemKey,
		Value:     value,
		UpdatedBy: actor,
		CreatedAt: now,
		UpdatedAt: now,
		Revision:  nextRevision,
	}
	then := func(txn tx.Tx) error {
		return m.deps.Audit.AppendTx(ctx, txn, auditapi.Entry{
			ActorUserID: actor,
			Action:      "policysettings.storage_test",
			TargetType:  "system_setting",
			TargetID:    storageSystemKey,
			Summary:     fmt.Sprintf("record storage test %s revision %d", storageSystemKey, nextRevision),
			RequestID:   requestID,
			TraceID:     requestID,
			Metadata: map[string]string{
				"key":      storageSystemKey,
				"revision": strconv.FormatInt(nextRevision, 10),
			},
		})
	}
	stored, err := m.deps.Values.Set(ctx, setting, expectedRevision, then)
	if err != nil {
		if errors.Is(err, api.ErrRevisionConflict) {
			return api.Setting{}, err
		}
		return api.Setting{}, storeError(err)
	}
	return stored, nil
}

// ProbePlatformStorageDraft merges the submission with the stored row exactly
// like SavePlatformStorageConfig, opens the effective credentials and returns
// the runtime for the connectivity self-check. Nothing is persisted: a missing
// row projects the submitted draft, and a blank submitted secret keeps the
// stored sealed credential. The wiring side turns this runtime into a temporary
// probe driver; the capability owns no backend.
func (m *Module) ProbePlatformStorageDraft(ctx context.Context, in api.PlatformStorageConfigInput) (api.PlatformStorageRuntime, error) {
	if err := validatePlatformStorageInput(in); err != nil {
		return api.PlatformStorageRuntime{}, err
	}
	_, current, _, err := m.readPlatformSetting(ctx)
	if err != nil {
		return api.PlatformStorageRuntime{}, err
	}
	candidate, err := m.mergePlatformStorage(current, in)
	if err != nil {
		return api.PlatformStorageRuntime{}, err
	}
	secret, err := m.openSecret(codecAssociationPlatformSecret, candidate.AccessKeySecret)
	if err != nil {
		return api.PlatformStorageRuntime{}, err
	}
	token, err := m.openSecret(codecAssociationPlatformToken, candidate.SessionToken)
	if err != nil {
		return api.PlatformStorageRuntime{}, err
	}
	return api.PlatformStorageRuntime{
		PlatformStorageConfig: candidate,
		AccessKeySecretPlain:  secret,
		SessionTokenPlain:     token,
	}, nil
}

// readPlatformSetting decodes the storage.system row. A missing row reports
// ok=false; a corrupt row fails closed as ErrInvalidValue rather than yielding
// a zero configuration.
func (m *Module) readPlatformSetting(ctx context.Context) (api.Setting, api.PlatformStorageConfig, bool, error) {
	setting, ok, err := m.deps.Values.Get(ctx, storageSystemKey)
	if err != nil {
		return api.Setting{}, api.PlatformStorageConfig{}, false, storeError(err)
	}
	if !ok {
		return api.Setting{}, api.PlatformStorageConfig{}, false, nil
	}
	var row api.PlatformStorageConfig
	if err := json.Unmarshal(setting.Value, &row); err != nil {
		return api.Setting{}, api.PlatformStorageConfig{}, false, fmt.Errorf("%w: storage.system is not a valid storage object", api.ErrInvalidValue)
	}
	return setting, row, true, nil
}

// mergePlatformStorage builds the candidate row from the submission and the
// stored row. A blank secret keeps the stored sealed credential on the same
// driver; a driver switch cannot reuse another provider's secret. The previous
// provider's sealed credentials are archived, and the candidate driver's own
// archive entry is restored to the active row.
func (m *Module) mergePlatformStorage(current api.PlatformStorageConfig, in api.PlatformStorageConfigInput) (api.PlatformStorageConfig, error) {
	candidate := api.PlatformStorageConfig{
		Driver:            strings.TrimSpace(in.Driver),
		Bucket:            strings.TrimSpace(in.Bucket),
		Endpoint:          trimTrailingSlash(strings.TrimSpace(in.Endpoint)),
		Region:            strings.TrimSpace(in.Region),
		PathPrefix:        strings.Trim(strings.TrimSpace(in.PathPrefix), "/"),
		PublicBaseURL:     trimTrailingSlash(strings.TrimSpace(in.PublicBaseURL)),
		CDNBaseURL:        trimTrailingSlash(strings.TrimSpace(in.CDNBaseURL)),
		CDNAuthMode:       strings.ToLower(strings.TrimSpace(in.CDNAuthMode)),
		RequireCDN:        in.RequireCDN,
		AllowPrivateProxy: in.AllowPrivateProxy,
		PathStyle:         in.PathStyle,
		S3Preset:          strings.TrimSpace(in.S3Preset),
	}

	// Archive the previous provider's sealed credentials on a switch; a
	// candidate driver with its own archived entry restores that entry.
	archived := cloneCredentials(current.ArchivedCredentials)
	restored := archived[candidate.Driver]
	if current.Driver != "" && current.Driver != candidate.Driver &&
		(current.AccessKeyID != "" || current.AccessKeySecret != "") {
		archived[current.Driver] = api.ProviderCredentials{
			AccessKeyID:     current.AccessKeyID,
			AccessKeySecret: current.AccessKeySecret,
			SessionToken:    current.SessionToken,
		}
	}
	delete(archived, candidate.Driver)
	candidate.ArchivedCredentials = archived

	accessKeyID := strings.TrimSpace(in.AccessKeyID)
	if accessKeyID == "" {
		switch {
		case current.Driver == candidate.Driver:
			accessKeyID = current.AccessKeyID
		case restored.AccessKeyID != "":
			accessKeyID = restored.AccessKeyID
		}
	}
	candidate.AccessKeyID = accessKeyID

	// A fresh remote configuration has no stored or archived access key id to
	// fall back to: an AKID must be submitted explicitly rather than saved blank.
	if candidate.Driver != api.DriverLocal && strings.TrimSpace(candidate.AccessKeyID) == "" {
		return api.PlatformStorageConfig{}, fmt.Errorf("%w: access_key_id is required for driver %q", api.ErrInvalidValue, candidate.Driver)
	}
	// Volcengine TOS authenticates over the fixed virtual-hosted style; a
	// submitted path_style flag is overridden on save.
	if candidate.Driver == api.DriverVolcengine {
		candidate.PathStyle = false
	}

	secretIn := strings.TrimSpace(in.AccessKeySecret)
	switch {
	case secretIn == "" && current.Driver == candidate.Driver:
		candidate.AccessKeySecret = current.AccessKeySecret
	case secretIn == "" && restored.AccessKeySecret != "":
		candidate.AccessKeySecret = restored.AccessKeySecret
	case secretIn == "" && candidate.Driver == api.DriverLocal:
		// The local driver serves the local volume and has no upstream credential
		// to archive or restore; a blank secret stays blank rather than failing.
		candidate.AccessKeySecret = ""
	case secretIn == "":
		return api.PlatformStorageConfig{}, fmt.Errorf("%w: access_key_secret is required for driver %q", api.ErrInvalidValue, candidate.Driver)
	default:
		sealed, err := m.sealSecret(codecAssociationPlatformSecret, secretIn)
		if err != nil {
			return api.PlatformStorageConfig{}, err
		}
		candidate.AccessKeySecret = sealed
	}

	tokenIn := strings.TrimSpace(in.SessionToken)
	switch candidate.Driver {
	case api.DriverLocal, api.DriverVolcengine:
		// local has no upstream credentials; TOS authenticates with long-lived
		// AK/SK only, so a session token is not persisted for either.
		candidate.SessionToken = ""
	default:
		switch {
		case tokenIn == "" && current.Driver == candidate.Driver:
			candidate.SessionToken = current.SessionToken
		case tokenIn == "" && restored.SessionToken != "":
			candidate.SessionToken = restored.SessionToken
		case tokenIn == "":
			candidate.SessionToken = ""
		default:
			sealed, err := m.sealSecret(codecAssociationPlatformToken, tokenIn)
			if err != nil {
				return api.PlatformStorageConfig{}, err
			}
			candidate.SessionToken = sealed
		}
	}

	return candidate, nil
}

// rejectPlaintextSecrets refuses a secret field that reaches the raw KV write
// as plaintext: at rest every credential is an enc:v1: sealed token. The typed
// Save axis seals submitted plaintext through the injected codec; this gate
// keeps the generic Set path from persisting a readable secret.
func rejectPlaintextSecrets(value api.PlatformStorageConfig) error {
	check := func(field, sealed string) error {
		if strings.TrimSpace(sealed) != "" && !credential.IsSealed(sealed) {
			return fmt.Errorf("%s must be an enc:v1: sealed token", field)
		}
		return nil
	}
	if err := check("access_key_secret", value.AccessKeySecret); err != nil {
		return err
	}
	if err := check("session_token", value.SessionToken); err != nil {
		return err
	}
	for provider, cred := range value.ArchivedCredentials {
		if err := check("archived_credentials."+provider+".access_key_secret", cred.AccessKeySecret); err != nil {
			return err
		}
		if err := check("archived_credentials."+provider+".session_token", cred.SessionToken); err != nil {
			return err
		}
	}
	return nil
}

// sealSecret encrypts one plaintext credential. A nil codec fails closed: the
// capability never falls back to storing plaintext.
func (m *Module) sealSecret(association, plaintext string) (string, error) {
	if m.deps.CredentialCodec == nil {
		return "", fmt.Errorf("%w: credential codec is not configured", api.ErrStoreUnavailable)
	}
	sealed, err := m.deps.CredentialCodec.Seal(association, plaintext)
	if err != nil {
		return "", fmt.Errorf("%w: seal credential: %v", api.ErrStoreUnavailable, err)
	}
	return sealed, nil
}

// openSecret decrypts one stored sealed token. An empty secret stays empty; a
// sealed token cannot be opened without the codec, which fails closed.
func (m *Module) openSecret(association, sealed string) (string, error) {
	if strings.TrimSpace(sealed) == "" {
		return "", nil
	}
	if m.deps.CredentialCodec == nil {
		return "", fmt.Errorf("%w: sealed credential cannot be opened without codec", api.ErrStoreUnavailable)
	}
	plain, err := m.deps.CredentialCodec.Open(association, sealed)
	if err != nil {
		return "", fmt.Errorf("%w: open credential: %v", api.ErrStoreUnavailable, err)
	}
	return plain, nil
}

// maskPlatformStorage projects the stored row onto the admin-safe DTO without
// any secret material.
func maskPlatformStorage(row api.PlatformStorageConfig, revision int64) api.MaskedPlatformStorageConfig {
	return api.MaskedPlatformStorageConfig{
		Driver:             row.Driver,
		Bucket:             row.Bucket,
		Endpoint:           row.Endpoint,
		Region:             row.Region,
		PathPrefix:         row.PathPrefix,
		PublicBaseURL:      row.PublicBaseURL,
		CDNBaseURL:         row.CDNBaseURL,
		CDNAuthMode:        row.CDNAuthMode,
		RequireCDN:         row.RequireCDN,
		AllowPrivateProxy:  row.AllowPrivateProxy,
		PathStyle:          row.PathStyle,
		S3Preset:           row.S3Preset,
		HasAccessKeySecret: strings.TrimSpace(row.AccessKeySecret) != "",
		HasSessionToken:    strings.TrimSpace(row.SessionToken) != "",
		TestedDigest:       row.TestedDigest,
		TestedAt:           row.TestedAt,
		Revision:           revision,
		UpdatedBy:          row.UpdatedBy,
		UpdatedAt:          row.UpdatedAt,
	}
}

// cloneCredentials copies the archived provider map so the stored row is never
// mutated through a shared reference.
func cloneCredentials(in map[string]api.ProviderCredentials) map[string]api.ProviderCredentials {
	out := make(map[string]api.ProviderCredentials, len(in))
	for provider, cred := range in {
		out[provider] = cred
	}
	return out
}

// platformStorageFingerprintEqual compares the connection keyword fields of two
// rows. Secrets are compared as plaintext so a re-seal does not count as a
// configuration change; only a real value change invalidates the test result.
func platformStorageFingerprintEqual(current api.PlatformStorageConfig, currentSecret, currentToken string, candidate api.PlatformStorageConfig, candidateSecret, candidateToken string) bool {
	normalize := func(row api.PlatformStorageConfig, secret, token string) map[string]any {
		return map[string]any{
			"driver":              row.Driver,
			"bucket":              row.Bucket,
			"endpoint":            row.Endpoint,
			"region":              row.Region,
			"path_prefix":         row.PathPrefix,
			"public_base_url":     row.PublicBaseURL,
			"cdn_base_url":        row.CDNBaseURL,
			"cdn_auth_mode":       row.CDNAuthMode,
			"require_cdn":         row.RequireCDN,
			"allow_private_proxy": row.AllowPrivateProxy,
			"path_style":          row.PathStyle,
			"s3_preset":           row.S3Preset,
			"access_key_id":       row.AccessKeyID,
			"access_key_secret":   secret,
			"session_token":       token,
		}
	}
	left, _ := json.Marshal(normalize(current, currentSecret, currentToken))
	right, _ := json.Marshal(normalize(candidate, candidateSecret, candidateToken))
	return string(left) == string(right)
}

// validatePlatformStorageInput gates the submission shape and per-driver
// required fields. It is a pure check: no IO, no infrastructure package.
func validatePlatformStorageInput(in api.PlatformStorageConfigInput) error {
	switch in.Driver {
	case api.DriverLocal, api.DriverAliyun, api.DriverTencent, api.DriverQiniu, api.DriverVolcengine, api.DriverS3:
	default:
		return fmt.Errorf("%w: driver %q is not supported", api.ErrInvalidValue, in.Driver)
	}
	switch in.CDNAuthMode {
	case "", api.CDNAuthPublic, api.CDNAuthQiniu:
	default:
		return fmt.Errorf("%w: cdn_auth_mode must be public or qiniu", api.ErrInvalidValue)
	}
	if in.CDNAuthMode == api.CDNAuthQiniu && in.Driver != api.DriverQiniu {
		return fmt.Errorf("%w: cdn_auth_mode qiniu is only valid for the qiniu driver", api.ErrInvalidValue)
	}
	if in.S3Preset != "" && in.Driver != api.DriverS3 {
		return fmt.Errorf("%w: s3_preset only applies to the s3 driver", api.ErrInvalidValue)
	}
	if in.S3Preset != "" {
		switch in.S3Preset {
		case api.PresetAWS, api.PresetR2, api.PresetB2, api.PresetRustFS, api.PresetCustom:
		default:
			return fmt.Errorf("%w: s3_preset %q is not supported", api.ErrInvalidValue, in.S3Preset)
		}
	}

	switch in.Driver {
	case api.DriverLocal:
		if strings.TrimSpace(in.PublicBaseURL) == "" {
			return fmt.Errorf("%w: public_base_url is required for the local driver", api.ErrInvalidValue)
		}
	case api.DriverVolcengine:
		if strings.TrimSpace(in.Region) == "" && strings.TrimSpace(in.Endpoint) == "" {
			return fmt.Errorf("%w: region or endpoint is required for the volcengine driver", api.ErrInvalidValue)
		}
		if err := validateVolcengineLocation(in.Region, in.Endpoint); err != nil {
			return err
		}
	case api.DriverS3:
		if strings.TrimSpace(in.Region) == "" {
			return fmt.Errorf("%w: region is required for the s3 driver", api.ErrInvalidValue)
		}
		if strings.TrimSpace(in.Endpoint) == "" {
			return fmt.Errorf("%w: endpoint is required for the s3 driver", api.ErrInvalidValue)
		}
		if err := validateStorageEndpoint(in.Endpoint); err != nil {
			return err
		}
	default:
		if strings.TrimSpace(in.Bucket) == "" {
			return fmt.Errorf("%w: bucket is required for driver %q", api.ErrInvalidValue, in.Driver)
		}
		if strings.TrimSpace(in.Endpoint) == "" {
			return fmt.Errorf("%w: endpoint is required for driver %q", api.ErrInvalidValue, in.Driver)
		}
		// aliyun / tencent / qiniu endpoints share the same root-URL gate; the
		// tencent endpoint is explicitly submitted, never derived from the region.
		if err := validateStorageEndpoint(in.Endpoint); err != nil {
			return err
		}
	}

	if in.Driver != api.DriverLocal && strings.TrimSpace(in.Bucket) == "" {
		return fmt.Errorf("%w: bucket is required", api.ErrInvalidValue)
	}
	if err := validateResourceBaseURL("public_base_url", in.PublicBaseURL); err != nil {
		return err
	}
	if err := validateResourceBaseURL("cdn_base_url", in.CDNBaseURL); err != nil {
		return err
	}
	return nil
}

// validateVolcengineLocation checks the TOS region shape and that the endpoint,
// when present, is an official TOS domain whose region matches the submitted
// one. Custom domains are refused: they could bypass the user-S3 switch. URL
// parsing and the private-address guard run through foundation/outbound; the
// regexes are compiled inside the function so the package holds no mutable table.
func validateVolcengineLocation(region, endpoint string) error {
	regionRe := regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)
	hostRe := regexp.MustCompile(`^(?:bucket\.)?tos-(?:s3-)?([a-z0-9]+(?:-[a-z0-9]+)+)\.(volces\.com|ivolces\.com)$`)
	if region != "" && !regionRe.MatchString(region) {
		return fmt.Errorf("%w: volcengine region %q is invalid", api.ErrInvalidValue, region)
	}
	if strings.TrimSpace(endpoint) == "" {
		return nil
	}
	u, err := outbound.CheckURL(strings.TrimSpace(endpoint), outbound.Policy{AllowPrivate: true})
	if err != nil {
		return fmt.Errorf("%w: volcengine endpoint %q is not a valid URL", api.ErrInvalidValue, endpoint)
	}
	m := hostRe.FindStringSubmatch(u.Hostname())
	if m == nil {
		return fmt.Errorf("%w: volcengine endpoint %q must be an official TOS domain", api.ErrInvalidValue, endpoint)
	}
	if region != "" && m[1] != region {
		return fmt.Errorf("%w: volcengine endpoint region %q does not match region %q", api.ErrInvalidValue, m[1], region)
	}
	return nil
}

// validateResourceBaseURL validates an optional public base / CDN origin URL:
// an http(s) URL with no embedded credentials, query or fragment. A trailing
// prefix path is allowed (the local volume can serve under a prefix), matching
// the infra public-base-URL rule.
func validateResourceBaseURL(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	u, err := outbound.CheckURL(strings.TrimSpace(value), outbound.Policy{AllowPrivate: true, AllowInsecure: true})
	if err != nil {
		return fmt.Errorf("%w: %s must be an http/https origin URL", api.ErrInvalidValue, field)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: %s must not contain query parameters or a fragment", api.ErrInvalidValue, field)
	}
	return nil
}

// validateStorageEndpoint rejects an endpoint carrying credentials, a path, a
// query or a fragment: only the service root URL is stored. URL parsing and the
// private-address guard run through foundation/outbound.
func validateStorageEndpoint(endpoint string) error {
	u, err := outbound.CheckURL(strings.TrimSpace(endpoint), outbound.Policy{AllowPrivate: true})
	if err != nil {
		return fmt.Errorf("%w: endpoint must be an http/https service root URL", api.ErrInvalidValue)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: endpoint must be a service root without path, query or fragment", api.ErrInvalidValue)
	}
	return nil
}

func trimTrailingSlash(value string) string {
	return strings.TrimRight(value, "/")
}
