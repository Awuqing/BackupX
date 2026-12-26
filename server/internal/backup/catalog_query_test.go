package backup

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestCatalogSearchBeforePagination(t *testing.T) {
	items := make([]ManifestEntry, 12010)
	for i := range items {
		items[i] = ManifestEntry{Path: fmt.Sprintf("docs/data/%05d.txt", i), Size: int64(i / 2)}
	}
	items = append(items, ManifestEntry{Path: "docs/Z/你好.TXT"}, ManifestEntry{Path: "docsz/你好.txt"}, ManifestEntry{Path: "docs/a"})
	catalog := testCatalog(t, items...)
	for _, tc := range []struct {
		query       CatalogQuery
		path        string
		total, page int
	}{
		{CatalogQuery{Directory: "docs"}, "docs/Z", 3, 1},
		{CatalogQuery{Directory: "docs", Keyword: "你好.txt"}, "docs/Z/你好.TXT", 1, 1},
		{CatalogQuery{Directory: "docs", Keyword: "data/12009"}, "docs/data/12009.txt", 1, 1},
		{CatalogQuery{Directory: "docs/data", Page: 1999, PageSize: 10}, "docs/data/12000.txt", 12010, 1201},
		{CatalogQuery{Directory: "docs", Order: "size", Kind: "file", PageSize: 1, Page: 2}, "docs/data/12009.txt", 12012, 2},
	} {
		got, err := catalog.Browse(t.Context(), tc.query, nil)
		if err != nil || got.Total != tc.total || got.Page != tc.page || len(got.Entries) == 0 || got.Entries[0].Path != tc.path || len(got.Entries) > got.PageSize {
			t.Errorf("%+v: %+v, %v", tc.query, got, err)
		}
	}
}

func TestCatalogComparisonScope(t *testing.T) {
	before := testCatalog(t, ManifestEntry{Path: "root/dir", IsDir: true, ModTimeNs: 10},
		ManifestEntry{Path: "root/dir/removed"}, ManifestEntry{Path: "root/mode", Mode: 0o600},
		ManifestEntry{Path: "root/time", ModTimeNs: 1}, ManifestEntry{Path: "root/type"}, ManifestEntry{Path: "root2/other"})
	after := testCatalog(t, ManifestEntry{Path: "root/dir", IsDir: true, ModTimeNs: 20},
		ManifestEntry{Path: "root/dir/added"}, ManifestEntry{Path: "root/mode", Mode: 0o644},
		ManifestEntry{Path: "root/time", ModTimeNs: 2}, ManifestEntry{Path: "root/type", IsDir: true})
	page, err := after.Browse(t.Context(), CatalogQuery{Directory: "root", Change: "changed"}, before)
	if err != nil || page.Total != 5 || *page.Changes != (CatalogCounts{Added: 1, Removed: 1, Modified: 3, Unchanged: 1}) {
		t.Fatalf("comparison: %+v, %v", page, err)
	}
	if page.Entries[0].Change != "added" || page.Entries[1].Change != "removed" || page.Entries[1].Path != "root/dir/removed" ||
		page.Entries[2].Previous.Mode != 0o600 || page.Entries[3].Previous.ModifiedAt.UnixNano() != 1 || page.Entries[4].Previous.IsDir {
		t.Fatalf("comparison rows: %+v", page.Entries)
	}
	page, err = after.Browse(t.Context(), CatalogQuery{Directory: "root", Kind: "file", Change: "removed"}, before)
	if err != nil || page.Total != 1 || page.Changes.Modified != 2 || page.Changes.Added != 1 {
		t.Fatalf("filter: %+v, %v", page, err)
	}
	page, err = after.Browse(t.Context(), CatalogQuery{Change: "changed"}, after)
	if err != nil || page.Total != 0 || page.Entries == nil || page.Changes.Unchanged != 6 {
		t.Fatalf("identical: %+v, %v", page, err)
	}
}

func TestCatalogRejectsInvalidQueries(t *testing.T) {
	catalog := testCatalog(t, ManifestEntry{Path: "a"})
	for _, query := range []CatalogQuery{{Page: -1}, {PageSize: 201}, {Directory: "../"}, {Kind: "bad"}, {Order: "bad"}, {Change: "removed"}} {
		if _, err := catalog.Browse(t.Context(), query, nil); !errors.Is(err, ErrCatalogQuery) {
			t.Errorf("accepted %+v: %v", query, err)
		}
	}
	if _, err := catalog.Browse(t.Context(), CatalogQuery{Directory: "a"}, nil); !errors.Is(err, ErrCatalogPath) {
		t.Errorf("file as directory: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := catalog.Browse(ctx, CatalogQuery{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancellation: %v", err)
	}
}

