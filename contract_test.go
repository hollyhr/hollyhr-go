package hollyhr_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	hollyhr "github.com/hollyhr/hollyhr-go"
	"github.com/hollyhr/hollyhr-go/generated"
)

type baselineContract struct {
	Paths      map[string]map[string]baselineOperation `json:"paths"`
	Components map[string]baselineSchema               `json:"components"`
}

type baselineOperation struct {
	Parameters  map[string]baselineParam `json:"parameters"`
	RequestBody *baselineRequestBody     `json:"requestBody"`
}

type baselineParam struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
}

type baselineRequestBody struct {
	Content map[string]struct {
		Schema baselineSchema `json:"schema"`
	} `json:"content"`
}

type baselineSchema struct {
	Ref        string                    `json:"$ref"`
	Properties map[string]map[string]any `json:"properties"`
	Required   []string                  `json:"required"`
}

var pathParamPattern = regexp.MustCompile(`\{[^}]+\}`)

func checkContractProblems(contract *baselineContract, r *http.Request, body []byte) []string {
	if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return []string{r.URL.Path + " is not under /api/v1"}
	}
	routePath := strings.TrimPrefix(r.URL.Path, "/api/v1")

	templates := make([]string, 0, len(contract.Paths))
	for tmpl := range contract.Paths {
		templates = append(templates, tmpl)
	}
	sort.Slice(templates, func(i, j int) bool {
		ci := strings.Count(templates[i], "{")
		cj := strings.Count(templates[j], "{")
		if ci != cj {
			return ci < cj
		}
		return templates[i] < templates[j]
	})

	var matchedOp *baselineOperation
	methodKey := strings.ToLower(r.Method)
	for _, tmpl := range templates {
		re := regexp.MustCompile("^" + pathParamPattern.ReplaceAllString(tmpl, "[^/]+") + "$")
		if re.MatchString(routePath) {
			if op, ok := contract.Paths[tmpl][methodKey]; ok {
				opCopy := op
				matchedOp = &opCopy
			}
			break
		}
	}
	if matchedOp == nil {
		return []string{"no " + r.Method + " " + routePath + " in OpenAPI contract"}
	}

	var problems []string
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		problems = append(problems, "missing Bearer Authorization header")
	}

	allowedQuery := make(map[string]bool)
	requiresIfMatch := false
	for _, p := range matchedOp.Parameters {
		if p.In == "query" {
			allowedQuery[p.Name] = true
		}
		if p.In == "header" && p.Required && r.Header.Get(p.Name) == "" {
			problems = append(problems, "missing required header "+p.Name)
		}
		if p.In == "header" && p.Name == "HollyHR-Resource-If-Match" {
			requiresIfMatch = true
		}
	}
	if requiresIfMatch && r.Header.Get("If-Match") == "" && r.Header.Get("HollyHR-Resource-If-Match") == "" {
		problems = append(problems, "missing header If-Match or HollyHR-Resource-If-Match")
	}
	for qName := range r.URL.Query() {
		if !allowedQuery[qName] {
			problems = append(problems, "unknown query parameter "+qName)
		}
	}

	if matchedOp.RequestBody != nil {
		if media, ok := matchedOp.RequestBody.Content["application/json"]; ok {
			schema := media.Schema
			if schema.Ref != "" {
				parts := strings.Split(schema.Ref, "/")
				schema = contract.Components[parts[len(parts)-1]]
			}
			var decoded map[string]any
			if len(body) > 0 {
				if err := json.Unmarshal(body, &decoded); err != nil {
					problems = append(problems, "invalid JSON body: "+err.Error())
				}
			}
			for field := range decoded {
				if _, ok := schema.Properties[field]; !ok {
					problems = append(problems, "unknown body field "+field)
				}
			}
			for _, reqField := range schema.Required {
				if _, ok := decoded[reqField]; !ok {
					problems = append(problems, "missing body field "+reqField)
				}
			}
		}
	}

	return problems
}

