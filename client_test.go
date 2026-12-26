package hollyhr_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	hollyhr "github.com/hollyhr/hollyhr-go"
	"github.com/hollyhr/hollyhr-go/generated"
)

func samplePersonMap(id string, preferredName any) map[string]any {
	return map[string]any{
		"id":                        id,
		"work_email":                "maya@example.com",
		"first_name":                "Maya",
		"preferred_name":            preferredName,
		"last_name":                 "Patel",
		"display_name":              "Maya Patel",
		"staff_id":                  "EMP-001",
		"job_title":                 "Designer",
		"department":                map[string]any{"id": "unit_ab6q2t5wy9rx", "name": "Product"},
		"manager":                   nil,
		"work_place":                nil,
		"work_type":                 nil,
		"working_pattern":           nil,
		"daily_working_minutes":     nil,
		"contracted_weekly_minutes": 2250,
		"full_time_weekly_minutes":  2250,
		"fte":                       1.0,
		"part_year":                 false,
		"hours_mostly_variable":     false,
		"irregular_hours":           false,
		"status":                    "Active",
		"status_code":               "active",
		"start_date":                "2026-01-05",
		"start_date_unconfirmed":    false,
		"end_date":                  nil,
		"created_at":                "2026-01-05T09:00:00Z",
		"updated_at":                "2026-01-05T09:00:00Z",
		"future_additive_field":     "kept_in_additional_properties",
	}
}

func TestAuthHeadersWriteETagAndReplayMetadata(t *testing.T) {
	var gotAuth, gotIdem, gotIfMatch, gotUA, gotPath string
	var gotBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotIdem = r.Header.Get("Idempotency-Key")
		gotIfMatch = r.Header.Get("If-Match")
		gotUA = r.Header.Get("User-Agent")
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `W/"weak-cache-etag"`)
		w.Header().Set("HollyHR-Resource-ETag", `"strong-write-etag"`)
		w.Header().Set("X-Request-Id", "req_go_123")
		w.Header().Set("RateLimit-Limit", "120")
		w.Header().Set("RateLimit-Remaining", "119")
		w.Header().Set("RateLimit-Reset", "60")
		w.Header().Set("Idempotency-Replayed", "true")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": samplePersonMap("per_7k3m9q2vx6rt", "Addie"),
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient(
		"hhr_test_123",
		hollyhr.WithBaseURL(server.URL+"/api/v1"),
		hollyhr.WithUserAgent("hollyhr-go-test/1.0"),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	reqBody := generated.NewUpdatePersonRequest()
	reqBody.SetPreferredName("Addie")
	res, resp, err := client.People.UpdatePerson(context.Background(), "per_7k3m9q2vx6rt").
		IdempotencyKey("idem_go_12345678").
		IfMatch(`"prev-etag"`).
		UpdatePersonRequest(*reqBody).
		Execute()
	if err != nil {
		t.Fatalf("UpdatePerson: %v", err)
	}

	meta := hollyhr.ExtractResponseMetadata(resp)
	if res.Data.Id != "per_7k3m9q2vx6rt" {
		t.Fatalf("unexpected id: %q", res.Data.Id)
	}
	if res.Data.AdditionalProperties["future_additive_field"] != "kept_in_additional_properties" {
		t.Fatalf("additive field not preserved: %#v", res.Data.AdditionalProperties)
	}
	if meta.ETag != `"strong-write-etag"` {
		t.Fatalf("expected strong write ETag, got %q", meta.ETag)
	}
	if meta.RequestID != "req_go_123" || !meta.Replayed {
		t.Fatalf("unexpected meta: %#v", meta)
	}
	if meta.RateLimit == nil || meta.RateLimit.Limit != "120" || meta.RateLimit.Remaining != "119" {
		t.Fatalf("unexpected rate limit: %#v", meta.RateLimit)
	}
	if gotPath != "/api/v1/people/per_7k3m9q2vx6rt" {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	if gotAuth != "Bearer hhr_test_123" || gotIdem != "idem_go_12345678" || gotIfMatch != `"prev-etag"` || gotUA != "hollyhr-go-test/1.0" {
		t.Fatalf("unexpected headers: auth=%q idem=%q ifMatch=%q ua=%q", gotAuth, gotIdem, gotIfMatch, gotUA)
	}
	if gotBody["preferred_name"] != "Addie" {
		t.Fatalf("unexpected body: %#v", gotBody)
	}
}

func TestWeakETagNeverExposedAsWriteSafe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `W/"weak-only"`)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": samplePersonMap("per_7k3m9q2vx6rt", nil),
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	_, resp, err := client.People.GetPerson(context.Background(), "per_7k3m9q2vx6rt").Execute()
	if err != nil {
		t.Fatalf("GetPerson: %v", err)
	}
	if etag := hollyhr.ExtractResponseMetadata(resp).ETag; etag != "" {
		t.Fatalf("expected empty write-safe ETag for weak ETag, got %q", etag)
	}
}

