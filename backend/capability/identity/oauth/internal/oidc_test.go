package internal

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/outbound"
)

var oidcNow = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func oidcProvider() api.OAuthProvider {
	provider := provider()
	provider.Issuer = "https://idp.example.com"
	provider.JWKSURL = "https://idp.example.com/.well-known/jwks.json"
	return provider
}

func b64(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

type rsaSigningKey struct {
	kid string
	key *rsa.PrivateKey
}

func newRSASigningKey(t *testing.T, kid string) *rsaSigningKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return &rsaSigningKey{kid: kid, key: key}
}

func (k *rsaSigningKey) jwk() map[string]any {
	pub := k.key.PublicKey
	return map[string]any{
		"kty": "RSA", "kid": k.kid, "use": "sig", "alg": "RS256",
		"n": b64(pub.N.Bytes()),
		"e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func rsaJWKS(t *testing.T, keys ...*rsaSigningKey) []byte {
	t.Helper()
	document := map[string]any{"keys": []any{}}
	list := document["keys"].([]any)
	for _, key := range keys {
		list = append(list, key.jwk())
	}
	document["keys"] = list
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal jwks: %v", err)
	}
	return raw
}

func (k *rsaSigningKey) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	return signRS256(t, k.key, k.kid, claims)
}

func signRS256(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signingInput := b64(header) + "." + b64(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return signingInput + "." + b64(signature)
}

func oidcClaims() map[string]any {
	return map[string]any{
		"iss": "https://idp.example.com", "sub": "sub-42", "aud": "client-1",
		"nonce": "nonce-1", "iat": oidcNow.Unix(), "exp": oidcNow.Add(5 * time.Minute).Unix(),
		"email": "Alice@Example.com ", "email_verified": true,
		"preferred_username": "alice", "picture": "https://img.example.com/a.png",
	}
}

func jwksFetcher(body []byte) Fetcher {
	return func(_ context.Context, request api.OutboundRequest) (*outbound.Response, error) {
		if !strings.HasSuffix(request.URL, "/.well-known/jwks.json") {
			return nil, errors.New("unexpected fetch " + request.URL)
		}
		return &outbound.Response{Status: 200, Body: body}, nil
	}
}

func TestVerifyIDToken_AcceptsAValidlySignedToken(t *testing.T) {
	key := newRSASigningKey(t, "k1")
	claims, err := VerifyIDToken(context.Background(), jwksFetcher(rsaJWKS(t, key)), oidcProvider(),
		key.sign(t, oidcClaims()), "nonce-1", oidcNow)
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if want := "https://idp.example.com\x1f" + b64([]byte("sub-42")); claims.Subject != want {
		t.Fatalf("subject = %q, want issuer-scoped %q", claims.Subject, want)
	}
	if claims.Email != "alice@example.com" || !claims.EmailVerified {
		t.Fatalf("email claims = %q verified=%v", claims.Email, claims.EmailVerified)
	}
	if claims.Username != "alice" || claims.AvatarURL != "https://img.example.com/a.png" {
		t.Fatalf("profile claims = %+v", claims)
	}
	if claims.Nonce != "nonce-1" || claims.Issuer != "https://idp.example.com" {
		t.Fatalf("nonce/issuer claims = %+v", claims)
	}
	if !claims.ExpiresAt.Equal(oidcNow.Add(5 * time.Minute)) {
		t.Fatalf("exp = %s", claims.ExpiresAt)
	}
}

func TestVerifyIDToken_RejectsEveryTamperedClaimOrSignature(t *testing.T) {
	key := newRSASigningKey(t, "k1")
	other := newRSASigningKey(t, "k1")
	provider := oidcProvider()
	jwks := jwksFetcher(rsaJWKS(t, key))

	tamperSignature := func(token string) string {
		parts := strings.Split(token, ".")
		sig, err := base64.RawURLEncoding.DecodeString(parts[2])
		if err != nil {
			t.Fatalf("decode signature: %v", err)
		}
		sig[0] ^= 0xff
		parts[2] = b64(sig)
		return strings.Join(parts, ".")
	}
	mutate := func(mutator func(map[string]any)) map[string]any {
		claims := oidcClaims()
		mutator(claims)
		return claims
	}

	cases := []struct {
		name   string
		token  string
		nonce  string
		errors bool
	}{
		{"tampered_signature", tamperSignature(key.sign(t, oidcClaims())), "nonce-1", true},
		{"signed_by_another_key", other.sign(t, oidcClaims()), "nonce-1", true},
		{"unknown_kid", signRS256(t, key.key, "k2", oidcClaims()), "nonce-1", true},
		{"wrong_issuer", key.sign(t, mutate(func(c map[string]any) { c["iss"] = "https://evil.example.com" })), "nonce-1", true},
		{"wrong_audience", key.sign(t, mutate(func(c map[string]any) { c["aud"] = "someone-else" })), "nonce-1", true},
		{"wrong_nonce", key.sign(t, mutate(func(c map[string]any) { c["nonce"] = "another-nonce" })), "nonce-1", true},
		{"missing_nonce", key.sign(t, mutate(func(c map[string]any) { delete(c, "nonce") })), "nonce-1", true},
		{"expired", key.sign(t, mutate(func(c map[string]any) { c["exp"] = oidcNow.Add(-time.Second).Unix() })), "nonce-1", true},
		{"missing_exp", key.sign(t, mutate(func(c map[string]any) { delete(c, "exp") })), "nonce-1", true},
		{"not_before_in_future", key.sign(t, mutate(func(c map[string]any) { c["nbf"] = oidcNow.Add(time.Minute).Unix() })), "nonce-1", true},
		{"expected_nonce_empty", key.sign(t, oidcClaims()), "", true},
		{"audience_array_including_client", key.sign(t, mutate(func(c map[string]any) { c["aud"] = []string{"other", "client-1"} })), "nonce-1", false},
		{"missing_email_verified_stays_false", key.sign(t, mutate(func(c map[string]any) { delete(c, "email_verified") })), "nonce-1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims, err := VerifyIDToken(context.Background(), jwks, provider, tc.token, tc.nonce, oidcNow)
			if tc.errors {
				if !errors.Is(err, api.ErrDenied) {
					t.Fatalf("err = %v, want ErrDenied", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want accepted", err)
			}
			if tc.name == "missing_email_verified_stays_false" && claims.EmailVerified {
				t.Fatal("missing email_verified must stay false (no account may be created from it)")
			}
		})
	}
}

func TestVerifyIDToken_RejectsAlgNoneAndMalformedTokens(t *testing.T) {
	key := newRSASigningKey(t, "k1")
	jwks := jwksFetcher(rsaJWKS(t, key))
	header := b64([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := b64([]byte(`{"iss":"https://idp.example.com","sub":"sub-42","aud":"client-1","nonce":"nonce-1","exp":9999999999}`))
	for name, token := range map[string]string{
		"alg_none":     header + "." + payload + ".",
		"two_segments": header + "." + payload,
		"not_base64":   "!!!." + payload + ".c2ln",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := VerifyIDToken(context.Background(), jwks, oidcProvider(), token, "nonce-1", oidcNow); !errors.Is(err, api.ErrDenied) {
				t.Fatalf("err = %v, want ErrDenied", err)
			}
		})
	}
}

// TestVerifyIDToken_AcceptsES256 covers the EC verification branch: P-256 key
// in the JWKS, ES256 signature (raw r||s), same claim rules.
func TestVerifyIDToken_AcceptsES256(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate EC key: %v", err)
	}
	size := 32
	x := make([]byte, size)
	y := make([]byte, size)
	key.X.FillBytes(x)
	key.Y.FillBytes(y)
	jwksRaw, _ := json.Marshal(map[string]any{"keys": []any{map[string]any{
		"kty": "EC", "kid": "ec-1", "use": "sig", "alg": "ES256", "crv": "P-256",
		"x": b64(x), "y": b64(y),
	}}})
	header, _ := json.Marshal(map[string]any{"alg": "ES256", "typ": "JWT", "kid": "ec-1"})
	payload, _ := json.Marshal(oidcClaims())
	signingInput := b64(header) + "." + b64(payload)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatalf("ecdsa sign: %v", err)
	}
	signature := make([]byte, 2*size)
	r.FillBytes(signature[:size])
	s.FillBytes(signature[size:])
	claims, err := VerifyIDToken(context.Background(), jwksFetcher(jwksRaw), oidcProvider(),
		signingInput+"."+b64(signature), "nonce-1", oidcNow)
	if err != nil {
		t.Fatalf("valid ES256 token rejected: %v", err)
	}
	if want := "https://idp.example.com\x1f" + b64([]byte("sub-42")); claims.Subject != want {
		t.Fatalf("subject = %q", claims.Subject)
	}
}

