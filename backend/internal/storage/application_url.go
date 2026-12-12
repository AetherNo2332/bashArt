package storage

import "net/url"

// SignedApplicationURL attaches an application credential to an already built
// route. The caller owns authorization, signing material and route semantics.
func SignedApplicationURL(target url.URL, credential string) string {
	query := target.Query()
	query.Set("signature", credential)
	target.RawQuery = query.Encode()
	return target.String()
}
