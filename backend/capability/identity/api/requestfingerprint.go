// axis: identity.api.request-fingerprint | root: RequestFingerprint

package api

// RequestFingerprint is the transport evidence identity records on the audit
// events of one authentication request. IP is the peer address the HTTP surface
// observed (never a caller-supplied forwarding header); UserAgent is the
// request's User-Agent header; SessionRef names the session the event concerns
// when one exists. In-process callers without a transport request pass the zero
// value.
type RequestFingerprint struct {
	IP         string
	UserAgent  string
	SessionRef string
}
