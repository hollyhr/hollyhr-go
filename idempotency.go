package hollyhr

import (
	"crypto/rand"
	"fmt"
	"strings"
)

// MaxIdempotencyPrefixLength caps the caller prefix so "<prefix>_<uuid>" always
// fits within HollyHR's 255-character Idempotency-Key limit.
const MaxIdempotencyPrefixLength = 218

func sanitizeIdempotencyPrefix(prefix string) string {
	var b strings.Builder
	for i := 0; i < len(prefix) && b.Len() < MaxIdempotencyPrefixLength; i++ {
		ch := prefix[i]
		if ch >= 0x21 && ch <= 0x7e {
			b.WriteByte(ch)
		}
	}
	if b.Len() == 0 {
		return "idem"
	}
	return b.String()
}

// NewIdempotencyKey returns a unique Idempotency-Key value (8-255 printable
// ASCII characters) with the given prefix. Non-printable/whitespace characters
// are stripped and prefixes longer than 218 bytes are truncated so the result
// is always accepted by the API.
func NewIdempotencyKey(prefix string) string {
	clean := sanitizeIdempotencyPrefix(prefix)

	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("hollyhr: crypto/rand failed: %v", err))
	}
	// RFC 4122 version 4 UUID bits.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80

	return fmt.Sprintf(
		"%s_%08x-%04x-%04x-%04x-%012x",
		clean,
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16],
	)
}
