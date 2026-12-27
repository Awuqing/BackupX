package backup

import (
	"context"
	"errors"
	"math"
	"testing"
)

func testCatalog(t *testing.T, items ...ManifestEntry) *FileCatalog {
	t.Helper()
	catalog, err := NewFileCatalog(t.Context(), Manifest{Entries: items})
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestFileCatalogDirectoryTotalsAndSelection(t *testing.T) {
	catalog := testCatalog(t,
		ManifestEntry{Path: "docs/计划/ a ", Size: 8, ModTimeNs: 12, Mode: 0o600},
		ManifestEntry{Path: "docs/计划", IsDir: true, Size: 4096},
		ManifestEntry{Path: "docs/计划表", Size: 5},
		ManifestEntry{Path: "docs/empty/sub", IsDir: true},
		ManifestEntry{Path: "docs2/index", Size: 2},
	)
	if root := catalog.Lookup(""); root.Size != 15 || root.Files != 3 {
		t.Fatalf("root: %+v", root)
	}
	if dir := catalog.Lookup("docs"); dir.Size != 13 || dir.Files != 2 || !dir.IsDir || dir.ModifiedAt != nil {
		t.Fatalf("implicit parent: %+v", dir)
	}
	if dir := catalog.Lookup("docs/empty"); dir == nil || !dir.IsDir || dir.Size != 0 || dir.Files != 0 {
		t.Fatalf("empty directory: %+v", dir)
	}
	if item := catalog.Lookup("docs/计划/ a "); item.Mode != 0o600 || item.ModifiedAt.UnixNano() != 12 {
		t.Fatalf("file: %+v", item)
	}
	got, err := catalog.Selection([]string{"docs/计划/ a ", "docs2", "docs/计划", "docs/计划", "docs/计划表"})
	if err != nil || len(got) != 3 || got[0].Path != "docs2" || got[1].Path != "docs/计划" || got[1].Size != 8 || got[2].Path != "docs/计划表" {
		t.Fatalf("selection: %+v, %v", got, err)
	}
	for _, name := range []string{"", ".", "docs/计划/ a", "docs/missing", "../docs"} {
		if _, err := catalog.Selection([]string{"docs", name}); !errors.Is(err, ErrCatalogPath) {
			t.Errorf("accepted %q: %v", name, err)
		}
	}
}

func TestFileCatalogRejectsAmbiguousEntries(t *testing.T) {
	for _, entries := range [][]ManifestEntry{
		{{Path: "a"}, {Path: "a"}},
		{{Path: "a/b"}, {Path: "a"}},
		{{Path: "a/../b"}},
		{{Path: "."}},
		{{Path: "a\x00"}},
		{{Path: "a", Size: -1}},
		{{Path: "a", LinkTarget: "../outside"}},
		{{Path: "a", IsDir: true, LinkTarget: "other"}},
		{{Path: "a", Size: math.MaxInt64}, {Path: "b", Size: 1}},
	} {
		if _, err := NewFileCatalog(t.Context(), Manifest{Entries: entries}); !errors.Is(err, ErrInvalidManifest) {
			t.Errorf("accepted %+v: %v", entries, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewFileCatalog(ctx, Manifest{Entries: []ManifestEntry{{Path: "file"}}}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancellation: %v", err)
	}
}

func TestFileCatalogDistinguishesLinksFromFiles(t *testing.T) {
	file := ManifestEntry{Path: "site/v2", Size: 9}
	link := ManifestEntry{Path: "site/latest", Size: 2, LinkTarget: "v2"}
	current := testCatalog(t, file, link)
	link.LinkTarget = "v1"
	old := testCatalog(t, file, link)
	page, err := current.Browse(t.Context(), CatalogQuery{Kind: "link", Change: "modified"}, old)
	if err != nil || page.Total != 1 || page.Entries[0].LinkTarget != "v2" || page.Entries[0].Previous.LinkTarget != "v1" {
		t.Fatalf("link change: %+v, %v", page, err)
	}
	files, err := current.Browse(t.Context(), CatalogQuery{Kind: "file"}, nil)
	if err != nil || files.Total != 1 || files.Entries[0].Path != file.Path {
		t.Fatalf("regular files: %+v, %v", files, err)
	}
}

func TestFileCatalogExactNameKeepsHistorySelectionUnambiguous(t *testing.T) {
	catalog := testCatalog(t,
		ManifestEntry{Path: "site/a/Config"},
		ManifestEntry{Path: "site/a/config"},
		ManifestEntry{Path: "site/a/config "},
		ManifestEntry{Path: "site/a/config.bak"},
		ManifestEntry{Path: "site/a/more/config"},
	)
	query := CatalogQuery{Directory: "site/a", Keyword: "config", ExactName: true}
	page, err := catalog.Browse(t.Context(), query, nil)
	if err != nil || page.Total != 1 || page.Entries[0].Path != "site/a/config" {
		t.Fatalf("exact path: %+v %v", page, err)
	}
	empty := testCatalog(t, ManifestEntry{Path: "site/a", IsDir: true})
	page, err = empty.Browse(t.Context(), query, catalog)
	if err != nil || page.Total != 1 || page.Entries[0].Change != "removed" {
		t.Fatalf("removed: %+v %v", page, err)
	}
	query.Keyword = "more/config"
	if _, err := catalog.Browse(t.Context(), query, nil); !errors.Is(err, ErrCatalogQuery) {
		t.Fatalf("non-local name: %v", err)
	}
	query.Keyword, query.ExactName = "config", false
	if page, err := catalog.Browse(t.Context(), query, nil); err != nil || page.Total != 5 {
		t.Fatalf("keyword: %+v %v", page, err)
	}
}