// TestNormalizeSubject_IsInjectivePostgresSafeAndIssuerScoped pins the C1 fix:
// the stored identity key must never contain NUL (PostgreSQL TEXT refuses
// 0x00), must be injective over (issuer, sub), and must keep issuers isolated.
func TestNormalizeSubject_IsInjectivePostgresSafeAndIssuerScoped(t *testing.T) {
	const issuerA = "https://idp.example.com"
	const issuerB = "https://other.example.com"

	keyA, err := NormalizeSubject(issuerA, "sub-42")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if want := issuerA + "\x1f" + b64([]byte("sub-42")); keyA != want {
		t.Fatalf("key = %q, want %q", keyA, want)
	}
	if strings.ContainsRune(keyA, '\x00') {
		t.Fatalf("normalized subject contains NUL: %q", keyA)
	}
	if !strings.HasPrefix(keyA, "https://idp.example.com\x1f") {
		t.Fatalf("issuer prefix missing: %q", keyA)
	}

	// Issuer isolation: the same sub under two issuers is two distinct keys.
	keyB, err := NormalizeSubject(issuerB, "sub-42")
	if err != nil {
		t.Fatalf("normalize issuer B: %v", err)
	}
	if keyA == keyB {
		t.Fatalf("same sub under two issuers collided: %q", keyA)
	}

	// Injective across sub values, including values that contain the separator,
	// dots or NUL: the sub part is base64url, so every distinct raw sub maps to
	// a distinct suffix and the stored key never carries a NUL.
	subs := []string{"sub-42", "sub-43", "sub", "42", "0", "\x1f", "a.b", "sub\x00nul", "sub-42 "}
	seen := map[string]string{}
	for _, sub := range subs {
		if sub == "0" || sub == "sub-42 " {
			// "0" is rejected (provider placeholder) and trailing space is the
			// same trimmed subject as "sub-42".
			if sub == "0" {
				if _, err := NormalizeSubject(issuerA, sub); !errors.Is(err, api.ErrDenied) {
					t.Fatalf("subject %q = %v, want ErrDenied", sub, err)
				}
			}
			continue
		}
		key, err := NormalizeSubject(issuerA, sub)
		if err != nil {
			t.Fatalf("normalize %q: %v", sub, err)
		}
		if strings.ContainsRune(key, '\x00') {
			t.Fatalf("normalized subject %q contains NUL: %q", sub, key)
		}
		if previous, ok := seen[key]; ok {
			t.Fatalf("subs %q and %q collided on %q", previous, sub, key)
		}
		seen[key] = sub
	}
	if key, err := NormalizeSubject(issuerA, "sub\x00nul"); err != nil {
		t.Fatalf("NUL sub should still normalize to a NUL-free key: %v", err)
	} else if strings.ContainsRune(key, '\x00') {
		t.Fatalf("NUL in sub leaked into the stored key: %q", key)
	}

	// Reject empty/placeholder subjects and issuers carrying control characters
	// (which would break the injectivity argument).
	if _, err := NormalizeSubject(issuerA, ""); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("empty subject = %v, want ErrDenied", err)
	}
	if _, err := NormalizeSubject("", "sub-42"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty issuer = %v, want ErrInvalid", err)
	}
	if _, err := NormalizeSubject("https://idp.example.com\x1fevil", "sub-42"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("issuer with 0x1f = %v, want ErrInvalid", err)
	}
	if _, err := NormalizeSubject("https://idp.example.com\x00evil", "sub-42"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("issuer with NUL = %v, want ErrInvalid", err)
	}
}

