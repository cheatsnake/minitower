package sys

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// fetchLimit is the most bytes one read may take from a server, so a
// broken server cannot fill the memory.
const fetchLimit = 1 << 20 // 1 MiB

// Fetcher reads a URL and returns its body. It mirrors Runner for
// reads that do not come from a local command.
type Fetcher interface {
	Fetch(ctx context.Context, url string) (string, error)
}

// OSFetcher reads URLs over HTTP. One read stops after the timeout.
type OSFetcher struct {
	client *http.Client
}

// NewOSFetcher returns a fetcher that stops after timeout.
func NewOSFetcher(timeout time.Duration) *OSFetcher {
	return &OSFetcher{client: &http.Client{Timeout: timeout}}
}

// Fetch implements Fetcher.
func (f *OSFetcher) Fetch(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("build request for %s: %w", url, err)
	}
	req.Header.Set("User-Agent", "minitower")
	resp, err := f.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("fetch %s: status %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchLimit))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", url, err)
	}
	return string(body), nil
}