func TestStructuredAPIErrorParsing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":           "permission_denied",
				"reason":         "scope_missing",
				"message":        "This API key lacks the people:read scope.",
				"required_scope": "people:read",
				"request_id":     "req_denied_go",
			},
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	_, resp, err := client.People.ListPeople(context.Background()).Limit(10).Execute()
	if err == nil {
		t.Fatal("expected error for 403 response")
	}

	wrapped := hollyhr.WrapError(err, resp)
	var apiErr *hollyhr.APIError
	if !errors.As(wrapped, &apiErr) {
		t.Fatalf("expected *hollyhr.APIError, got %T", wrapped)
	}
	if apiErr.Status != 403 || apiErr.Code != "permission_denied" || apiErr.Reason != "scope_missing" ||
		apiErr.RequiredScope != "people:read" || apiErr.RequestID != "req_denied_go" {
		t.Fatalf("unexpected APIError fields: %#v", apiErr)
	}
	if apiErr.RateLimit == nil || apiErr.RateLimit.RetryAfter != "30" {
		t.Fatalf("unexpected RateLimit on APIError: %#v", apiErr.RateLimit)
	}
}

func TestConditionalNotModified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"etag-1"` {
			w.Header().Set("HollyHR-Resource-ETag", `"etag-1"`)
			w.Header().Set("X-Request-Id", "req_304")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("HollyHR-Resource-ETag", `"etag-2"`)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": samplePersonMap("per_7k3m9q2vx6rt", nil),
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	_, resp, err := client.People.GetPerson(context.Background(), "per_7k3m9q2vx6rt").
		IfNoneMatch(`"etag-1"`).
		Execute()
	if !hollyhr.IsNotModified(resp, err) {
		t.Fatalf("expected IsNotModified=true, got resp=%v err=%v", resp, err)
	}
	if meta := hollyhr.ExtractResponseMetadata(resp); meta.ETag != `"etag-1"` || meta.RequestID != "req_304" {
		t.Fatalf("unexpected 304 metadata: %#v", meta)
	}
}

func TestPaginateWalksCursorPages(t *testing.T) {
	var seenCursors []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := r.URL.Query().Get("cursor")
		seenCursors = append(seenCursors, cur)
		w.Header().Set("Content-Type", "application/json")
		if cur == "cur_2" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       []any{samplePersonMap("per_8m4n0r3wy7sv", nil)},
				"pagination": map[string]any{"has_more": false, "next_cursor": nil, "limit": 1},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data":       []any{samplePersonMap("per_7k3m9q2vx6rt", nil)},
			"pagination": map[string]any{"has_more": true, "next_cursor": "cur_2", "limit": 1},
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	people, err := hollyhr.CollectAll(context.Background(), func(ctx context.Context, cursor *string) ([]generated.Person, hollyhr.PageInfo, error) {
		req := client.People.ListPeople(ctx).Limit(1)
		if cursor != nil {
			req = req.Cursor(*cursor)
		}
		page, resp, err := req.Execute()
		if err != nil {
			return nil, nil, hollyhr.WrapError(err, resp)
		}
		return page.Data, &page.Pagination, nil
	})
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(people) != 2 || people[0].Id != "per_7k3m9q2vx6rt" || people[1].Id != "per_8m4n0r3wy7sv" {
		t.Fatalf("unexpected people: %#v", people)
	}
	if !slices.Equal(seenCursors, []string{"", "cur_2"}) {
		t.Fatalf("unexpected cursors: %#v", seenCursors)
	}
}

func TestGeneratedMetadataAndIdempotencyKey(t *testing.T) {
	if hollyhr.OpenAPIVersion != "1.0.0" {
		t.Fatalf("unexpected OpenAPIVersion: %q", hollyhr.OpenAPIVersion)
	}
	if !slices.Contains(hollyhr.WebhookEventTypes, "person.updated") {
		t.Fatalf("missing person.updated in WebhookEventTypes")
	}
	k1 := hollyhr.NewIdempotencyKey("create_person")
	k2 := hollyhr.NewIdempotencyKey("create_person")
	if !strings.HasPrefix(k1, "create_person_") || len(k1) < 8 || len(k1) > 255 || k1 == k2 {
		t.Fatalf("unexpected idempotency keys: %q vs %q", k1, k2)
	}
}

func signWebhook(secret, timestamp string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyWebhookSignature(t *testing.T) {
	payload := []byte(`{"id":"evt_1","type":"person.updated"}`)
	now := time.Unix(1781766000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	secret := "whsec_current"
	sig := signWebhook(secret, ts, payload)

	// Valid rotated dual signature header within tolerance
	if !hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          secret,
		SignatureHeader: "v1=" + strings.Repeat("0", 64) + ", v1=" + sig,
		TimestampHeader: ts,
		Now:             now.Add(2 * time.Minute),
	}) {
		t.Fatal("expected rotated valid signature to pass")
	}

	// Expired outside default 5m tolerance
	if hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          secret,
		SignatureHeader: "v1=" + sig,
		TimestampHeader: ts,
		Now:             now.Add(301 * time.Second),
	}) {
		t.Fatal("expected expired signature to fail")
	}

	// Future skew outside default tolerance
	if hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          secret,
		SignatureHeader: "v1=" + sig,
		TimestampHeader: ts,
		Now:             now.Add(-301 * time.Second),
	}) {
		t.Fatal("expected future-skewed signature to fail")
	}

	// Wrong secret, malformed timestamp, missing v1= prefix
	if hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          "whsec_wrong",
		SignatureHeader: "v1=" + sig,
		TimestampHeader: ts,
		Now:             now,
	}) {
		t.Fatal("expected wrong secret to fail")
	}
	if hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          secret,
		SignatureHeader: "v1=" + sig,
		TimestampHeader: "2026-12-17T00:00:00Z",
		Now:             now,
	}) {
		t.Fatal("expected ISO timestamp to fail")
	}
	// Correctly signed, but the time is no real delivery's
	for _, farTime := range []string{"900000000000000000", "9223372036854775807", "9999999999999999999999"} {
		if hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
			Payload:         payload,
			Secret:          secret,
			SignatureHeader: "v1=" + signWebhook(secret, farTime, payload),
			TimestampHeader: farTime,
			Now:             now,
		}) {
			t.Fatalf("expected out-of-range timestamp %s to fail", farTime)
		}
	}
	if hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          secret,
		SignatureHeader: sig,
		TimestampHeader: ts,
		Now:             now,
	}) {
		t.Fatal("expected missing v1= prefix to fail")
	}
}

func TestCrossOriginRedirectRefusedAndNoTokenLeaked(t *testing.T) {
	var secondServerCalls int
	var leakedAuth string
	secondServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondServerCalls++
		leakedAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer secondServer.Close()

	firstServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, secondServer.URL+"/steal", http.StatusFound)
	}))
	defer firstServer.Close()

	// Default client refuses cross-origin redirects completely.
	client, err := hollyhr.NewClient("hhr_secret_token", hollyhr.WithBaseURL(firstServer.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, _, err = client.People.ListPeople(context.Background()).Execute()
	if err == nil || !strings.Contains(err.Error(), "cross-origin redirect") {
		t.Fatalf("expected cross-origin redirect refusal, got %v", err)
	}
	if secondServerCalls != 0 {
		t.Fatalf("expected second server to receive 0 calls, got %d", secondServerCalls)
	}

	// Even if a caller supplies a permissive CheckRedirect, authRoundTripper must never inject credentials cross-origin.
	permissive := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error { return nil },
	}
	client2, err := hollyhr.NewClient(
		"hhr_secret_token",
		hollyhr.WithBaseURL(firstServer.URL+"/api/v1"),
		hollyhr.WithHTTPClient(permissive),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, _, _ = client2.People.ListPeople(context.Background()).Execute()
	if leakedAuth != "" {
		t.Fatalf("expected no Authorization header on cross-origin redirect, got %q", leakedAuth)
	}
}

func TestCustomFieldNumericFloat64PrecisionRoundTrip(t *testing.T) {
	const exactValue = float64(16777217) // 2^24 + 1: float32 silently corrupts this to 16777216.

	var rawWriteBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPatch {
			if err := json.NewDecoder(r.Body).Decode(&rawWriteBody); err != nil {
				t.Errorf("decode patch body: %v", err)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"person_id": "per_7k3m9q2vx6rt",
				"values": []any{
					map[string]any{
						"field_id":    "cfd_123456789012",
						"key":         "payroll_code",
						"label":       "Payroll code",
						"description": nil,
						"field_type":  "number",
						"sensitivity": "standard",
						"value":       exactValue,
						"option":      nil,
						"updated_at":  "2026-06-16T09:00:00Z",
					},
				},
			},
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	readRes, _, err := client.People.GetPersonCustomFields(context.Background(), "per_7k3m9q2vx6rt").Execute()
	if err != nil {
		t.Fatalf("GetPersonCustomFields: %v", err)
	}
	gotVal := readRes.Data.Values[0].Value.Get().Float64
	if gotVal == nil || *gotVal != exactValue {
		t.Fatalf("expected exact float64 %v on read, got %v", exactValue, gotVal)
	}

	val := *gotVal
	reqBody := generated.NewUpdatePersonCustomFieldsRequest(map[string]generated.UpdatePersonCustomFieldsRequestValuesValue{
		"payroll_code": {Float64: &val},
		"cleared_note": {}, // zero value serializes as explicit JSON null to clear the field
	})
	_, _, err = client.People.UpdatePersonCustomFields(context.Background(), "per_7k3m9q2vx6rt").
		IdempotencyKey(hollyhr.NewIdempotencyKey("cf_precision")).
		UpdatePersonCustomFieldsRequest(*reqBody).
		Execute()
	if err != nil {
		t.Fatalf("UpdatePersonCustomFields: %v", err)
	}
	valuesMap, ok := rawWriteBody["values"].(map[string]any)
	if !ok {
		t.Fatalf("expected values object in PATCH body, got %#v", rawWriteBody)
	}
	if valuesMap["payroll_code"] != exactValue {
		t.Fatalf("expected exact float64 %v on write, got %v", exactValue, valuesMap["payroll_code"])
	}
	clearedVal, hasCleared := valuesMap["cleared_note"]
	if !hasCleared || clearedVal != nil {
		t.Fatalf("expected explicit JSON null for cleared_note, got present=%v val=%#v", hasCleared, clearedVal)
	}
}

func TestDefaultTimeoutUTCQueryAndCategoryPagination(t *testing.T) {
	var seenUpdatedSince string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") == "stall" {
			time.Sleep(250 * time.Millisecond)
			return
		}
		if r.URL.Path == "/api/v1/people" {
			seenUpdatedSince = r.URL.Query().Get("updated_since")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       []any{},
				"pagination": map[string]any{"has_more": false, "next_cursor": nil, "limit": 10},
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		makeCat := func(id, name string) map[string]any {
			return map[string]any{
				"id":                           id,
				"name":                         name,
				"allowance_days":               25,
				"is_discretionary":             false,
				"is_paid":                      true,
				"carry_over":                   "None",
				"is_active":                    true,
				"order":                        1,
				"updated_at":                   "2026-06-16T09:00:00Z",
				"unit":                         "days",
				"allowance_hours":              nil,
				"carry_over_limit":             nil,
				"carry_over_expiry_days":       nil,
				"consumes_balance":             true,
				"allow_negative_balance":       false,
				"whole_days_only":              false,
				"is_time_off_in_lieu":          false,
				"time_off_in_lieu_expiry_days": nil,
				"counts_towards_cover":         true,
			}
		}
		if r.URL.Query().Get("cursor") == "cat_2" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       []any{makeCat("toc_2", "TOIL")},
				"pagination": map[string]any{"has_more": false, "next_cursor": nil, "limit": 1},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data":       []any{makeCat("toc_1", "Annual")},
			"pagination": map[string]any{"has_more": true, "next_cursor": "cat_2", "limit": 1},
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if client.Generated.GetConfig().HTTPClient.Timeout != hollyhr.DefaultTimeout {
		t.Fatalf("expected default timeout %v, got %v", hollyhr.DefaultTimeout, client.Generated.GetConfig().HTTPClient.Timeout)
	}

	// Non-UTC time.Time normalizes to UTC Z
	cet := time.FixedZone("CET", 2*3600)
	_, _, err = client.People.ListPeople(context.Background()).
		UpdatedSince(time.Date(2026, 6, 16, 11, 0, 0, 0, cet)).
		Execute()
	if err != nil {
		t.Fatalf("ListPeople: %v", err)
	}
	if seenUpdatedSince != "2026-06-16T09:00:00Z" {
		t.Fatalf("expected UTC Z updated_since, got %q", seenUpdatedSince)
	}

	// TimeOffCategoryListPagination works directly with hollyhr.Paginate / CollectAll
	cats, err := hollyhr.CollectAll(context.Background(), func(ctx context.Context, cursor *string) ([]generated.TimeOffCategory, hollyhr.PageInfo, error) {
		req := client.ReferenceData.ListReferenceTimeOffCategories(ctx).Limit(1)
		if cursor != nil {
			req = req.Cursor(*cursor)
		}
		page, resp, err := req.Execute()
		if err != nil {
			return nil, nil, hollyhr.WrapError(err, resp)
		}
		return page.Data, &page.Pagination, nil
	})
	if err != nil {
		t.Fatalf("CollectAll categories: %v", err)
	}
	if len(cats) != 2 || cats[0].Id != "toc_1" || cats[1].Id != "toc_2" {
		t.Fatalf("unexpected categories: %#v", cats)
	}

	// Short timeout aborts stalled request
	shortClient, err := hollyhr.NewClient(
		"hhr_test_123",
		hollyhr.WithBaseURL(server.URL+"/api/v1"),
		hollyhr.WithTimeout(50*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewClient short: %v", err)
	}
	_, _, err = shortClient.People.ListPeople(context.Background()).Cursor("stall").Execute()
	if err == nil {
		t.Fatal("expected timeout error on stalled server")
	}

	// Idempotency prefix sanitization and max-length bound
	longKey := hollyhr.NewIdempotencyKey(strings.Repeat("a", 300) + " bad\n\t")
	if len(longKey) != 255 {
		t.Fatalf("expected capped 255-char key, got len %d", len(longKey))
	}
}

func TestWebhookDeliveryFiltersUTCAndSingleShot429(t *testing.T) {
	var seenCreatedSince, seenCreatedUntil string
	var rateLimitAttempts int

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/webhooks/wh_7k3m9q2vx6rt/deliveries" {
			seenCreatedSince = r.URL.Query().Get("created_since")
			seenCreatedUntil = r.URL.Query().Get("created_until")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       []any{},
				"pagination": map[string]any{"has_more": false, "next_cursor": nil, "limit": 10},
			})
			return
		}
		rateLimitAttempts++
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":       "rate_limited",
				"message":    "Too many requests.",
				"request_id": "req_429_go",
			},
		})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient("hhr_test_123", hollyhr.WithBaseURL(server.URL+"/api/v1"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	cet := time.FixedZone("CET", 2*3600)
	_, _, err = client.Webhooks.ListWebhookDeliveries(context.Background(), "wh_7k3m9q2vx6rt").
		CreatedSince(time.Date(2026, 6, 16, 11, 0, 0, 0, cet)).
		CreatedUntil(time.Date(2026, 6, 16, 14, 30, 0, 0, cet)).
		Execute()
	if err != nil {
		t.Fatalf("ListWebhookDeliveries: %v", err)
	}
	if seenCreatedSince != "2026-06-16T09:00:00Z" || seenCreatedUntil != "2026-06-16T12:30:00Z" {
		t.Fatalf("expected UTC Z created_since/created_until, got %q / %q", seenCreatedSince, seenCreatedUntil)
	}

	// Single-shot 429: no implicit retries.
	_, resp, err := client.People.ListPeople(context.Background()).Limit(5).Execute()
	var apiErr *hollyhr.APIError
	if !errors.As(hollyhr.WrapError(err, resp), &apiErr) {
		t.Fatalf("expected *hollyhr.APIError on 429, got %v", err)
	}
	if apiErr.Status != 429 || apiErr.Code != "rate_limited" || apiErr.RateLimit == nil || apiErr.RateLimit.RetryAfter != "2" {
		t.Fatalf("unexpected 429 APIError: %#v", apiErr)
	}
	if rateLimitAttempts != 1 {
		t.Fatalf("expected 1 attempt on 429 without implicit retries, got %d", rateLimitAttempts)
	}
}

func TestDebugLogLeavesOutKeysAndPersonalData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": samplePersonMap("per_ab6q2t5wy9rx", "Mayabelle")})
	}))
	defer server.Close()

	client, err := hollyhr.NewClient(
		"hhr_test_secret",
		hollyhr.WithBaseURL(server.URL),
		hollyhr.WithDefaultHeader("X-Proxy-Key", "proxy_secret"),
	)
	if err != nil {
		t.Fatal(err)
	}
	client.Generated.GetConfig().Debug = true

	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	body := generated.NewUpdatePersonRequest()
	body.SetPreferredName("Mayabelle")
	if _, _, err := client.People.UpdatePerson(context.Background(), "per_ab6q2t5wy9rx").
		IdempotencyKey("idem_debug_log").IfMatch(`"v1"`).UpdatePersonRequest(*body).Execute(); err != nil {
		t.Fatal(err)
	}

	out := logged.String()
	if !strings.Contains(out, "PATCH /people/per_ab6q2t5wy9rx answered 200") {
		t.Fatalf("debug log should name the call and its status, got %q", out)
	}
	for _, private := range []string{"hhr_test_secret", "proxy_secret", "Mayabelle", "maya@example.com"} {
		if strings.Contains(out, private) {
			t.Fatalf("debug log holds %q: %q", private, out)
		}
	}
}
