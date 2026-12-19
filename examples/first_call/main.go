// Minimal first-call example for the HollyHR Go SDK.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"

	hollyhr "github.com/hollyhr/hollyhr-go"
)

func main() {
	token := os.Getenv("HOLLYHR_API_TOKEN")
	if token == "" {
		log.Fatal("Set HOLLYHR_API_TOKEN before running this example.")
	}
	baseURL := os.Getenv("HOLLYHR_API_BASE_URL")
	if baseURL == "" {
		baseURL = hollyhr.DefaultBaseURL
	}

	client, err := hollyhr.NewClient(
		token,
		hollyhr.WithBaseURL(baseURL),
		hollyhr.WithUserAgent("hollyhr-go-example/first-call"),
	)
	if err != nil {
		log.Fatal(err)
	}

	page, resp, err := client.People.ListPeople(context.Background()).Limit(10).Execute()
	if err != nil {
		var apiErr *hollyhr.APIError
		if errors.As(hollyhr.WrapError(err, resp), &apiErr) {
			enc, _ := json.MarshalIndent(apiErr, "", "  ")
			fmt.Fprintln(os.Stderr, string(enc))
			os.Exit(1)
		}
		log.Fatal(err)
	}

	meta := hollyhr.ExtractResponseMetadata(resp)
	out := map[string]any{
		"request_id":   meta.RequestID,
		"rate_limit":   meta.RateLimit,
		"people_count": len(page.Data),
		"people":       page.Data,
	}
	enc, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(enc))
}
