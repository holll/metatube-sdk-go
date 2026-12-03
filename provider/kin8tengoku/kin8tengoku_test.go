package kin8tengoku

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/provider/internal/testkit"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKIN8DetailKeepsPublishedMetadata(t *testing.T) {
	const homepage = "https://www.kin8tengoku.com/movie/0123"
	const html = `<meta property="og:image" content="/published.jpg">` +
		`<meta property="og:video" content="/published.mp4">` +
		`<div class="Movie_Detail_title-img__fixture"><img alt="HTML title"></div>`
	flight := func(payload string) string {
		data, err := json.Marshal(payload + "\n")
		require.NoError(t, err)
		return `<script>self.__next_f.push([1,` + string(data) + `])</script>`
	}
	for _, tc := range []struct {
		name, script, wantTitle string
		wantReviews             int
	}{
		{"malformed Flight", `<script>self.__next_f.push(</script>`, "HTML title", 0},
		{"wrong movie", flight(`0:{"movie_id":"9999","movie_seq":9,"name_utf8":"Unrelated"}`), "HTML title", 0},
		{"same movie", flight(`0:[{"movie_id":"9999","movie_seq":9,"name_utf8":"Unrelated","detail":{"duration":999}},{"movie_id":"123","movie_seq":4,"name_utf8":"Flight title"}]`), "Flight title", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := New()
			reviews := 0
			p.ClonedCollector().WithTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				body := html + tc.script
				if r.URL.String() != homepage {
					assert.Equal(t, "/api/v1/movie/4/review", r.URL.Path)
					body = `{"avgRating":4.5}`
					reviews++
				}
				return &http.Response{
					Request: r, StatusCode: http.StatusOK,
					Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
					Body:   io.NopCloser(strings.NewReader(body)),
				}, nil
			}))
			info, err := p.GetMovieInfoByURL(homepage)
			require.NoError(t, err)
			require.True(t, info.IsValid())
			assert.Equal(t, tc.wantTitle, info.Title)
			assert.Equal(t, "https://www.kin8tengoku.com/published.jpg", info.CoverURL)
			assert.Equal(t, info.CoverURL, info.ThumbURL)
			assert.Equal(t, "https://www.kin8tengoku.com/published.mp4", info.PreviewVideoURL)
			assert.Equal(t, tc.wantReviews, reviews)
		})
	}
}

func TestKIN8_GetMovieInfoByID(t *testing.T) {
	testkit.Test(t, New, []string{
		"3604",
		"3556",
		"3580",
		"3521",
		"3587",
		"1045",
		"3591",
		"3421",
		"3600",
		"2508",
		"1662",
	})
}

func TestKIN8_GetMovieReviewsByID(t *testing.T) {
	testkit.Test(t, New, []string{
		"3604",
		"3556",
		"4054",
	})
}
