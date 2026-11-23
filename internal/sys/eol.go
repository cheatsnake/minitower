package sys

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/cache"
)

// EOLAPI is the base URL of the endoflife.date product API. One page
// per distro lists its release cycles, so the app never ships its own
// copy of the dates.
const EOLAPI = "https://endoflife.date/api/v1/products/"

// eolCacheEvery is how long one fetched product page stays fresh.
// The dates on a page are fixed, and new entries appear only when a
// new distro version comes out, so one read per week per distro is
// plenty.
const eolCacheEvery = 7 * 24 * time.Hour

// eolProducts are the distro ids of os-release that the API knows
// under the same name. Any other id has no page: no fetch, and the
// screen shows no support warning.
var eolProducts = map[string]bool{
	"debian": true,
	"ubuntu": true,
}

// EOLResolver resolves the support end day of a distro version.
type EOLResolver interface {
	Lookup(ctx context.Context, product, versionID string) (time.Time, bool)
}

// EOLRelease is one release cycle of a product page.
type EOLRelease struct {
	Name    string // the cycle name: "12" for Debian 12, "26.04" for Ubuntu 26.04
	EOLFrom string // the day the stock updates stop: "2028-06-30"
}

// eolPage is the part of a product page the app reads. The support
// end day can be missing (null), so it comes in as a pointer.
type eolPage struct {
	Result struct {
		Releases []struct {
			Name    string  `json:"name"`
			EOLFrom *string `json:"eolFrom"`
		} `json:"releases"`
	} `json:"result"`
}

// ParseEOLReleases parses one endoflife.date product page. For
// Debian the support end is the end of LTS support, for Ubuntu the
// end of standard support: both sit in the eolFrom field. Broken
// input gives no releases, never a panic: the caller then shows no
// date. Cycles without a date are skipped.
func ParseEOLReleases(body string) []EOLRelease {
	var page eolPage
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		return nil
	}
	var releases []EOLRelease
	for _, release := range page.Result.Releases {
		if release.Name == "" || release.EOLFrom == nil || *release.EOLFrom == "" {
			continue
		}
		releases = append(releases, EOLRelease{Name: release.Name, EOLFrom: *release.EOLFrom})
	}
	return releases
}

// eolFromReleases returns the support end of one version. A version
// that is not in the releases, or a broken date, counts as unknown.
func eolFromReleases(releases []EOLRelease, versionID string) (time.Time, bool) {
	for _, release := range releases {
		if release.Name != versionID {
			continue
		}
		date, err := time.Parse("2006-01-02", release.EOLFrom)
		if err != nil {
			return time.Time{}, false
		}
		return date, true
	}
	return time.Time{}, false
}

// EOLSource resolves support end days from the endoflife.date API.
// The product pages sit in a file cache, so a fresh page costs no
// network read, and a stale page still answers when the fetch fails:
// its dates are fixed days, they do not rot.
type EOLSource struct {
	Fetch Fetcher
	Cache *cache.Store
	Now   func() time.Time // the clock, injected for tests
	TTL   time.Duration    // how long one cached page stays fresh
}

// NewEOLSource returns an EOLSource with the default cache life.
func NewEOLSource(fetch Fetcher, store *cache.Store) EOLSource {
	return EOLSource{
		Fetch: fetch,
		Cache: store,
		Now:   time.Now,
		TTL:   eolCacheEvery,
	}
}

// Lookup returns the support end day of one distro version. ok is
// false when the day is unknown: the distro has no page on the API,
// the version is not on the page, or the fetch failed with no cached
// page to fall back on.
func (s EOLSource) Lookup(ctx context.Context, product, versionID string) (time.Time, bool) {
	if !eolProducts[product] || versionID == "" {
		return time.Time{}, false
	}
	entry, cached := s.Cache.Get(product)
	if cached && s.Now().Sub(entry.FetchedAt) < s.TTL {
		return eolFromReleases(ParseEOLReleases(entry.Body), versionID)
	}
	body, err := s.Fetch.Fetch(ctx, EOLAPI+product)
	if err == nil {
		// Cache the page whatever it holds: a version missing from a
		// fresh page is missing from a stale one too. A failed cache
		// write only costs a new fetch later.
		_ = s.Cache.Put(product, cache.Entry{FetchedAt: s.Now(), Body: body})
		return eolFromReleases(ParseEOLReleases(body), versionID)
	}
	// The fetch failed: a stale page is still true, its dates are
	// fixed days.
	if cached {
		return eolFromReleases(ParseEOLReleases(entry.Body), versionID)
	}
	return time.Time{}, false
}
