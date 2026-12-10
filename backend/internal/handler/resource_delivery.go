package handler

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/assets"

	"github.com/gin-gonic/gin"
)

func resourceAccessOptions(c *gin.Context) assets.AccessOptions {
	purpose := assets.AccessPurpose(strings.TrimSpace(c.Query("purpose")))
	if purpose == "" && c.Query("download") == "1" {
		purpose = assets.PurposeDownload
	}
	variant := assets.ResourceVariant(strings.TrimSpace(c.Query("variant")))
	return assets.AccessOptions{
		Purpose:      purpose,
		Variant:      variant,
		DescribeOnly: c.Query("access") == "1",
		Session:      sessionCookie(c),
	}
}

func sameSiteResourceRequest(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	raw := r.Referer()
	if raw == "" {
		return true
	}
	referer, err := url.Parse(raw)
	return err == nil && (referer.Scheme == "http" || referer.Scheme == "https") &&
		referer.User == nil && strings.EqualFold(referer.Host, r.Host)
}

func authorizeResourceFileLink(c *gin.Context, svc ResourceLinkPort, options *assets.AccessOptions) error {
	if !sameSiteResourceRequest(c.Request) {
		return kernel.Forbidden("禁止跨站读取资源")
	}
	expires, signature := c.Query("expires"), c.Query("signature")
	if expires == "" && signature == "" {
		return nil
	}
	if arkPortMissing(svc) {
		return step13Unavailable()
	}
	if err := svc.VerifySessionResourceAccess(c.Param("id"), expires, signature, *options); err != nil {
		return err
	}
	seconds, err := strconv.ParseInt(expires, 10, 64)
	if err != nil {
		return kernel.Forbidden("资源访问链接无效")
	}
	options.ExpiresAt = time.Unix(seconds, 0)
	return nil
}

// serveResourceDelivery is the only HTTP byte/redirect executor. Authorization and
// delivery selection happen in the domain; this function only applies the already-resolved
// contract to an HTTP response.
func serveResourceDelivery(c *gin.Context, delivery *assets.ResourceDelivery, cacheControl string, disposition string) {
	if delivery == nil || delivery.Access == nil {
		fail(c, http.StatusServiceUnavailable, fmt.Errorf("资源分发结果无效"))
		return
	}
	access := delivery.Access
	if access.URL == "" && delivery.Stream == nil {
		fail(c, http.StatusServiceUnavailable, fmt.Errorf("资源分发结果无效"))
		return
	}
	if c.Query("access") == "1" {
		c.Header("Cache-Control", "private, no-store")
		c.Header("Referrer-Policy", "no-referrer")
		ok(c, gin.H{"access": access})
		return
	}
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Accept-Ranges", "bytes")
	if access.Delivery == assets.DeliveryCDN || access.Delivery == assets.DeliveryOrigin {
		c.Header("Cache-Control", "private, no-store")
		// Do not let Gin generate its default HTML redirect body. A media request
		// should transfer only the redirect metadata; the actual bytes must be
		// fetched from the CDN/origin selected by the access contract.
		c.Header("Location", access.URL)
		c.Status(http.StatusTemporaryRedirect)
		return
	}
	stream := delivery.Stream
	if stream == nil || stream.Body == nil {
		fail(c, http.StatusServiceUnavailable, fmt.Errorf("资源流不可用"))
		return
	}
	defer stream.Body.Close()
	if cacheControl != "" {
		c.Header("Cache-Control", cacheControl)
	}
	if disposition != "" {
		c.Header("Content-Disposition", disposition)
	}
	resource := stream.Resource
	if !assets.InlineMediaType(resource.MimeType) {
		if dispositionType, _, _ := mime.ParseMediaType(disposition); dispositionType != "attachment" {
			c.Header("Content-Disposition", "attachment")
		}
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	mimeType := resource.MimeType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if stream.ContentRange != "" {
		c.Header("Content-Range", stream.ContentRange)
	}
	if stream.AcceptRanges != "" {
		c.Header("Accept-Ranges", stream.AcceptRanges)
	}
	if seeker, ok := stream.Body.(io.ReadSeeker); ok {
		c.Header("Content-Type", mimeType)
		http.ServeContent(c.Writer, c.Request, resource.ID, resource.UpdatedAt, seeker)
		return
	}
	c.DataFromReader(stream.StatusCode, stream.ContentLength, mimeType, stream.Body, nil)
}
