package hollyhr

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hollyhr/hollyhr-go/generated"
)

const (
	// DefaultBaseURL is the production HollyHR REST API v1 base URL.
	DefaultBaseURL = "https://app.hollyhr.com/api/v1"
	// SandboxBaseURL is the hosted HollyHR sandbox REST API v1 base URL.
	SandboxBaseURL = "https://sandbox.hollyhr.com/api/v1"
	// DefaultTimeout bounds HTTP requests when the caller does not supply a custom client timeout.
	DefaultTimeout = 30 * time.Second
	// SDKVersion is the semantic version of this Go SDK.
	SDKVersion = "1.0.1"
)

type clientConfig struct {
	baseURL        string
	httpClient     *http.Client
	timeout        time.Duration
	timeoutSet     bool
	userAgent      string
	defaultHeaders map[string]string
}

// Option configures a HollyHR API client.
type Option func(*clientConfig)

// WithBaseURL overrides the API base URL (defaults to DefaultBaseURL).
func WithBaseURL(rawURL string) Option {
	return func(c *clientConfig) {
		c.baseURL = rawURL
	}
}

// WithHTTPClient supplies a custom *http.Client (timeouts, TLS, transport).
func WithHTTPClient(hc *http.Client) Option {
	return func(c *clientConfig) {
		c.httpClient = hc
	}
}

// WithTimeout sets the request timeout on the underlying *http.Client.
func WithTimeout(d time.Duration) Option {
	return func(c *clientConfig) {
		c.timeout = d
		c.timeoutSet = true
	}
}

// WithUserAgent sets a custom User-Agent header.
func WithUserAgent(ua string) Option {
	return func(c *clientConfig) {
		c.userAgent = ua
	}
}

// WithDefaultHeader adds a default header sent with every API request.
func WithDefaultHeader(key, value string) Option {
	return func(c *clientConfig) {
		if c.defaultHeaders == nil {
			c.defaultHeaders = make(map[string]string)
		}
		c.defaultHeaders[key] = value
	}
}

func normalizedPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		normalizedPort(a) == normalizedPort(b)
}

var utcTimestampQueryKeys = map[string]bool{
	"updated_since": true,
	"created_since": true,
	"created_until": true,
}

type authRoundTripper struct {
	token  string
	origin *url.URL
	base   http.RoundTripper
}

func (rt *authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	// Never attach credentials to a different origin (e.g. across redirects).
	if sameOrigin(clone.URL, rt.origin) && clone.Header.Get("Authorization") == "" {
		clone.Header.Set("Authorization", "Bearer "+rt.token)
	}
	if clone.Header.Get("Accept") == "" {
		clone.Header.Set("Accept", "application/json")
	}
	if clone.URL != nil && clone.URL.RawQuery != "" {
		query := clone.URL.Query()
		changed := false
		for key := range utcTimestampQueryKeys {
			values, ok := query[key]
			if !ok {
				continue
			}
			for i, raw := range values {
				if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
					utc := parsed.UTC().Format(time.RFC3339Nano)
					if utc != raw {
						values[i] = utc
						changed = true
					}
				}
			}
		}
		if changed {
			urlCopy := *clone.URL
			urlCopy.RawQuery = query.Encode()
			clone.URL = &urlCopy
		}
	}
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

// Client is the official HollyHR REST API v1 client.
// It wraps the OpenAPI-generated services with origin-scoped Bearer
// authentication, cross-origin redirect protection, and bounded timeouts.
type Client struct {
	Generated *generated.APIClient

	CustomFields     *generated.CustomFieldsAPIService
	Documents        *generated.DocumentsAPIService
	Employers        *generated.EmployersAPIService
	Exports          *generated.ExportsAPIService
	Integrations     *generated.IntegrationsAPIService
	Meta             *generated.MetaAPIService
	OrgUnits         *generated.OrgUnitsAPIService
	Organisation     *generated.OrganisationAPIService
	People           *generated.PeopleAPIService
	ProviderMappings *generated.ProviderMappingsAPIService
	ReferenceData    *generated.ReferenceDataAPIService
	TimeOff          *generated.TimeOffAPIService
	Webhooks         *generated.WebhooksAPIService
	WorkingPatterns  *generated.WorkingPatternsAPIService
}

// NewClient constructs a HollyHR API v1 client authenticated with the given
// bearer API token.
func NewClient(token string, opts ...Option) (*Client, error) {
	trimmedToken := strings.TrimSpace(token)
	if trimmedToken == "" {
		return nil, errors.New("hollyhr: token must be non-empty")
	}

	cfg := &clientConfig{
		baseURL:   DefaultBaseURL,
		timeout:   DefaultTimeout,
		userAgent: fmt.Sprintf("hollyhr-go/%s (openapi/%s)", SDKVersion, OpenAPIVersion),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	if cfg.timeoutSet && cfg.timeout <= 0 {
		return nil, errors.New("hollyhr: timeout must be positive")
	}

	cleanBaseURL := strings.TrimRight(strings.TrimSpace(cfg.baseURL), "/")
	parsed, err := url.Parse(cleanBaseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("hollyhr: invalid base URL %q", cfg.baseURL)
	}

	baseClient := http.Client{Timeout: DefaultTimeout}
	if cfg.httpClient != nil {
		baseClient = *cfg.httpClient
	}
	if cfg.timeoutSet {
		baseClient.Timeout = cfg.timeout
	}
	if baseClient.CheckRedirect == nil {
		baseClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("hollyhr: stopped after 10 redirects")
			}
			if !sameOrigin(req.URL, parsed) {
				return errors.New("hollyhr: refused cross-origin redirect")
			}
			return nil
		}
	}
	baseClient.Transport = &authRoundTripper{
		token:  trimmedToken,
		origin: parsed,
		base:   baseClient.Transport,
	}

	genCfg := generated.NewConfiguration()
	genCfg.Servers = generated.ServerConfigurations{
		{URL: cleanBaseURL},
	}
	genCfg.HTTPClient = &baseClient
	genCfg.UserAgent = cfg.userAgent
	for k, v := range cfg.defaultHeaders {
		genCfg.AddDefaultHeader(k, v)
	}

	genClient := generated.NewAPIClient(genCfg)
	return &Client{
		Generated:        genClient,
		CustomFields:     genClient.CustomFieldsAPI,
		Documents:        genClient.DocumentsAPI,
		Employers:        genClient.EmployersAPI,
		Exports:          genClient.ExportsAPI,
		Integrations:     genClient.IntegrationsAPI,
		Meta:             genClient.MetaAPI,
		OrgUnits:         genClient.OrgUnitsAPI,
		Organisation:     genClient.OrganisationAPI,
		People:           genClient.PeopleAPI,
		ProviderMappings: genClient.ProviderMappingsAPI,
		ReferenceData:    genClient.ReferenceDataAPI,
		TimeOff:          genClient.TimeOffAPI,
		Webhooks:         genClient.WebhooksAPI,
		WorkingPatterns:  genClient.WorkingPatternsAPI,
	}, nil
}
