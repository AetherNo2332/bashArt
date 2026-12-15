// Package internal: OIDC ID-token verification. A provider row with an issuer
// and a JWKS URL is verified locally against the provider's published keys:
// signature, iss, aud, nonce and exp. No token field is trusted before the
// signature verifies, and the whole check is standard-library crypto only.
package internal

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
)

// IDTokenClaims is the verified content of an OIDC id_token. Subject is already
// normalized by NormalizeSubject to the issuer-scoped, PostgreSQL-safe form
// issuer + 0x1f + base64url(sub); nothing outside this package ever sees the
// raw sub.
type IDTokenClaims struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	Username      string
	AvatarURL     string
	Nonce         string
	ExpiresAt     time.Time
}

// IsOIDC reports whether a provider row is configured for verified OIDC ID
// tokens. A row with both new fields unset stays on the plain OAuth2 userinfo
// path (Linux.do); setting either one opts into OIDC mode, and
// ValidateProvider requires both.
func IsOIDC(provider api.Provider) bool {
	return strings.TrimSpace(provider.Issuer) != "" || strings.TrimSpace(provider.JWKSURL) != ""
}

// subjectSeparator separates the issuer from the encoded subject in the stored
// identity key. It is the ASCII unit separator (0x1f): valid UTF-8 text in both
// SQLite and PostgreSQL TEXT, unlike the old NUL-separated form (PostgreSQL
// rejects 0x00 in text with SQLSTATE 22021), and it cannot appear in a
// validated issuer URL because ValidateProvider rejects URLs carrying control
// characters (net/url refuses them).
const subjectSeparator = "\x1f"

