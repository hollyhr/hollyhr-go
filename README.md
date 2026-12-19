# HollyHR Go SDK

Official Go SDK for the HollyHR REST API v1, generated from the versioned
OpenAPI contract (`docs/api/openapi.v1.yaml`) using pinned
[OpenAPI Generator](https://openapi-generator.tech/) `v7.28.0` with a thin
idiomatic Go wrapper for bearer auth, pagination, structured errors, idempotency
keys, write-safe ETags, and webhook signature verification.

- [Developer documentation](https://developers.hollyhr.com/go-sdk)
- [API reference](https://developers.hollyhr.com/reference)
- [OpenAPI contract](https://developers.hollyhr.com/openapi.v1.yaml)

## Why OpenAPI Generator

HollyHR uses one open-source, Apache-2.0 generator (`openapitools/openapi-generator-cli`
pinned to `v7.28.0`) for both the Python and Go SDKs so both languages stay
aligned with `docs/api/openapi.v1.yaml` in CI with zero paid generator lock-in.
In Go, the generated subpackage (`github.com/hollyhr/hollyhr-go/generated`) and
the thin root package (`github.com/hollyhr/hollyhr-go`) use **only the Go
standard library** — zero external dependencies in `go.mod`.

## Install

Requires Go 1.23 or later.

Once the public `github.com/hollyhr/hollyhr-go` module tag is published by a
HollyHR founder:

```bash
go get github.com/hollyhr/hollyhr-go@v1.0.0
```

Until the initial public Go module repository is tagged, you can reference a
local checkout via a `replace` directive in `go.mod`:

```go
replace github.com/hollyhr/hollyhr-go => ./packages/hollyhr-go
```

## First call

Set your API key and base URL (defaults to `https://app.hollyhr.com/api/v1`; for
the hosted sandbox use `https://sandbox.hollyhr.com/api/v1` with an `hhr_test_`
token):

```bash
export HOLLYHR_API_TOKEN="hhr_live_..."
export HOLLYHR_API_BASE_URL="https://app.hollyhr.com/api/v1"
```

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	hollyhr "github.com/hollyhr/hollyhr-go"
)

func main() {
	client, err := hollyhr.NewClient(
		os.Getenv("HOLLYHR_API_TOKEN"),
		hollyhr.WithBaseURL(os.Getenv("HOLLYHR_API_BASE_URL")),
	)
	if err != nil {
		log.Fatal(err)
	}

	page, resp, err := client.People.ListPeople(context.Background()).Limit(10).Execute()
	if err != nil {
		var apiErr *hollyhr.APIError
		if errors.As(hollyhr.WrapError(err, resp), &apiErr) {
			log.Fatalf("API error %d (%s/%s, scope=%s, req=%s): %s",
				apiErr.Status, apiErr.Code, apiErr.Reason, apiErr.RequiredScope, apiErr.RequestID, apiErr.Message)
		}
		log.Fatal(err)
	}

	meta := hollyhr.ExtractResponseMetadata(resp)
	fmt.Printf("request_id=%s count=%d\n", meta.RequestID, len(page.Data))
}
```

Runnable example:

```bash
go run ./examples/first_call
```

## Pagination

Walk any cursor-paginated endpoint using Go 1.23 `range` over `hollyhr.Paginate`
(or collect into a slice with `hollyhr.CollectAll`):

```go
for person, err := range hollyhr.Paginate(ctx, func(ctx context.Context, cursor *string) ([]generated.Person, hollyhr.PageInfo, error) {
	req := client.People.ListPeople(ctx).Limit(50)
	if cursor != nil {
		req = req.Cursor(*cursor)
	}
	page, resp, err := req.Execute()
	if err != nil {
		return nil, nil, hollyhr.WrapError(err, resp)
	}
	return page.Data, &page.Pagination, nil
}) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(person.Id, person.DisplayName)
}
```

`GET /people` and other person-scoped reads include active people, suspended
people, and leavers (as well as people without a HollyHR sign-in). Check
`person.StatusCode.Get()` when you want active employment only.

Runnable example:

```bash
go run ./examples/paginate_people
```

## Safe writes and conditional reads

Use `hollyhr.NewIdempotencyKey(...)` for writes and `If-Match` from
`hollyhr.ExtractResponseMetadata(resp).ETag` for conditional updates.
`ExtractResponseMetadata(resp).ETag` prefers `HollyHR-Resource-ETag`, falls back
to a strong `ETag`, and never exposes a weak `W/` cache ETag as write-safe.
`meta.Replayed` is `true` when `Idempotency-Replayed: true` is returned.

```go
current, resp, err := client.People.GetPerson(ctx, personID).Execute()
if err != nil {
	log.Fatal(hollyhr.WrapError(err, resp))
}
etag := hollyhr.ExtractResponseMetadata(resp).ETag
if etag == "" {
	log.Fatal("no write-safe ETag returned; nothing was changed")
}

reqBody := generated.NewUpdatePersonRequest()
reqBody.SetPreferredName("Addie")
updated, patchResp, err := client.People.UpdatePerson(ctx, personID).
	IdempotencyKey(hollyhr.NewIdempotencyKey("update_person")).
	IfMatch(etag).
	UpdatePersonRequest(*reqBody).
	Execute()
if err != nil {
	log.Fatal(hollyhr.WrapError(err, patchResp))
}
```

For conditional reads that may return HTTP `304 Not Modified`:

```go
person, resp, err := client.People.GetPerson(ctx, personID).IfNoneMatch(etag).Execute()
if hollyhr.IsNotModified(resp, err) {
	fmt.Println("Not modified (304)", hollyhr.ExtractResponseMetadata(resp).ETag)
} else if err != nil {
	log.Fatal(hollyhr.WrapError(err, resp))
} else {
	fmt.Println(person.Data.DisplayName)
}
```

Runnable example:

```bash
export HOLLYHR_PERSON_ID="per_..."
go run ./examples/safe_update_person
```

## Webhook signatures

Verify incoming deliveries on the raw HTTP request body before JSON parsing
using `hollyhr.VerifyWebhookSignature`. It uses constant-time HMAC-SHA256
(`crypto/hmac`), supports secret rotation (multiple comma-separated `v1=`
signatures), and refuses deliveries older than 5 minutes by default:

```go
rawBody, err := io.ReadAll(r.Body)
if err != nil {
	http.Error(w, "read error", http.StatusBadRequest)
	return
}

valid := hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
	Payload:         rawBody,
	Secret:          os.Getenv("HOLLYHR_WEBHOOK_SECRET"),
	SignatureHeader: r.Header.Get("HollyHR-Webhook-Signature"),
	TimestampHeader: r.Header.Get("HollyHR-Webhook-Timestamp"),
})
if !valid {
	w.WriteHeader(http.StatusUnauthorized)
	return
}
w.WriteHeader(http.StatusNoContent)
```

Runnable example:

```bash
export HOLLYHR_WEBHOOK_SECRET="whsec_..."
export HOLLYHR_WEBHOOK_PAYLOAD_PATH="./payload.json"
export HOLLYHR_WEBHOOK_SIGNATURE="v1=..."
export HOLLYHR_WEBHOOK_TIMESTAMP="1781766000"
go run ./examples/verify_webhook_signature
```

## Regenerating and testing

From the monorepo root:

```bash
pnpm sdk:generate:go
pnpm sdk:test:go
```

## Stability

REST API v1 is stable: apart from operations marked beta, changes within v1 are
additive and v1 keeps running for at least 12 months after v2 is generally
available. Generated structs preserve unknown additive response fields in
`AdditionalProperties`.
