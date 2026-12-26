package hollyhr

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// DefaultWebhookTolerance is the default replay protection window (5 minutes).
const DefaultWebhookTolerance = 5 * time.Minute

// VerifyWebhookParams configures webhook signature verification.
type VerifyWebhookParams struct {
	// Payload is the exact raw HTTP request body bytes before JSON parsing.
	Payload []byte
	// Secret is the endpoint's webhook signing secret (whsec_...).
	Secret string
	// SignatureHeader is the HollyHR-Webhook-Signature request header value.
	SignatureHeader string
	// TimestampHeader is the HollyHR-Webhook-Timestamp request header value (Unix seconds).
	TimestampHeader string
	// Tolerance is the maximum allowed clock skew / age. Zero uses DefaultWebhookTolerance (5m).
	// A negative value always rejects the delivery.
	Tolerance time.Duration
	// Now overrides the current wall clock (primarily for deterministic tests).
	Now time.Time
}

func parseSignatureValues(header string) []string {
	var values []string
	for _, part := range strings.Split(header, ",") {
		cleaned := strings.TrimSpace(part)
		if strings.HasPrefix(cleaned, "v1=") {
			digest := cleaned[3:]
			if digest != "" {
				values = append(values, digest)
			}
		}
	}
	return values
}

func isASCIIDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

// VerifyWebhookSignature validates a HollyHR webhook delivery using
// constant-time HMAC-SHA256 over "<HollyHR-Webhook-Timestamp>.<raw body>".
// During secret rotation, HollyHR-Webhook-Signature carries two comma-separated
// "v1=<hex>" entries; matching either returns true.
func VerifyWebhookSignature(params VerifyWebhookParams) bool {
	if params.Secret == "" || params.Tolerance < 0 {
		return false
	}
	signatures := parseSignatureValues(params.SignatureHeader)
	if len(signatures) == 0 {
		return false
	}
	if !isASCIIDigits(params.TimestampHeader) {
		return false
	}
	ts, err := strconv.ParseInt(params.TimestampHeader, 10, 64)
	if err != nil {
		return false
	}

	tolerance := params.Tolerance
	if tolerance == 0 {
		tolerance = DefaultWebhookTolerance
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now()
	}
	// The delivery must have been sent within the tolerance, either side of now.
	sentAt := time.Unix(ts, 0)
	if sentAt.Before(now.Add(-tolerance)) || sentAt.After(now.Add(tolerance)) {
		return false
	}

	mac := hmac.New(sha256.New, []byte(params.Secret))
	mac.Write([]byte(params.TimestampHeader))
	mac.Write([]byte("."))
	mac.Write(params.Payload)
	expected := []byte(hex.EncodeToString(mac.Sum(nil)))

	for _, candidate := range signatures {
		if hmac.Equal(expected, []byte(candidate)) {
			return true
		}
	}
	return false
}
