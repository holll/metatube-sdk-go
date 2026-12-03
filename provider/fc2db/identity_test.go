package fc2db

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/provider"
)

type identityTransport func(*http.Request) (*http.Response, error)

func (f identityTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDetailIdentityAndPublishedCover(t *testing.T) {
	const (
		requested = "4922101"
		other     = "4974437"
		cover     = "https://fc2db.net/wp-content/fixture.jpg"
	)
	for _, tc := range []struct {
		name, headingID, productID, redirectID string
	}{
		{"same ID", requested, requested, ""},
		{"other heading ID", other, requested, ""},
		{"other product ID", requested, other, ""},
		{"other final URL", requested, requested, other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := New()
			previewVisits := 0
			p.ClonedCollector().WithTransport(identityTransport(func(r *http.Request) (*http.Response, error) {
				resp := &http.Response{Request: r, Header: make(http.Header)}
				var body string
				switch r.URL.String() {
				case fmt.Sprintf(movieURL, requested):
					if tc.redirectID != "" {
						resp.StatusCode = http.StatusFound
						resp.Header.Set("Location", fmt.Sprintf(movieURL, tc.redirectID))
						break
					}
					fallthrough
				case fmt.Sprintf(movieURL, other):
					resp.StatusCode = http.StatusOK
					resp.Header.Set("Content-Type", "text/html; charset=utf-8")
					body = fmt.Sprintf(`<meta property="og:image" content="%s"><h1>[FC2-PPV-%s] Fixture</h1><dl class="grid"><dt>商品ID</dt><dd>FC2_PPV_%s</dd></dl>`, cover, tc.headingID, tc.productID)
				case fmt.Sprintf(sampleAPIURL, requested):
					previewVisits++
					resp.StatusCode = http.StatusOK
					resp.Header.Set("Content-Type", "application/json")
					body = `{"code":200,"poster_image_path":"https://images.example.invalid/fixture.jpg"}`
				default:
					return nil, fmt.Errorf("unexpected URL: %s", r.URL)
				}
				resp.Body = io.NopCloser(strings.NewReader(body))
				return resp, nil
			}))

			info, err := p.GetMovieInfoByURL(fmt.Sprintf(movieURL, requested))
			if tc.headingID != requested || tc.productID != requested || tc.redirectID != "" {
				require.ErrorIs(t, err, provider.ErrIncompleteMetadata)
				require.Nil(t, info)
				require.Zero(t, previewVisits)
				return
			}
			require.NoError(t, err)
			require.True(t, info.IsValid())
			require.Equal(t, requested, info.ID)
			require.Equal(t, "FC2-"+requested, info.Number)
			require.Equal(t, cover, info.CoverURL)
			require.Equal(t, 1, previewVisits)
			require.Equal(t, []string{"https://images.example.invalid/fixture.jpg"}, []string(info.PreviewImages))
		})
	}
}

func TestNumberedSearchOnlyIgnoresNotFound(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			p := New()
			p.ClonedCollector().WithTransport(identityTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
			}))
			results, err := p.SearchMovie("FC2-PPV-4922101")
			require.Empty(t, results)
			if status == http.StatusNotFound {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, http.StatusText(status))
			}
		})
	}
}