func TestCatalogOpensSingleFolderOnlyOnRequest(t *testing.T) {
	child := ManifestEntry{Path: "site/readme"}
	for _, tc := range []struct {
		name   string
		items  []ManifestEntry
		query  CatalogQuery
		folder string
	}{
		{"direct", []ManifestEntry{child}, CatalogQuery{OpenSingleRoot: true}, "site"},
		{"back to root", []ManifestEntry{child}, CatalogQuery{}, ""},
		{"several sources", []ManifestEntry{child, {Path: "docs/other"}}, CatalogQuery{OpenSingleRoot: true}, ""},
		{"file and folder", []ManifestEntry{child, {Path: "docs"}}, CatalogQuery{OpenSingleRoot: true}, ""},
		{"empty folder", []ManifestEntry{{Path: "site", IsDir: true}}, CatalogQuery{OpenSingleRoot: true}, ""},
		{"cross-folder search", []ManifestEntry{child}, CatalogQuery{OpenSingleRoot: true, Keyword: "site/"}, ""},
	} {
		result, err := testCatalog(t, tc.items...).Browse(t.Context(), tc.query, nil)
		if err != nil || result.Directory.Path != tc.folder || result.Total < 1 {
			t.Errorf("%s: %+v, %v", tc.name, result, err)
		}
	}
}

func BenchmarkCatalogHistoryPreview(b *testing.B) {
	items := make([]ManifestEntry, 100000)
	for i := range items {
		items[i] = ManifestEntry{Path: fmt.Sprintf("site/docs/%06d.pdf", i)}
	}
	catalog, err := NewFileCatalog(b.Context(), Manifest{Entries: items})
	if err != nil {
		b.Fatal(err)
	}
	query := CatalogQuery{Keyword: ".pdf", PageSize: 3}
	b.ReportAllocs()
	for b.Loop() {
		result, err := catalog.Browse(b.Context(), query, nil)
		if err != nil || result.Total != len(items) || len(result.Entries) != 3 {
			b.Fatalf("unexpected result: %v, %v", result, err)
		}
	}
}

func TestCatalogPagesMatchCompleteOrder(t *testing.T) {
	items := make([]ManifestEntry, 97)
	for i := range items {
		items[i] = ManifestEntry{Path: fmt.Sprintf("root/%03d", i), Size: int64(i % 9), ModTimeNs: int64(i % 5)}
	}
	current, old := testCatalog(t, items[13:]...), testCatalog(t, items[:80]...)
	for _, order := range []string{"path", "size", "modified"} {
		query := CatalogQuery{Directory: "root", Order: order, PageSize: 200}
		all, err := current.Browse(t.Context(), query, old)
		if err != nil || all.Total != len(items) {
			t.Fatalf("full result: %+v, %v", all, err)
		}
		query.PageSize = 7
		for offset := 0; offset < all.Total; offset += query.PageSize {
			query.Page++
			page, err := current.Browse(t.Context(), query, old)
			if err != nil || page.Total != all.Total || len(page.Entries) != min(query.PageSize, all.Total-offset) || *page.Changes != *all.Changes {
				t.Fatalf("partial result: %+v, %v", page, err)
			}
			for i, entry := range page.Entries {
				if entry != all.Entries[offset+i] {
					t.Fatalf("%s page %d: %q != %q", order, query.Page, entry.Path, all.Entries[offset+i].Path)
				}
			}
		}
	}
}

func TestCatalogPageBoundsWithFewMatches(t *testing.T) {
	catalog := testCatalog(t, ManifestEntry{Path: "entry.txt"})
	for _, keyword := range []string{"entry", "missing"} {
		q := CatalogQuery{Page: 100000000, PageSize: 200, Keyword: keyword}
		page, err := catalog.Browse(t.Context(), q, nil)
		if err != nil || page.Entries == nil || page.Page != 1 || page.PageSize != 200 {
			t.Fatalf("query %+v: %+v %v", q, page, err)
		}
		if keyword == "missing" && page.Total != 0 || keyword == "entry" && page.Total != 1 {
			t.Fatalf("wrong total for %s: %+v", keyword, page)
		}
	}
}
