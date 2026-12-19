package hollyhr

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hollyhr/hollyhr-go/generated"
)

// ErrorDetail describes one field-level validation issue returned by the API.
type ErrorDetail struct {
	Field  string `json:"field"`
	Issue  string `json:"issue"`
	Reason string `json:"reason"`
}

// APIError is a structured HollyHR REST API error parsed from the error
// envelope and response headers.
type APIError struct {
	Status        int
	Code          string
	Reason        string
	Message       string
	RequestID     string
	RequiredScope string
	Details       []ErrorDetail
	RateLimit     *RateLimit
	RawBody       string
	Err           error
}

// Error implements the error interface.
func (e *APIError) Error() string {
	var parts []string
	parts = append(parts, fmt.Sprintf("HTTP %d", e.Status))
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	if e.Reason != "" {
		parts = append(parts, fmt.Sprintf("(%s)", e.Reason))
	}
	summary := strings.Join(parts, " ")
	if e.RequestID != "" {
		return fmt.Sprintf("%s: %s [request_id=%s]", summary, e.Message, e.RequestID)
	}
	return fmt.Sprintf("%s: %s", summary, e.Message)
}

// Unwrap returns the underlying generated error for errors.Is / errors.As.
func (e *APIError) Unwrap() error {
	return e.Err
}

type wireErrorEnvelope struct {
	Error *struct {
		Code          string        `json:"code"`
		Reason        string        `json:"reason"`
		Message       string        `json:"message"`
		RequestID     string        `json:"request_id"`
		RequiredScope string        `json:"required_scope"`
		Details       []ErrorDetail `json:"details"`
	} `json:"error"`
}

// ParseAPIError extracts a structured *APIError from a generated client error
// and HTTP response. Returns (nil, false) for transport or non-API errors.
func ParseAPIError(err error, resp *http.Response) (*APIError, bool) {
	if err == nil {
		return nil, false
	}
	var existing *APIError
	if errors.As(err, &existing) {
		return existing, true
	}

	var genErr *generated.GenericOpenAPIError
	hasGenErr := errors.As(err, &genErr)
	// A 2xx response with an error means client-side decoding failed, not an API error response.
	if resp != nil && resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return nil, false
	}
	if !hasGenErr && resp == nil {
		return nil, false
	}

	apiErr := &APIError{Err: err}
	if resp != nil {
		apiErr.Status = resp.StatusCode
		meta := ExtractResponseMetadata(resp)
		apiErr.RequestID = meta.RequestID
		apiErr.RateLimit = meta.RateLimit
	}

	if hasGenErr && len(genErr.Body()) > 0 {
		raw := genErr.Body()
		apiErr.RawBody = string(raw)
		var env wireErrorEnvelope
		if json.Unmarshal(raw, &env) == nil && env.Error != nil {
			apiErr.Code = env.Error.Code
			apiErr.Reason = env.Error.Reason
			apiErr.Message = env.Error.Message
			if env.Error.RequestID != "" {
				apiErr.RequestID = env.Error.RequestID
			}
			apiErr.RequiredScope = env.Error.RequiredScope
			apiErr.Details = env.Error.Details
		}
	}

	if apiErr.Message == "" {
		if apiErr.Status > 0 {
			apiErr.Message = fmt.Sprintf("HollyHR API returned %d", apiErr.Status)
		} else {
			apiErr.Message = err.Error()
		}
	}
	return apiErr, true
}

// WrapError converts a generated API error and response into a structured
// *APIError when applicable, or returns the original error unchanged.
func WrapError(err error, resp *http.Response) error {
	if err == nil {
		return nil
	}
	if apiErr, ok := ParseAPIError(err, resp); ok {
		return apiErr
	}
	return err
}
