package redis

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestConcurrentSearch(t *testing.T) {
	type testCase struct {
		name  string
		items []vibe.ProviderItem
	}
	tests := []testCase{
		{name: "matching results", items: []vibe.ProviderItem{{ID: "track"}}},
		{name: "no matches"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := redisFixture(t)
			ctx := t.Context()
			var owners atomic.Int32
			var workers sync.WaitGroup
			for _, query := range []string{"Test search", "test  search", " test SEARCH "} {
				workers.Go(func() {
					result, err := c.GetOrClaimProviderSearch(ctx, vibe.SourceTypeYouTube, query, vibe.RoomTypeMusic)
					if err != nil {
						t.Error(err)
						return
					}
					if result.Claim.IsEmpty() {
						if len(result.Searches) != 1 || len(result.Searches[0].Items) != len(tt.items) {
							t.Errorf("missing shared result for %q", query)
						}
						return
					}
					owners.Add(1)
					search := vibe.CachedProviderSearch{Query: query, Items: tt.items}
					err = c.CacheProviderSearches(ctx, vibe.SourceTypeYouTube, []vibe.CachedProviderSearch{search}, vibe.RoomTypeMusic)
					if err != nil {
						t.Error(err)
					}
					err = c.ReleaseSearch(ctx, result.Claim)
					if err != nil {
						t.Error(err)
					}
				})
			}
			workers.Wait()
			if owners.Load() != 1 {
				t.Fatalf("provider calls = %d, want one", owners.Load())
			}
		})
	}
}
