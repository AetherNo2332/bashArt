package architecture

import (
	"go/ast"
	"path"
	"strings"
)

func isDeliverySelector(s *scanner, src *source, expr *ast.SelectorExpr) bool {
	owner := path.Dir(src.path)
	imported := mediaImport(src, expr.X)
	name := expr.Sel.Name
	switch imported {
	case s.module + "/internal/storage":
		return owner != "internal/storage" && owner != "internal/assets" && isStorageSigningSymbol(name)
	case s.module + "/internal/assets":
		return owner != "internal/assets" && (name == "ResolveAccess" || name == "DeliveryCDN" || name == "DeliveryOrigin")
	}
	if owner == "internal/storage" {
		return false
	}
	// SDK method names are visible without resolving the receiver type.
	switch name {
	case "Presign", "PresignRequest", "GetPresignedURL", "PresignGetObject", "PresignPutObject",
		"signPublicResource", "signedResourceAccessURL", "sessionResourceAccessURL":
		return true
	}
	return false
}

func isStorageSigningSymbol(name string) bool {
	switch name {
	case "SignCDNURL", "SignedOriginObjectURL", "SignedOriginObjectDisplayURL", "SignedOriginObjectDownloadURL",
		"SignedOSSObjectURL", "SignedAliyunOSSObjectURL", "SignedCOSObjectURL", "SignedQiniuObjectURL",
		"SignedQiniuS3ObjectURL", "SignedS3ObjectURL", "PublicCDNObjectDownloadURL", "OssCDNObjectURL":
		return true
	}
	return false
}

func isLegacySigningAlias(name string) bool {
	switch name {
	case "signedOSSObjectURL", "signedOriginObjectURL", "signedAliyunOSSObjectURL", "signedCOSObjectURL",
		"signedQiniuObjectURL", "signedQiniuS3ObjectURL", "signedS3ObjectURL", "ossCDNObjectURL":
		return true
	}
	return false
}

func signedMediaQueryKey(call *ast.CallExpr) string {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Set" && sel.Sel.Name != "Add") || len(call.Args) != 2 {
		return ""
	}
	key := strings.ToLower(mediaString(call.Args[0]))
	switch key {
	case "signature", "x-amz-signature", "x-oss-signature", "q-signature":
		return key
	}
	return ""
}
