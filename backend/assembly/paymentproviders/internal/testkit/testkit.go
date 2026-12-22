// Package testkit provides deterministic clocks, RSA test keys and in-memory
// HTTP transports for the paymentproviders contract tests.
package testkit

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"bashart/backend/assembly/paymentproviders/common"
)

// Clock returns a fixed clock.
func Clock(at time.Time) func() time.Time {
	return func() time.Time { return at }
}

// RoundTripFunc adapts a function to http.RoundTripper.
type RoundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper.
func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Response builds an in-memory HTTP response bound to the originating request
// so callers can inspect resp.Request.URL after redirect validation.
func Response(req *http.Request, status int, body []byte, headers http.Header) *http.Response {
	if headers == nil {
		headers = http.Header{}
	}
	return &http.Response{
		StatusCode: status,
		Header:     headers.Clone(),
		Body:       io.NopCloser(strings.NewReader(string(body))),
		Request:    req,
	}
}

// fixedKeyPair is a compile-time constant PEM pair. Constants carry no
// process-global mutable state, satisfying G4 while giving every call the
// same key, so signed requests and their verifying credentials stay paired.
const (
	fixedPrivPEM = `-----BEGIN RSA PRIVATE KEY-----
MIIEpAIBAAKCAQEA0rsMmXJBun7el8FVMez+VaOLz/ftBNzVlQBP67IUW4PM2tAz
lQpSVYrift5/wBppXdevQPNhL+0Kh3vhKpoXItbi9ePFAC64xaj6DBVB2qaFFVge
T/UszVy5b3MeMfaur9tGgWaA775A8g0Au+CKhb/UT6vY5Yph13dGxFVAmLbiOdgj
qvDIH3VMuGlpHjWWvHEBgwHZ9D/Bu0o8xcRDqzzPPvQQ1cJQlJ5GcGTNNSM0NiwG
vmJW/ZrOGxLsFsLqdj8gU7fD+2i0iiZIABbnkFxSHDhJq9oGsRl8vnEHanC29bhB
BvytTsb9YL2HUqJF9WFMDfp3ll9TaYkMflCPMwIDAQABAoIBAANQQqH1DHiIvypG
tXa8AcHJ+QxTmyv85vTZVOhhW/WWbHWyWWVKDMJglTAmgn68S5TYq95LFWeiBAze
U0uOsbdwBpCUPMhEc85T2l6vROJRxPzxbkSWl9ZA03+foUVq2hNU0NZ/DJ74cF/9
+Vl67eKtggKgsp/lXaV8MCYtKv9btYOoCD+OOpnmMcbbz89l/Y8dthqsfhgSDBRx
CsKxjltgvSPic6suYs57k3IQhU5kpSSkR/sr2mRPSHNd9c/fHH4uXSgS3V1sOMOf
tR+VluvV0OtDWLVID+lAgQGe2TsKtTbbimRcf5zkwaVhnHpS42vPctc3ietgM99/
brxWlz0CgYEA47TRPiMapzTGZUEzB98R7SKjCu35/myaP+axhWy2D5+PzJKgF3oY
Dx8caSqmovQc1dF5ljK1qSgEATawRMR5Hnq1mskcXD3ZR4oJqCv8Ejdg+sx4hnhM
LLCbcMlK5YpZ/RPxFA2rV2SDMGg9Zv0nZA1WMbdevSv/wFAKFu7qg4UCgYEA7Oo/
b8GZuQtHBQPMQuMGHFiGvDszoz8SZ0CBkAnapJkBOKythHEj3KHBen1GFagCIvLw
JGptUMJqw8mT683GCsLO3zzYaInd4YyaJAqUrvwjBo3pwM8/jOmolkxhqqjUdS08
PsKxG+9j1mBm0ngrE+oQKHUR8ZYwj5Jm7arkeVcCgYEAwTuNoZxqnuBDSGPm6VQc
w070a27+CjGhSH79wMs7SNDQV/tJzgJ3bkWpd3mRRZHA8pY8BwDrdiwWEe2V8hWE
7x+VA1CNN53oyDPU9Bi3ZcIHE233Da4Cfp40mqbHXzlkGkcU+z6KW7RZO/gJu18z
UU2cCr6gsAopk8qYdVO0QX0CgYBB1+CFiMLWYMH+LM4KENpT6m6XxcRWLGNK+uyH
QZXYhQWH4MXgtykGWpZRGpvtzOG7INWI6WM0PLQ7cbyAnpHZz8Z62Ig0lYxq8Q6t
0Zr8/uolGi/K/E5nNVE7ZEMIkR9q6YWC080xPFj87ZHmEKu4Pyb6d37jK6CXZlLg
3svcxQKBgQDI7YBY0nMcNT4sFHbL+/QJHVf2KyCzWs7wHdmIHVam7NdeDC8YwqyD
WiUQukSX7asieu6phuF/phaghP+j3QUHG9K2aDZV1A3wdHwI0fNPE9USxzvKaMOS
3OfEIt7X30xjVcB97lVkDXOUXHZo9oJlApX8OMf1CoyMaLFI5EX8zw==
-----END RSA PRIVATE KEY-----
`
	fixedPubPEM = `-----BEGIN PUBLIC KEY-----
MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA0rsMmXJBun7el8FVMez+
VaOLz/ftBNzVlQBP67IUW4PM2tAzlQpSVYrift5/wBppXdevQPNhL+0Kh3vhKpoX
Itbi9ePFAC64xaj6DBVB2qaFFVgeT/UszVy5b3MeMfaur9tGgWaA775A8g0Au+CK
hb/UT6vY5Yph13dGxFVAmLbiOdgjqvDIH3VMuGlpHjWWvHEBgwHZ9D/Bu0o8xcRD
qzzPPvQQ1cJQlJ5GcGTNNSM0NiwGvmJW/ZrOGxLsFsLqdj8gU7fD+2i0iiZIABbn
kFxSHDhJq9oGsRl8vnEHanC29bhBBvytTsb9YL2HUqJF9WFMDfp3ll9TaYkMflCP
MwIDAQAB
-----END PUBLIC KEY-----
`
	otherPrivPEM = `-----BEGIN RSA PRIVATE KEY-----
MIIEpAIBAAKCAQEA1qNQwgqTImlg40/fQYN3bL6iSVJQ5tCfHMDGyaEV7Bhj1zWw
4vTlv2Nb8pazdfmq3enyPRNSPEy/LrB+Xit9LSmLztjls6WcCd42QwthMywmYBfc
YvN15UORQor+FwIrEx3V36d1zaTkIW4TWA5k7QbqC8IWR/5C2vbDOl7dQZbme5N5
rN0z7vjWx6SfCkE8qQ1ii5iltrf+fPqCIRP5C1CKdx1WQKzJvsrKCUzw3GnZ4Sz1
eQOrm9byeAuemmXn7T5xwjNfRZfJH8rWSPc+npy9DOfXzi2olPiww8bk2sXawd39
fRrEObfkHdTX8F1BvaQBPxUDC3GUtHVtldToeQIDAQABAoIBAAH+mISFFqLuOcFC
/78bGqP/DYEC68+JRsE8pVxAS/TasSrRy+gAAJaLtNIHRnmlLUpMnzykDlKTH/+u
Ei6L1ujxhuQQLepCcrXAw95Rn8Ca+2xPLHQa8RCFVTc6FWxfT8kosNEYPEcB7kDF
Rha+Y3+0Xb5oOk7G9RYVzvCe6w1t9i/t1txYPAKZBRqLDyksnwZF+UzGkR7msGJk
0hvUUyxZO7As82HepUaPYpseFygqlimuGXGNF2K0fcPiGgBbXagZF6uzZSSEnBfr
SBDUFF0Up0+tHU+7Yl22woXZmPjbYD/oCfHpWSKlpsgwPNiiGczEni8xfC5VLNw/
ogrGyuUCgYEA9TkwwRUZVaoeoRzsv3mQkvxg5u0M6oZ4+nSfroKnvsSl1Z4eDoHc
rGE8Za+DBtqB4XIlXlPzxzteSij91UPL7WJl2SIXZBhvEEpBpS0ZwEkrLrK9zgCc
paY7OS0fScFG57hedWppazJfcCFGqkl1PbkfZd7jo4wWRE1ALe3f+/sCgYEA4BII
bogr9/tGydFSsM6TJ2gn1AAgKYv3A5PUGYu+ngn2xsBZAMeg+SC/FYgn9atrZ7ek
VUuCrWUlpgyxWwLLk1ve/7NrEyxsJKUJaIzhncsjNEGas0Xq7XPxEnIIXR2NngFj
2aTa8Z8vf2dRobnYR8A+bTci7GUlAZ4RZVEC7xsCgYEAg/6Aq617sYycaAR1uqro
kvWeAy7doO849zcHLJvPRvP6f31YmF52NaMxK1rJoErFVmBmlNuDgF4IZsqhtsWD
Ywdv4uxiwtIUFiSiKRKZpdK8l6pGWDgkGVXc0u3ixYRvchLfZTwd+kFm9agzrT1V
CiA3MlJDHakt4x3hydcclTkCgYB988UHlMXabEXbVi28MzJmmVaiBbwOfp3IRgWY
ooPwxDsSd7bQCGcFAxJGYTXNE6GZOJJIW9zF6TBjiYj8VrLmT2MnqswKiBL1+ksy
mNaN400Tp7j1At1OwriFHNJ0vRMI+VEOW2uzHD8Px50MYrIfiwHMVIzuAuDtatPu
dr5GdwKBgQC44S6y/GzdbzCWxKH4E0c8Ap3qCKvlS/RLU2FqsG2EqhjL0zaipbdD
cro0YCSsjj1vvn/3V4LmbtNNozFjdqx24qSsK1ZkzgpMNIlsmPXS1vmP2mWT+UYV
fPl9xlaBi4evFrBdt/TwPpLmND62dObf2NlSH24r5PN2hgmHYjDUvg==
-----END RSA PRIVATE KEY-----
`
	otherPubPEM = `-----BEGIN PUBLIC KEY-----
MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA1qNQwgqTImlg40/fQYN3
bL6iSVJQ5tCfHMDGyaEV7Bhj1zWw4vTlv2Nb8pazdfmq3enyPRNSPEy/LrB+Xit9
LSmLztjls6WcCd42QwthMywmYBfcYvN15UORQor+FwIrEx3V36d1zaTkIW4TWA5k
7QbqC8IWR/5C2vbDOl7dQZbme5N5rN0z7vjWx6SfCkE8qQ1ii5iltrf+fPqCIRP5
C1CKdx1WQKzJvsrKCUzw3GnZ4Sz1eQOrm9byeAuemmXn7T5xwjNfRZfJH8rWSPc+
npy9DOfXzi2olPiww8bk2sXawd39fRrEObfkHdTX8F1BvaQBPxUDC3GUtHVtldTo
eQIDAQAB
-----END PUBLIC KEY-----
`
)

// Keys returns the shared deterministic RSA key pair (parsed private key,
// private PEM, public PEM).
func Keys(t *testing.T) (*rsa.PrivateKey, string, string) {
	t.Helper()
	key, err := common.ParseRSAPrivateKey(fixedPrivPEM)
	if err != nil {
		t.Fatalf("parse fixed RSA test key: %v", err)
	}
	return key, fixedPrivPEM, fixedPubPEM
}

// OtherKeys returns a second, distinct RSA key pair for negative signature tests.
func OtherKeys(t *testing.T) (string, string) {
	t.Helper()
	return otherPrivPEM, otherPubPEM
}

// Base64DER returns the base64 DER encoding of a PEM block.
func Base64DER(pemValue string) string {
	block, _ := pem.Decode([]byte(pemValue))
	if block == nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(block.Bytes)
}