func TestValidateProvider_OIDCFieldsAreAllOrNothingAndHTTPS(t *testing.T) {
	if err := ValidateProvider(oidcProvider()); err != nil {
		t.Fatalf("valid OIDC provider rejected: %v", err)
	}
	onlyIssuer := provider()
	onlyIssuer.Issuer = "https://idp.example.com"
	if err := ValidateProvider(onlyIssuer); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("issuer without jwks = %v, want ErrInvalid", err)
	}
	onlyJWKS := provider()
	onlyJWKS.JWKSURL = "https://idp.example.com/jwks"
	if err := ValidateProvider(onlyJWKS); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("jwks without issuer = %v, want ErrInvalid", err)
	}
	httpJWKS := oidcProvider()
	httpJWKS.JWKSURL = "http://idp.example.com/jwks"
	if err := ValidateProvider(httpJWKS); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("http jwks = %v, want ErrInvalid", err)
	}
	// OIDC gets its claims from the verified id_token; a missing userinfo URL is
	// allowed there (the plain OAuth2 row still requires it).
	noUserInfo := oidcProvider()
	noUserInfo.UserInfoURL = ""
	if err := ValidateProvider(noUserInfo); err != nil {
		t.Fatalf("OIDC provider without userinfo rejected: %v", err)
	}
	plain := provider()
	plain.UserInfoURL = ""
	if err := ValidateProvider(plain); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("plain OAuth2 provider without userinfo = %v, want ErrInvalid", err)
	}
}

func TestNormalizeProviders_TrimsOIDCFields(t *testing.T) {
	normalized := NormalizeProviders([]api.OAuthProvider{{
		Name: " oidc ", Issuer: " https://idp.example.com ", JWKSURL: " https://idp.example.com/jwks ",
	}})
	if len(normalized) != 1 || normalized[0].Issuer != "https://idp.example.com" || normalized[0].JWKSURL != "https://idp.example.com/jwks" {
		t.Fatalf("normalized = %+v", normalized)
	}
}

func TestAuthorizeURLWithNonce_CarriesTheNonce(t *testing.T) {
	withNonce, err := AuthorizeURLWithNonce(oidcProvider(), "state-1", "challenge-1", "nonce-1")
	if err != nil {
		t.Fatalf("authorize url: %v", err)
	}
	if !strings.Contains(withNonce, "nonce=nonce-1") {
		t.Fatalf("nonce missing from %s", withNonce)
	}
	withoutNonce, err := AuthorizeURL(oidcProvider(), "state-1", "challenge-1")
	if err != nil {
		t.Fatalf("authorize url: %v", err)
	}
	if strings.Contains(withoutNonce, "nonce=") {
		t.Fatalf("old AuthorizeURL unexpectedly added a nonce: %s", withoutNonce)
	}
}