func TestSDKAndExamplesAgainstOpenAPIContractServer(t *testing.T) {
	baselinePath := filepath.Join("..", "..", "docs", "api", "openapi.v1.compatibility-baseline.json")
	rawBaseline, err := os.ReadFile(baselinePath)
	if os.IsNotExist(err) {
		t.Skip("OpenAPI baseline not present in standalone mirror")
	}
	if err != nil {
		t.Fatalf("read OpenAPI baseline: %v", err)
	}

	var contract baselineContract
	if err := json.Unmarshal(rawBaseline, &contract); err != nil {
		t.Fatalf("parse OpenAPI baseline: %v", err)
	}

	const personID = "per_7k3m9q2vx6rt"
	const personID2 = "per_8m4n0r3wy7sv"

	var mu sync.Mutex
	var violations []string
	requestCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		probs := checkContractProblems(&contract, r, body)
		mu.Lock()
		requestCount++
		if len(probs) > 0 {
			violations = append(violations, r.Method+" "+r.URL.RequestURI()+": "+strings.Join(probs, "; "))
		}
		mu.Unlock()

		if len(probs) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{
					"code":       "invalid_request",
					"message":    strings.Join(probs, "; "),
					"request_id": "req_contract_err",
				},
			})
			return
		}

		etag := `"` + r.URL.Path + `"`
		if r.Method == http.MethodGet && r.Header.Get("If-None-Match") == etag {
			w.Header().Set("HollyHR-Resource-ETag", etag)
			w.Header().Set("X-Request-Id", "req_contract_304")
			w.WriteHeader(http.StatusNotModified)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("HollyHR-Resource-ETag", etag)
		w.Header().Set("X-Request-Id", "req_contract_ok")
		w.Header().Set("RateLimit-Limit", "120")
		w.Header().Set("RateLimit-Remaining", "118")
		w.Header().Set("RateLimit-Reset", "60")

		switch {
		case r.URL.Path == "/api/v1/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"organisation": map[string]any{"id": "org_7k3m9q2vx6rt"},
					"api_key":      map[string]any{"key_id": "ak_test", "scopes": []string{"people:read", "people:write"}},
					"environment":  map[string]any{"type": "sandbox", "sandbox": true},
					"actor":        map[string]any{"type": "api_key", "key_id": "ak_test"},
				},
			})
		case r.URL.Path == "/api/v1/people" && r.Method == http.MethodGet:
			if r.URL.Query().Get("cursor") == "cur_page_2" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data":       []any{samplePersonMap(personID2, nil)},
					"pagination": map[string]any{"has_more": false, "next_cursor": nil, "limit": 50},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":       []any{samplePersonMap(personID, nil)},
				"pagination": map[string]any{"has_more": true, "next_cursor": "cur_page_2", "limit": 50},
			})
		case r.URL.Path == "/api/v1/people/"+personID && r.Method == http.MethodPatch:
			var reqBody map[string]any
			_ = json.Unmarshal(body, &reqBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": samplePersonMap(personID, reqBody["preferred_name"]),
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": samplePersonMap(personID, nil),
			})
		}
	}))
	defer server.Close()

	baseURL := server.URL + "/api/v1"
	ctx := context.Background()

	// 1. Direct SDK flow: /me, pagination, conditional read, conditional write
	client, err := hollyhr.NewClient("hhr_test_contract", hollyhr.WithBaseURL(baseURL))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	me, resp, err := client.Meta.GetApiPrincipal(ctx).Execute()
	if err != nil {
		t.Fatalf("GetApiPrincipal: %v", hollyhr.WrapError(err, resp))
	}
	if me.Data.Organisation.Id != "org_7k3m9q2vx6rt" || !me.Data.Environment.Sandbox {
		t.Fatalf("unexpected /me response: %#v", me.Data)
	}

	people, err := hollyhr.CollectAll(ctx, func(ctx context.Context, cursor *string) ([]generated.Person, hollyhr.PageInfo, error) {
		req := client.People.ListPeople(ctx).Limit(50)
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
	if len(people) != 2 || people[0].Id != personID || people[1].Id != personID2 {
		t.Fatalf("unexpected paginated people: %#v", people)
	}

	_, readResp, err := client.People.GetPerson(ctx, personID).Execute()
	if err != nil {
		t.Fatalf("GetPerson: %v", hollyhr.WrapError(err, readResp))
	}
	etag := hollyhr.ExtractResponseMetadata(readResp).ETag
	if etag != `"/api/v1/people/`+personID+`"` {
		t.Fatalf("unexpected ETag: %q", etag)
	}

	_, notModResp, notModErr := client.People.GetPerson(ctx, personID).IfNoneMatch(etag).Execute()
	if !hollyhr.IsNotModified(notModResp, notModErr) {
		t.Fatalf("expected 304 Not Modified")
	}

	patchBody := generated.NewUpdatePersonRequest()
	patchBody.SetPreferredName("Addie")
	updated, patchResp, err := client.People.UpdatePerson(ctx, personID).
		IdempotencyKey(hollyhr.NewIdempotencyKey("contract_update")).
		IfMatch(etag).
		UpdatePersonRequest(*patchBody).
		Execute()
	if err != nil {
		t.Fatalf("UpdatePerson: %v", hollyhr.WrapError(err, patchResp))
	}
	if updated.Data.PreferredName.Get() == nil || *updated.Data.PreferredName.Get() != "Addie" {
		t.Fatalf("expected preferred_name=Addie, got %#v", updated.Data.PreferredName)
	}

	// 2. Run every packaged Go example against the contract server
	baseEnv := append(os.Environ(),
		"HOLLYHR_API_TOKEN=hhr_test_contract",
		"HOLLYHR_API_BASE_URL="+baseURL,
		"HOLLYHR_PERSON_ID="+personID,
		"HOLLYHR_PREFERRED_NAME=Addie",
	)
	for _, example := range []string{"./examples/first_call", "./examples/paginate_people", "./examples/safe_update_person"} {
		cmd := exec.Command("go", "run", example)
		cmd.Env = baseEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s failed: %v\n%s", example, err, string(out))
		}
	}

	// 3. Run the webhook signature example with a freshly signed payload
	payloadBytes := []byte(`{"id":"evt_contract","type":"webhook.test"}`)
	payloadFile := filepath.Join(t.TempDir(), "webhook.json")
	if err := os.WriteFile(payloadFile, payloadBytes, 0o600); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	secret := "whsec_contract_test"
	sig := signWebhook(secret, ts, payloadBytes)

	webhookCmd := exec.Command("go", "run", "./examples/verify_webhook_signature")
	webhookCmd.Env = append(baseEnv,
		"HOLLYHR_WEBHOOK_SECRET="+secret,
		"HOLLYHR_WEBHOOK_PAYLOAD_PATH="+payloadFile,
		"HOLLYHR_WEBHOOK_SIGNATURE=v1="+sig,
		"HOLLYHR_WEBHOOK_TIMESTAMP="+ts,
	)
	if out, err := webhookCmd.CombinedOutput(); err != nil {
		t.Fatalf("verify_webhook_signature example failed: %v\n%s", err, string(out))
	}

	mu.Lock()
	defer mu.Unlock()
	if requestCount == 0 {
		t.Fatal("expected contract server to receive requests")
	}
	if len(violations) > 0 {
		t.Fatalf("OpenAPI contract violations:\n%s", strings.Join(violations, "\n"))
	}
}