// NormalizeSubject is the single canonical identity key of a federated subject:
//
//	issuer + 0x1f + base64url(sub)
//
// It is injective: the issuer is an absolute URL without control characters
// (so it contains no 0x1f) and the raw base64url alphabet contains neither
// 0x1f nor NUL, so two (issuer, sub) pairs produce the same key only when both
// parts are equal. The result never contains a NUL byte and is therefore
// storable in PostgreSQL TEXT as well as SQLite; it also keeps issuers
// isolated (the same sub from two issuers yields two distinct keys).
func NormalizeSubject(issuer, subject string) (string, error) {
	issuer = strings.TrimSpace(issuer)
	subject = strings.TrimSpace(subject)
	if issuer == "" {
		return "", fmt.Errorf("%w: issuer is required to normalize a subject", api.ErrInvalid)
	}
	if subject == "" || subject == "0" {
		return "", fmt.Errorf("%w: subject is empty", api.ErrDenied)
	}
	for i := 0; i < len(issuer); i++ {
		if issuer[i] < 0x20 || issuer[i] == 0x7f {
			return "", fmt.Errorf("%w: issuer contains control characters", api.ErrInvalid)
		}
	}
	return issuer + subjectSeparator + base64.RawURLEncoding.EncodeToString([]byte(subject)), nil
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type jwksDocument struct {
	Keys []jwk `json:"keys"`
}

// VerifyIDToken verifies a compact JWS id_token against the provider's JWKS and
// returns its claims only when signature, iss, aud, nonce and exp all hold.
// expectedNonce comes from the one-shot state row and must be non-empty.
func VerifyIDToken(ctx context.Context, fetch Fetcher, provider api.Provider, rawToken, expectedNonce string, now time.Time) (IDTokenClaims, error) {
	if fetch == nil {
		return IDTokenClaims{}, fmt.Errorf("%w: no HTTP egress for JWKS", api.ErrUnavailable)
	}
	if strings.TrimSpace(provider.JWKSURL) == "" || strings.TrimSpace(provider.Issuer) == "" {
		return IDTokenClaims{}, fmt.Errorf("%w: provider is not configured for OIDC", api.ErrDenied)
	}
	if strings.TrimSpace(expectedNonce) == "" {
		return IDTokenClaims{}, fmt.Errorf("%w: state row carries no nonce", api.ErrDenied)
	}
	if len(rawToken) > MaxResponseBytes {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token is too large", api.ErrDenied)
	}
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token is not a compact JWS", api.ErrDenied)
	}
	headerBytes, err := decodeJWTSegment(parts[0])
	if err != nil {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token header is not base64url", api.ErrDenied)
	}
	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token header is not JSON", api.ErrDenied)
	}
	if !allowedJWTAlg(header.Alg) {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token alg %q is not allowed", api.ErrDenied, header.Alg)
	}
	if header.Typ != "" && !strings.EqualFold(header.Typ, "JWT") {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token typ %q is not JWT", api.ErrDenied, header.Typ)
	}
	signature, err := decodeJWTSegment(parts[2])
	if err != nil {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token signature is not base64url", api.ErrDenied)
	}
	keys, err := fetchJWKS(ctx, fetch, provider)
	if err != nil {
		return IDTokenClaims{}, err
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	if err := verifySignature(keys, header, signingInput, signature); err != nil {
		return IDTokenClaims{}, err
	}

	payload, err := decodeJWTSegment(parts[1])
	if err != nil {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token payload is not base64url", api.ErrDenied)
	}
	var wire struct {
		Iss               string          `json:"iss"`
		Sub               string          `json:"sub"`
		Aud               json.RawMessage `json:"aud"`
		Exp               int64           `json:"exp"`
		Nbf               int64           `json:"nbf"`
		Iat               int64           `json:"iat"`
		Nonce             string          `json:"nonce"`
		Email             string          `json:"email"`
		EmailVerified     bool            `json:"email_verified"`
		PreferredUsername string          `json:"preferred_username"`
		Name              string          `json:"name"`
		Picture           string          `json:"picture"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token payload is not JSON", api.ErrDenied)
	}
	if wire.Iss != provider.Issuer {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token issuer does not match the provider", api.ErrDenied)
	}
	audiences, err := parseAudience(wire.Aud)
	if err != nil {
		return IDTokenClaims{}, err
	}
	if !containsString(audiences, provider.ClientID) {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token audience does not include the client id", api.ErrDenied)
	}
	if subtle.ConstantTimeCompare([]byte(wire.Nonce), []byte(expectedNonce)) != 1 {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token nonce does not match the state", api.ErrDenied)
	}
	if wire.Exp == 0 {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token carries no exp", api.ErrDenied)
	}
	if !now.Before(time.Unix(wire.Exp, 0)) {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token expired", api.ErrDenied)
	}
	if wire.Nbf != 0 && now.Before(time.Unix(wire.Nbf, 0)) {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token not valid yet", api.ErrDenied)
	}
	subject := strings.TrimSpace(wire.Sub)
	if subject == "" || subject == "0" {
		return IDTokenClaims{}, fmt.Errorf("%w: id_token has no subject", api.ErrDenied)
	}
	normalizedSubject, err := NormalizeSubject(wire.Iss, subject)
	if err != nil {
		return IDTokenClaims{}, err
	}
	username := strings.TrimSpace(wire.PreferredUsername)
	if username == "" {
		username = strings.TrimSpace(wire.Name)
	}
	return IDTokenClaims{
		Issuer:        wire.Iss,
		Subject:       normalizedSubject,
		Email:         strings.ToLower(strings.TrimSpace(wire.Email)),
		EmailVerified: wire.EmailVerified,
		Username:      username,
		AvatarURL:     strings.TrimSpace(wire.Picture),
		Nonce:         wire.Nonce,
		ExpiresAt:     time.Unix(wire.Exp, 0).UTC(),
	}, nil
}

func fetchJWKS(ctx context.Context, fetch Fetcher, provider api.Provider) ([]jwk, error) {
	request := api.OutboundRequest{
		Method: "GET",
		URL:    provider.JWKSURL,
		Header: map[string]string{"Accept": "application/json"},
	}
	response, err := fetch(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("%w: JWKS request failed", api.ErrUnavailable)
	}
	if err := checkResponse(response); err != nil {
		return nil, err
	}
	var document jwksDocument
	if err := json.Unmarshal(response.Body, &document); err != nil {
		return nil, fmt.Errorf("%w: JWKS answer is not JSON", api.ErrUnavailable)
	}
	if len(document.Keys) == 0 {
		return nil, fmt.Errorf("%w: JWKS answer has no keys", api.ErrUnavailable)
	}
	return document.Keys, nil
}

func verifySignature(keys []jwk, header jwtHeader, signingInput, signature []byte) error {
	candidates := 0
	for _, key := range keys {
		if key.Use != "" && key.Use != "sig" {
			continue
		}
		if key.Alg != "" && key.Alg != header.Alg {
			continue
		}
		if header.Kid != "" && key.Kid != header.Kid {
			continue
		}
		candidates++
		publicKey, hashID, err := jwkPublicKey(key, header.Alg)
		if err != nil {
			continue
		}
		if verifyOne(publicKey, hashID, header.Alg, signingInput, signature) {
			return nil
		}
	}
	if candidates == 0 {
		return fmt.Errorf("%w: no JWKS key matches the id_token kid/alg", api.ErrDenied)
	}
	return fmt.Errorf("%w: id_token signature is invalid", api.ErrDenied)
}

func jwkPublicKey(key jwk, alg string) (crypto.PublicKey, crypto.Hash, error) {
	switch alg {
	case "RS256", "RS384", "RS512", "PS256", "PS384", "PS512":
		if key.Kty != "RSA" {
			return nil, 0, errors.New("not an RSA key")
		}
		modulus, err := decodeJWTSegment(key.N)
		if err != nil || len(modulus) == 0 {
			return nil, 0, errors.New("bad RSA modulus")
		}
		exponentBytes, err := decodeJWTSegment(key.E)
		if err != nil || len(exponentBytes) == 0 || len(exponentBytes) > 4 {
			return nil, 0, errors.New("bad RSA exponent")
		}
		exponent := 0
		for _, b := range exponentBytes {
			exponent = exponent<<8 | int(b)
		}
		if exponent < 3 {
			return nil, 0, errors.New("bad RSA exponent")
		}
		n := new(big.Int).SetBytes(modulus)
		if n.BitLen() < 2048 {
			return nil, 0, errors.New("RSA key below 2048 bits")
		}
		pub := &rsa.PublicKey{N: n, E: exponent}
		return pub, hashForAlg(alg), nil
	case "ES256", "ES384", "ES512":
		if key.Kty != "EC" {
			return nil, 0, errors.New("not an EC key")
		}
		curve, size := curveForAlg(alg)
		if curve == nil || key.Crv != curveName(size) {
			return nil, 0, errors.New("curve mismatch")
		}
		xBytes, err := decodeJWTSegment(key.X)
		if err != nil || len(xBytes) == 0 || len(xBytes) > size {
			return nil, 0, errors.New("bad EC x")
		}
		yBytes, err := decodeJWTSegment(key.Y)
		if err != nil || len(yBytes) == 0 || len(yBytes) > size {
			return nil, 0, errors.New("bad EC y")
		}
		x := new(big.Int).SetBytes(xBytes)
		y := new(big.Int).SetBytes(yBytes)
		if !curve.IsOnCurve(x, y) {
			return nil, 0, errors.New("EC point not on curve")
		}
		return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, hashForAlg(alg), nil
	default:
		return nil, 0, errors.New("unsupported alg")
	}
}

func verifyOne(publicKey crypto.PublicKey, hashID crypto.Hash, alg string, signingInput, signature []byte) bool {
	hasher := hashID.New()
	hasher.Write(signingInput)
	digest := hasher.Sum(nil)
	switch key := publicKey.(type) {
	case *rsa.PublicKey:
		switch {
		case strings.HasPrefix(alg, "RS"):
			return rsa.VerifyPKCS1v15(key, hashID, digest, signature) == nil
		case strings.HasPrefix(alg, "PS"):
			return rsa.VerifyPSS(key, hashID, digest, signature,
				&rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: hashID}) == nil
		}
	case *ecdsa.PublicKey:
		size := (key.Curve.Params().BitSize + 7) / 8
		if len(signature) != 2*size {
			return false
		}
		r := new(big.Int).SetBytes(signature[:size])
		s := new(big.Int).SetBytes(signature[size:])
		return ecdsa.Verify(key, digest, r, s)
	}
	return false
}

func hashForAlg(alg string) crypto.Hash {
	switch alg {
	case "RS256", "PS256", "ES256":
		return crypto.SHA256
	case "RS384", "PS384", "ES384":
		return crypto.SHA384
	default:
		return crypto.SHA512
	}
}

func curveForAlg(alg string) (elliptic.Curve, int) {
	switch alg {
	case "ES256":
		return elliptic.P256(), 32
	case "ES384":
		return elliptic.P384(), 48
	case "ES512":
		return elliptic.P521(), 66
	}
	return nil, 0
}

func curveName(size int) string {
	switch size {
	case 32:
		return "P-256"
	case 48:
		return "P-384"
	case 66:
		return "P-521"
	}
	return ""
}

func allowedJWTAlg(alg string) bool {
	switch alg {
	case "RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512":
		return true
	}
	return false
}

func decodeJWTSegment(segment string) ([]byte, error) {
	if segment == "" {
		return nil, errors.New("empty segment")
	}
	if strings.ContainsAny(segment, "+/") {
		return nil, errors.New("non-url segment")
	}
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(segment, "="))
}

func parseAudience(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: id_token carries no audience", api.ErrDenied)
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if single == "" {
			return nil, fmt.Errorf("%w: id_token audience is empty", api.ErrDenied)
		}
		return []string{single}, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		return nil, fmt.Errorf("%w: id_token audience is malformed", api.ErrDenied)
	}
	return list, nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
