package sys

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/cache"
)

// eolDebianPage is a trimmed endoflife.date page for Debian: the
// cycles the app supports, one cycle without a date, and a cycle
// that ended.
const eolDebianPage = `{"result":{"releases":[
 {"name":"13","eolFrom":"2030-06-30"},
 {"name":"12","eolFrom":"2028-06-30"},
 {"name":"11","eolFrom":"2026-08-31"},
 {"name":"10","eolFrom":null}
]}}`

// eolUbuntuPage is a trimmed endoflife.date page for Ubuntu.
const eolUbuntuPage = `{"result":{"releases":[
 {"name":"26.04","eolFrom":"2031-05-29"},
 {"name":"22.04","eolFrom":"2027-06-01"}
]}}`

func TestParseEOLReleases(t *testing.T) {
	releases := ParseEOLReleases(eolDebianPage)
	want := []EOLRelease{
		{Name: "13", EOLFrom: "2030-06-30"},
		{Name: "12", EOLFrom: "2028-06-30"},
		{Name: "11", EOLFrom: "2026-08-31"},
	}
	if !slices.Equal(releases, want) {
		t.Errorf("releases = %+v, want %+v", releases, want)
	}

	// Broken input gives no releases, never a panic.
	for name, body := range map[string]string{
		"broken json": "{not json",
		"empty body":  "",
		"null result": `{"result":null}`,
	} {
		if got := ParseEOLReleases(body); got != nil {
			t.Errorf("%s: releases = %v, want none", name, got)
		}
	}
}

