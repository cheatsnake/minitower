package sys

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOSFetcherReadsBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "minitower" {
			t.Error("the request should say who fetches")
		}
		fmt.Fprint(w, "release data")
	}))
	defer srv.Close()

	got, err := NewOSFetcher(time.Second).Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got != "release data" {
		t.Errorf("body = %q", got)
	}
}

func TestOSFetcherStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no such product", http.StatusNotFound)
	}))
	defer srv.Close()

	if _, err := NewOSFetcher(time.Second).Fetch(context.Background(), srv.URL); err == nil {
		t.Error("a 404 answer should error")
	}
}

func TestOSFetcherTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		fmt.Fprint(w, "late")
	}))
	defer srv.Close()

	_, err := NewOSFetcher(20*time.Millisecond).Fetch(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("a slow server should hit the timeout")
	}
}

func TestOSFetcherBadURL(t *testing.T) {
	if _, err := NewOSFetcher(time.Second).Fetch(context.Background(), "not-a-url"); err == nil {
		t.Error("a broken URL should error before any network use")
	}
}
