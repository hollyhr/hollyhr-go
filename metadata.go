// Package hollyhr provides the official Go SDK for the HollyHR REST API v1.
package hollyhr

import (
	"net/http"
	"strings"
)

// RateLimit holds rate-limit headers returned by the HollyHR REST API.
type RateLimit struct {
	Limit      string
	Remaining  string
	Reset      string
	RetryAfter string
}

// ResponseMetadata holds write-safe validator, correlation, rate-limit, and
// idempotency-replay metadata extracted from an HTTP response.
type ResponseMetadata struct {
	RequestID string
	ETag      string
	RateLimit *RateLimit
	Replayed  bool
}

// ExtractWriteETag returns a write-safe resource validator from response
// headers. It prefers HollyHR-Resource-ETag, falls back to a strong ETag, and
// never returns a weak (W/) cache-only ETag.
func ExtractWriteETag(h http.Header) string {
	if h == nil {
		return ""
	}
	if providerResistant := strings.TrimSpace(h.Get("HollyHR-Resource-ETag")); providerResistant != "" && !strings.HasPrefix(providerResistant, "W/") {
		return providerResistant
	}
	if standard := strings.TrimSpace(h.Get("ETag")); standard != "" && !strings.HasPrefix(standard, "W/") {
		return standard
	}
	return ""
}

// ExtractRateLimit parses HollyHR rate-limit headers, returning nil if none are present.
func ExtractRateLimit(h http.Header) *RateLimit {
	if h == nil {
		return nil
	}
	rl := &RateLimit{
		Limit:      strings.TrimSpace(h.Get("RateLimit-Limit")),
		Remaining:  strings.TrimSpace(h.Get("RateLimit-Remaining")),
		Reset:      strings.TrimSpace(h.Get("RateLimit-Reset")),
		RetryAfter: strings.TrimSpace(h.Get("Retry-After")),
	}
	if rl.Limit == "" && rl.Remaining == "" && rl.Reset == "" && rl.RetryAfter == "" {
		return nil
	}
	return rl
}

// ExtractResponseMetadata extracts request id, write-safe ETag, rate-limit,
// and idempotency-replay metadata from an HTTP response.
func ExtractResponseMetadata(resp *http.Response) ResponseMetadata {
	if resp == nil {
		return ResponseMetadata{}
	}
	h := resp.Header
	reqID := strings.TrimSpace(h.Get("X-Request-Id"))
	if reqID == "" {
		reqID = strings.TrimSpace(h.Get("X-Correlation-Id"))
	}
	replayed := strings.EqualFold(strings.TrimSpace(h.Get("Idempotency-Replayed")), "true")
	return ResponseMetadata{
		RequestID: reqID,
		ETag:      ExtractWriteETag(h),
		RateLimit: ExtractRateLimit(h),
		Replayed:  replayed,
	}
}

// IsNotModified reports whether a conditional GET returned HTTP 304 Not Modified.
func IsNotModified(resp *http.Response, err error) bool {
	if resp != nil && resp.StatusCode == http.StatusNotModified {
		return true
	}
	var apiErr *APIError
	if err != nil {
		if parsed, ok := ParseAPIError(err, resp); ok {
			apiErr = parsed
		}
	}
	return apiErr != nil && apiErr.Status == http.StatusNotModified
}