func TestEOLFromReleases(t *testing.T) {
	releases := ParseEOLReleases(eolUbuntuPage)

	date, ok := eolFromReleases(releases, "26.04")
	if !ok || !date.Equal(time.Date(2031, time.May, 29, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("26.04 date = %v, ok = %v", date, ok)
	}

	// A version that is not on the page is unknown.
	if _, ok := eolFromReleases(releases, "21.04"); ok {
		t.Error("a missing version should be unknown")
	}

	// A broken date counts as unknown, never fatal.
	broken := []EOLRelease{{Name: "9", EOLFrom: "not-a-date"}}
	if _, ok := eolFromReleases(broken, "9"); ok {
		t.Error("a broken date should be unknown")
	}

	// An empty list tells nothing.
	if _, ok := eolFromReleases(nil, "12"); ok {
		t.Error("no releases should give no date")
	}
}

// fakeFetcher answers every fetch from canned values and counts the
// calls, so a test can tell a cache hit from a network read.
type fakeFetcher struct {
	body  string
	err   error
	calls []string
}

// Fetch implements Fetcher.
func (f *fakeFetcher) Fetch(ctx context.Context, url string) (string, error) {
	f.calls = append(f.calls, url)
	if f.err != nil {
		return "", f.err
	}
	return f.body, nil
}

// eolNow is the frozen clock of the EOL source tests.
var eolNow = time.Date(2026, time.November, 23, 12, 0, 0, 0, time.UTC)

// testEOLSource returns a source with a frozen clock and the default
// cache life.
func testEOLSource(fetch Fetcher, store *cache.Store) EOLSource {
	return EOLSource{
		Fetch: fetch,
		Cache: store,
		Now:   func() time.Time { return eolNow },
		TTL:   eolCacheEvery,
	}
}

func TestEOLSourceFreshCache(t *testing.T) {
	store := cache.New(filepath.Join(t.TempDir(), "eol.json"))
	if err := store.Put("debian", cache.Entry{FetchedAt: eolNow.Add(-time.Hour), Body: eolDebianPage}); err != nil {
		t.Fatal(err)
	}
	fetch := &fakeFetcher{body: eolDebianPage}
	source := testEOLSource(fetch, store)

	date, ok := source.Lookup(context.Background(), "debian", "12")
	if !ok || !date.Equal(time.Date(2028, time.June, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date = %v, ok = %v", date, ok)
	}
	if len(fetch.calls) != 0 {
		t.Errorf("a fresh cache still fetched: %v", fetch.calls)
	}
}

func TestEOLSourceFetchesWhenStale(t *testing.T) {
	store := cache.New(filepath.Join(t.TempDir(), "eol.json"))
	stale := eolNow.Add(-eolCacheEvery - time.Minute)
	if err := store.Put("debian", cache.Entry{FetchedAt: stale, Body: eolDebianPage}); err != nil {
		t.Fatal(err)
	}
	fetch := &fakeFetcher{body: eolUbuntuPage}
	source := testEOLSource(fetch, store)

	// A stale debian page refetches; the answer comes from the new
	// body and the cache takes it.
	_, ok := source.Lookup(context.Background(), "debian", "12")
	if ok {
		t.Error("the fresh page holds no debian 12, so the answer should turn unknown")
	}
	if len(fetch.calls) != 1 {
		t.Fatalf("fetch calls = %v, want one", fetch.calls)
	}
	entry, cached := store.Get("debian")
	if !cached || !entry.FetchedAt.Equal(eolNow) || entry.Body != eolUbuntuPage {
		t.Errorf("cached entry = %+v, want the fresh page at the frozen now", entry)
	}
}

func TestEOLSourceStaleSurvivesFetchError(t *testing.T) {
	store := cache.New(filepath.Join(t.TempDir(), "eol.json"))
	stale := eolNow.Add(-eolCacheEvery - time.Minute)
	if err := store.Put("ubuntu", cache.Entry{FetchedAt: stale, Body: eolUbuntuPage}); err != nil {
		t.Fatal(err)
	}
	fetch := &fakeFetcher{err: errors.New("no network")}
	source := testEOLSource(fetch, store)

	// The fetch fails, so the stale page answers: its dates are fixed
	// days, they do not rot.
	date, ok := source.Lookup(context.Background(), "ubuntu", "22.04")
	if !ok || !date.Equal(time.Date(2027, time.June, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date = %v, ok = %v, want the stale answer", date, ok)
	}
	if len(fetch.calls) != 1 {
		t.Errorf("fetch calls = %v, want one try", fetch.calls)
	}
}

func TestEOLSourceNoCacheNoNetwork(t *testing.T) {
	store := cache.New(filepath.Join(t.TempDir(), "eol.json"))
	fetch := &fakeFetcher{err: errors.New("no network")}
	source := testEOLSource(fetch, store)

	if _, ok := source.Lookup(context.Background(), "ubuntu", "26.04"); ok {
		t.Error("no cache and no network should give no date")
	}
}

func TestEOLSourceUnknownDistro(t *testing.T) {
	store := cache.New(filepath.Join(t.TempDir(), "eol.json"))
	fetch := &fakeFetcher{body: eolDebianPage}
	source := testEOLSource(fetch, store)

	// A distro without a product page never hits the network, and an
	// empty version id says nothing.
	for _, c := range [][2]string{
		{"arch", "rolling"}, {"fedora", "39"}, {"", "12"}, {"debian", ""},
	} {
		if _, ok := source.Lookup(context.Background(), c[0], c[1]); ok {
			t.Errorf("lookup %v should be unknown", c)
		}
	}
	if len(fetch.calls) != 0 {
		t.Errorf("unknown inputs fetched: %v", fetch.calls)
	}
}

func TestEOLSourceCachesUnknownVersion(t *testing.T) {
	store := cache.New(filepath.Join(t.TempDir(), "eol.json"))
	fetch := &fakeFetcher{body: eolDebianPage}
	source := testEOLSource(fetch, store)

	// A version missing from a fresh page is unknown, but the page is
	// cached: the next lookups need no network.
	if _, ok := source.Lookup(context.Background(), "debian", "99"); ok {
		t.Error("an unknown version should give no date")
	}
	entry, cached := store.Get("debian")
	if !cached || entry.Body != eolDebianPage {
		t.Errorf("the fetched page was not cached: %+v", entry)
	}

	// The next lookup for the same missing version stays cache-served.
	if _, ok := source.Lookup(context.Background(), "debian", "99"); ok {
		t.Error("an unknown version should stay unknown")
	}
	if len(fetch.calls) != 1 {
		t.Errorf("fetch calls = %v, want one", fetch.calls)
	}
}

func TestNewEOLSourceDefaults(t *testing.T) {
	source := NewEOLSource(&fakeFetcher{}, cache.New(""))
	if source.TTL != eolCacheEvery {
		t.Errorf("TTL = %v, want the default cache life", source.TTL)
	}
	if source.Now == nil {
		t.Error("the source should carry a clock")
	}
}
