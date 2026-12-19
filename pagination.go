package hollyhr

import (
	"context"
	"iter"
	"reflect"
)

// PageInfo is implemented by all generated HollyHR pagination structs
// (*generated.Pagination and *generated.TimeOffCategoryListPagination).
type PageInfo interface {
	GetHasMore() bool
	GetNextCursor() string
}

// PageFunc fetches one page of items for the given cursor (nil on the first page).
type PageFunc[T any] func(ctx context.Context, cursor *string) ([]T, PageInfo, error)

func isNilPageInfo(info PageInfo) bool {
	if info == nil {
		return true
	}
	v := reflect.ValueOf(info)
	return v.Kind() == reflect.Ptr && v.IsNil()
}

// Paginate returns a Go 1.23 iterator that walks every page of a
// cursor-paginated HollyHR list endpoint until has_more is false or next_cursor
// is empty.
func Paginate[T any](ctx context.Context, fetchPage PageFunc[T]) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var cursor *string
		seen := make(map[string]struct{})

		for {
			if err := ctx.Err(); err != nil {
				var zero T
				yield(zero, err)
				return
			}

			items, pagination, err := fetchPage(ctx, cursor)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}

			for _, item := range items {
				if !yield(item, nil) {
					return
				}
			}

			if isNilPageInfo(pagination) || !pagination.GetHasMore() {
				return
			}
			next := pagination.GetNextCursor()
			if next == "" {
				return
			}
			if _, duplicate := seen[next]; duplicate {
				return
			}
			seen[next] = struct{}{}
			nextCopy := next
			cursor = &nextCopy
		}
	}
}

// CollectAll drains Paginate into a slice.
func CollectAll[T any](ctx context.Context, fetchPage PageFunc[T]) ([]T, error) {
	var all []T
	for item, err := range Paginate(ctx, fetchPage) {
		if err != nil {
			return all, err
		}
		all = append(all, item)
	}
	return all, nil
}
