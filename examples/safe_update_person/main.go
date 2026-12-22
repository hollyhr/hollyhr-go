// Conditional safe-update example for the HollyHR Go SDK.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"

	hollyhr "github.com/hollyhr/hollyhr-go"
	"github.com/hollyhr/hollyhr-go/generated"
)

// stop ends the example with the API's own error code and request ID, which
// support can look up. It leaves out the message, the person's record and the key.
func stop(action string, err error, resp *http.Response) {
	var apiErr *hollyhr.APIError
	if errors.As(hollyhr.WrapError(err, resp), &apiErr) {
		log.Fatalf("%s failed: HTTP %d %s [request_id=%s]", action, apiErr.Status, apiErr.Code, apiErr.RequestID)
	}
	log.Fatalf("%s failed without an answer from HollyHR. Check the network and HOLLYHR_API_BASE_URL.", action)
}

func main() {
	token := os.Getenv("HOLLYHR_API_TOKEN")
	personID := os.Getenv("HOLLYHR_PERSON_ID")
	if token == "" || personID == "" {
		log.Fatal("Set HOLLYHR_API_TOKEN and HOLLYHR_PERSON_ID before running this example.")
	}
	baseURL := os.Getenv("HOLLYHR_API_BASE_URL")
	if baseURL == "" {
		baseURL = hollyhr.DefaultBaseURL
	}
	preferredName := os.Getenv("HOLLYHR_PREFERRED_NAME")
	if preferredName == "" {
		preferredName = "Addie"
	}

	client, err := hollyhr.NewClient(
		token,
		hollyhr.WithBaseURL(baseURL),
		hollyhr.WithUserAgent("hollyhr-go-example/safe-update-person"),
	)
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	_, readResp, err := client.People.GetPerson(ctx, personID).Execute()
	if err != nil {
		stop("Reading the person", err, readResp)
	}
	etag := hollyhr.ExtractResponseMetadata(readResp).ETag
	if etag == "" {
		log.Fatal("The person read did not return a write-safe ETag, so nothing was changed.")
	}

	reqBody := generated.NewUpdatePersonRequest()
	reqBody.SetPreferredName(preferredName)

	_, patchResp, err := client.People.UpdatePerson(ctx, personID).
		IdempotencyKey(hollyhr.NewIdempotencyKey("update_person")).
		IfMatch(etag).
		UpdatePersonRequest(*reqBody).
		Execute()
	if err != nil {
		stop("Updating the person", err, patchResp)
	}

	meta := hollyhr.ExtractResponseMetadata(patchResp)
	enc, err := json.MarshalIndent(map[string]any{
		"request_id": meta.RequestID,
		"etag":       meta.ETag,
		"replayed":   meta.Replayed,
	}, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(enc))
}
