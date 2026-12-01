package database

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildPlaylistQuery(t *testing.T) {
	// The image predicates carry the "AND " prefix on purpose: the SELECT list
	// always contains "t.picture IS NOT NULL" / "a.picture IS NOT NULL" inside
	// the has_*_image CASE expressions, so only the WHERE occurrence counts.
	tests := []struct {
		name            string
		schema          string // "aeron" when empty
		opts            *PlaylistOptions
		wantErr         bool
		wantContains    []string
		wantNotContains []string
		wantParams      []any
	}{
		{
			name: "no image filters and no pagination",
			opts: &PlaylistOptions{BlockID: "block-1"},
			wantContains: []string{
				"FROM aeron.playlistitem pi",
				"WHERE pi.blockid = $1",
				"ORDER BY pi.startdatetime",
			},
			wantNotContains: []string{"AND t.picture", "AND a.picture", "LIMIT"},
			wantParams:      []any{"block-1"},
		},
		{
			name: "track image absent artist image present with limit and offset",
			opts: &PlaylistOptions{
				BlockID:     "block-1",
				TrackImage:  new(false),
				ArtistImage: new(true),
				SortBy:      "artist",
				SortDesc:    true,
				Limit:       25,
				Offset:      50,
			},
			wantContains: []string{
				"AND t.picture IS NULL",
				"AND a.picture IS NOT NULL",
				"ORDER BY t.artist DESC",
				"LIMIT $2 OFFSET $3",
			},
			wantNotContains: []string{"AND t.picture IS NOT NULL", "AND a.picture IS NULL"},
			wantParams:      []any{"block-1", 25, 50},
		},
		{
			name: "track image present artist image absent with limit only",
			opts: &PlaylistOptions{
				BlockID:     "block-1",
				TrackImage:  new(true),
				ArtistImage: new(false),
				Limit:       25,
			},
			wantContains: []string{
				"AND t.picture IS NOT NULL",
				"AND a.picture IS NULL",
				"LIMIT $2",
			},
			wantNotContains: []string{"AND t.picture IS NULL", "AND a.picture IS NOT NULL", " OFFSET "},
			wantParams:      []any{"block-1", 25},
		},
		{
			name:         "sort by duration",
			opts:         &PlaylistOptions{BlockID: "block-1", SortBy: "duration"},
			wantContains: []string{"ORDER BY COALESCE(t.knownlength, 0)"},
			wantParams:   []any{"block-1"},
		},
		{
			name:            "sort by is allow-listed and falls back to start time",
			opts:            &PlaylistOptions{BlockID: "block-1", SortBy: "artist; DROP TABLE track", SortDesc: true},
			wantContains:    []string{"ORDER BY pi.startdatetime DESC"},
			wantNotContains: []string{"DROP"},
			wantParams:      []any{"block-1"},
		},
		{name: "missing block id", opts: &PlaylistOptions{}, wantErr: true},
		{name: "invalid schema", schema: "bad schema", opts: &PlaylistOptions{BlockID: "block-1"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema := tt.schema
			if schema == "" {
				schema = "aeron"
			}
			query, params, err := BuildPlaylistQuery(schema, tt.opts)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("BuildPlaylistQuery error = nil, want error; query: %s", query)
				}
				return
			}
			if err != nil {
				t.Fatalf("BuildPlaylistQuery: %v", err)
			}

			for _, want := range tt.wantContains {
				if !strings.Contains(query, want) {
					t.Errorf("query missing %q:\n%s", want, query)
				}
			}
			for _, notWant := range tt.wantNotContains {
				if strings.Contains(query, notWant) {
					t.Errorf("query contains %q:\n%s", notWant, query)
				}
			}
			if !reflect.DeepEqual(params, tt.wantParams) {
				t.Errorf("params = %v, want %v", params, tt.wantParams)
			}
		})
	}
}
