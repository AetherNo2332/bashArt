package common

import (
	"crypto"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
)

// ParseRSAPrivateKey accepts PEM or raw base64 DER in PKCS#1 or PKCS#8 form.
func ParseRSAPrivateKey(value string) (*rsa.PrivateKey, error) {
	der, ok := decodePEMOrBase64(value)
	if !ok {
		return nil, errors.New("RSA private key is not valid PEM or base64 DER")
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("RSA private key must be PKCS#1 or PKCS#8")
}

// ParseRSAPublicKey accepts PEM or raw base64 DER in PKIX, PKCS#1 or X.509
// certificate form.
func ParseRSAPublicKey(value string) (*rsa.PublicKey, error) {
	der, ok := decodePEMOrBase64(value)
	if !ok {
		return nil, errors.New("RSA public key is not valid PEM or base64 DER")
	}
	if key, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return key, nil
	}
	if cert, err := x509.ParseCertificate(der); err == nil {
		if rsaKey, ok := cert.PublicKey.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	return nil, errors.New("RSA public key format is invalid")
}

func decodePEMOrBase64(value string) ([]byte, bool) {
	normalized := strings.TrimSpace(value)
	if block, _ := pem.Decode([]byte(normalized)); block != nil {
		return block.Bytes, true
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(normalized), ""))
	if err != nil || len(decoded) == 0 {
		return nil, false
	}
	return decoded, true
}

// RSASHA256Sign signs content with RSA PKCS#1 v1.5 + SHA-256 and returns base64.
func RSASHA256Sign(privateKey *rsa.PrivateKey, content []byte) (string, error) {
	digest := sha256.Sum256(content)
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

// RSASHA256Verify verifies a base64 RSA2 signature over content.
func RSASHA256Verify(publicKey *rsa.PublicKey, content []byte, signature string) error {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil || len(decoded) == 0 {
		return errors.New("signature is not valid base64")
	}
	digest := sha256.Sum256(content)
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], decoded); err != nil {
		return errors.New("RSA2 signature verification failed")
	}
	return nil
}

// MD5Hex returns the lowercase hex MD5 digest of value.
func MD5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeEquals compares two non-empty signatures of equal length in
// constant time.
func ConstantTimeEquals(actual, expected string) bool {
	if actual == "" || expected == "" || len(actual) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1
}

// RandomHex returns size random bytes encoded as lowercase hex.
func RandomHex(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}
