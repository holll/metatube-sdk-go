package jav321

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type redirectTransport func(*http.Request) (*http.Response, error)

func (f redirectTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSearchRedirectIsolation(t *testing.T) {
	p := New()
	p.search.ClonedCollector().WithTransport(redirectTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.String() != searchURL {
			return nil, fmt.Errorf("unexpected search request: %s %s", r.Method, r.URL)
		}
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"/video/alias"}, "Set-Cookie": {"session=test; Path=/"}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	}))
	p.ClonedCollector().WithTransport(redirectTransport(func(r *http.Request) (*http.Response, error) {
		if cookie, err := r.Cookie("session"); err != nil || cookie.Value != "test" {
			return nil, fmt.Errorf("detail request lost search session: %v", err)
		}
		resp := &http.Response{Request: r, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}}
		switch r.URL.Path {
		case "/video/alias":
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", "/video/canonical")
			resp.Body = io.NopCloser(strings.NewReader(""))
		case "/video/canonical":
			resp.StatusCode = http.StatusOK
			resp.Body = io.NopCloser(strings.NewReader(`<div class="panel-heading"><h3>Fixture</h3></div><b>品番</b>:TEST-001`))
		default:
			return nil, fmt.Errorf("unexpected detail request: %s", r.URL)
		}
		return resp, nil
	}))

	results, err := p.SearchMovie("TEST-001")
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, "TEST-001", results[0].Number)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if results, err := p.SearchMovie("TEST-001"); err != nil || len(results) != 1 || results[0].Number != "TEST-001" {
				t.Errorf("concurrent search: %v, %v", results, err)
			}
		})
		wg.Go(func() {
			if info, err := p.GetMovieInfoByID("alias"); err != nil || info.Number != "TEST-001" {
				t.Errorf("concurrent detail: %v, %v", info, err)
			}
		})
	}
	wg.Wait()
}
