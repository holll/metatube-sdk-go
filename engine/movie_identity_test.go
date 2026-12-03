package engine

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/database"
	"github.com/metatube-community/metatube-sdk-go/model"
	"github.com/metatube-community/metatube-sdk-go/provider/fc2db"
	"github.com/metatube-community/metatube-sdk-go/provider/javbus"
)

type movieIdentityTransport func(*http.Request) (*http.Response, error)

func (f movieIdentityTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGetMovieInfoByURLRefreshesWrongCachedIdentity(t *testing.T) {
	for _, tc := range []struct {
		provider, id, homepage, number, cachedHomepage, cachedNumber, html string
	}{
		{
			javbus.Name, "ABC-123", "https://www.javbus.com/ja/ABC-123", "ABC-123",
			"https://www.javbus.com/ja/ABC-123", "XYZ-999",
			`<a class="bigImage"><img src="/test.jpg" title="Fixture"></a><div class="col-md-3 info"><p><span>品番:</span><span>ABC-123</span></p></div>`,
		},
		{
			fc2db.Name, "4974437", "https://fc2db.net/work/4974437/", "FC2-4974437",
			"https://fc2db.net/work/4922101/", "FC2-4974437",
			`<meta property="og:image" content="/test.jpg"><h1>[FC2-PPV-4974437] Fixture</h1>`,
		},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			db, err := database.Open(&database.Config{DSN: filepath.Join(t.TempDir(), "cache.db")})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			e := New(db)
			require.NoError(t, e.DBAutoMigrate(true))
			require.NoError(t, db.Create(&model.MovieInfo{
				ID: tc.id, Provider: tc.provider, Number: tc.cachedNumber,
				Homepage: tc.cachedHomepage, Title: "Wrong title", CoverURL: "https://example.com/wrong.jpg",
			}).Error)

			details := 0
			transport := movieIdentityTransport(func(r *http.Request) (*http.Response, error) {
				body, mime := tc.html, "text/html; charset=utf-8"
				if r.URL.Hostname() == "adult.contents.fc2.com" {
					body, mime = `{}`, "application/json"
				} else {
					require.Equal(t, tc.homepage, r.URL.String())
					details++
				}
				return &http.Response{
					Request: r, StatusCode: http.StatusOK,
					Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(strings.NewReader(body)),
				}, nil
			})
			switch p := e.MustGetMovieProviderByName(tc.provider).(type) {
			case *javbus.JavBus:
				p.ClonedCollector().WithTransport(transport)
			case *fc2db.FC2DB:
				p.ClonedCollector().WithTransport(transport)
			}
			for range 2 {
				info, err := e.GetMovieInfoByURL(tc.homepage, true)
				require.NoError(t, err)
				require.Equal(t, tc.number, info.Number)
				require.Equal(t, tc.homepage, info.Homepage)
				require.Equal(t, "Fixture", info.Title)
			}
			require.Equal(t, 1, details)
		})
	}
}
