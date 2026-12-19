// Cursor-pagination example for the HollyHR Go SDK.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	hollyhr "github.com/hollyhr/hollyhr-go"
	"github.com/hollyhr/hollyhr-go/generated"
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
		hollyhr.WithUserAgent("hollyhr-go-example/paginate-people"),
	)
	if err != nil {
		log.Fatal(err)
	}

	count := 0
	for person, err := range hollyhr.Paginate(context.Background(), func(ctx context.Context, cursor *string) ([]generated.Person, hollyhr.PageInfo, error) {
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
		count++
		status := ""
		if s := person.StatusCode.Get(); s != nil {
			status = *s
		}
		fmt.Printf("%s\t%s\t%s\n", person.Id, person.DisplayName, status)
	}

	fmt.Fprintf(os.Stderr, "Read %d people.\n", count)
}
