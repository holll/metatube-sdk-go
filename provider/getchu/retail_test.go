package getchu

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/japanese"

	"github.com/metatube-community/metatube-sdk-go/provider"
)

const retailItem = retailURL + "1064419"

// Minimal synthetic content using the retail page's HTML structure and encoding.
const retailDetail = `<meta property="og:url" content="/soft.phtml?id=1064419">
<meta property="og:image" content="/brandnew/1064419/c1064419package.jpg">
<table><tr><th><h2 id="soft-title">テスト作品</h2></th></tr><tr><th><table>
<tr><td>サークル：</td><td>テストサークル<a href="/php/search.phtml?search_brand_id=1">（このサークルの作品一覧）</a></td></tr>
<tr><td>発売日：</td><td><a>2019/09/24</a></td></tr>
<tr><td>サブジャンル：</td><td><a href="/all/genre.html?sub_genre_id=445">実写</a><a href="/all/genre.html?sub_genre_id=601">コスプレ</a><a href="/php/sub_genre.phtml">[一覧]</a></td></tr>
</table></th></tr></table>
<h3 class="tabletitle tabletitle_1">作品紹介</h3><div class="tablebody">一行目<br>二行目</div>
<a class="highslide" href="/brandnew/1064419/c1064419package.jpg">表紙</a>
<a class="highslide" href="/brandnew/1064419/c1064419sample1.jpg">見本</a>
<a class="highslide" href="/brandnew/1064419/c1064419sample1.jpg">重複</a>
<a class="highslide" href="/brandnew/1064419/c1064419table1.jpg">紹介画像</a>
<a class="highslide" href="/brandnew/1064420/c1064420sample1.jpg">別作品</a>`

func retailResponse(t *testing.T, r *http.Request, status int, location, doc string) (*http.Response, error) {
	t.Helper()
	body, err := japanese.EUCJP.NewEncoder().String(doc)
	require.NoError(t, err)
	h := http.Header{"Content-Type": {"text/html; charset=EUC-JP"}}
	if location != "" {
		h.Set("Location", location)
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestRetailDetail(t *testing.T) {
	p := NewRetail()
	var requests []string
	gate := "https://www.getchu.com/php/attestation.html?aurl=" + retailItem
	p.ClonedCollector().WithTransport(transportFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.URL.String())
		switch r.URL.String() {
		case retailItem:
			return retailResponse(t, r, http.StatusFound, gate, "")
		case gate:
			return retailResponse(t, r, http.StatusOK, "", `<title>年齢認証ページ</title><a href="`+retailItem+`?gc=gc">【すすむ】</a>`)
		case retailItem + "?gc=gc":
			return retailResponse(t, r, http.StatusOK, "", retailDetail)
		default:
			t.Fatalf("unexpected request: %s", r.URL)
			return nil, nil
		}
	}))
	m, err := p.GetMovieInfoByURL(retailItem)
	require.NoError(t, err)
	assert.Equal(t, []string{retailItem, gate, retailItem + "?gc=gc"}, requests)
	assert.Equal(t, RetailName, m.Provider)
	assert.Equal(t, "1064419", m.ID)
	assert.Equal(t, "GETCHURETAIL-1064419", m.Number)
	assert.Equal(t, retailItem, m.Homepage)
	assert.Equal(t, "テスト作品", m.Title)
	assert.Equal(t, "テストサークル", m.Label)
	assert.Equal(t, "2019-09-24", time.Time(m.ReleaseDate).Format("2006-01-02"))
	assert.Equal(t, []string{"実写", "コスプレ"}, []string(m.Genres))
	assert.Equal(t, "一行目\n二行目", m.Summary)
	assert.Equal(t, "https://www.getchu.com/brandnew/1064419/c1064419package.jpg", m.CoverURL)
	assert.Equal(t, []string{"https://www.getchu.com/brandnew/1064419/c1064419sample1.jpg"}, []string(m.PreviewImages))
	assert.Empty(t, m.Actors)
	assert.Zero(t, m.Runtime)
}

func TestRetailInvalidMetadataAndRedirects(t *testing.T) {
	gate := "https://www.getchu.com/php/attestation.html?aurl=" + retailItem
	for _, tc := range []struct {
		name, location, body string
		want                 error
		requests             int
	}{
		{"foreign redirect", "https://example.com/item/1064419", "", provider.ErrInvalidURL, 1},
		{"cross-ID redirect", retailURL + "1064420", "", provider.ErrInfoNotFound, 1},
		{"foreign age target", "https://www.getchu.com/php/attestation.html?aurl=https://example.com/item/1064419", "", provider.ErrInvalidURL, 1},
		{"foreign continue link", gate, `<title>年齢認証</title><a href="https://example.com/item/1064419?gc=gc">【すすむ】</a>`, ErrChallenge, 2},
		{"challenge without redirect", "", `<title>Just a moment…</title>`, ErrChallenge, 1},
		{"wrong canonical", "", strings.Replace(retailDetail, "/soft.phtml?id=1064419", "/soft.phtml?id=1064420", 1), provider.ErrInfoNotFound, 1},
		{"not an item", "", `<title>Getchu</title>`, provider.ErrIncompleteMetadata, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewRetail()
			calls := 0
			p.ClonedCollector().WithTransport(transportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 && tc.location != "" {
					return retailResponse(t, r, http.StatusFound, tc.location, "")
				}
				return retailResponse(t, r, http.StatusOK, "", tc.body)
			}))
			_, err := p.GetMovieInfoByID("GETCHURETAIL-1064419")
			assert.ErrorIs(t, err, tc.want)
			assert.Equal(t, tc.requests, calls)
		})
	}
}

func TestRetailAgePromptStopsAfterContinue(t *testing.T) {
	p := NewRetail()
	gate := "https://www.getchu.com/php/attestation.html?aurl=" + retailItem
	var requests []string
	p.ClonedCollector().WithTransport(transportFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.URL.String())
		if r.URL.Path != agePath {
			return retailResponse(t, r, http.StatusFound, gate, "")
		}
		return retailResponse(t, r, http.StatusOK, "", `<title>年齢認証</title><a href="`+retailItem+`?gc=gc">【すすむ】</a>`)
	}))
	_, err := p.GetMovieInfoByURL(retailItem)
	assert.ErrorIs(t, err, ErrChallenge)
	assert.Equal(t, []string{retailItem, gate, retailItem + "?gc=gc", gate}, requests)
}

func TestRetailURLBoundaries(t *testing.T) {
	p := NewRetail()
	for _, raw := range []string{retailItem, retailItem + "/?gc=gc"} {
		id, err := p.ParseMovieIDFromURL(raw)
		require.NoError(t, err)
		assert.Equal(t, "1064419", id)
	}
	for _, raw := range []string{baseURL + "i/item1064419", "https://www.getchu.com.evil/item/1064419", retailItem + "?gc=gc&x=1", retailItem + "/other", retailURL + "0", retailURL + "%31", "https://u@www.getchu.com/item/1064419"} {
		_, err := p.ParseMovieIDFromURL(raw)
		assert.ErrorIs(t, err, provider.ErrInvalidURL, raw)
	}
	assert.Empty(t, p.NormalizeMovieID("GETCHU-1064419"))
}
