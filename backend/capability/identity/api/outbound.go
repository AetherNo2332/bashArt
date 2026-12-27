// axis: identity.api.outbound | root: OutboundRequest

package api

// OutboundRequest is the transport-neutral egress request the capability hands to
// the injected client: method, absolute URL, a flat header set and a bounded body.
// The wire type belongs to the SSRF-hardened client; identity only names this
// value, so no subpackage grows a transport of its own and net/http never reaches
// identity's internal/ packages or their tests.
// seam: identity/outbound / egress 出站端口形状，不出 wire
type OutboundRequest struct {
	Method string
	URL    string
	Header map[string]string
	Body   []byte
}
