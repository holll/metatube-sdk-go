package javst

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/metatube-community/metatube-sdk-go/provider"
	"github.com/metatube-community/metatube-sdk-go/provider/internal/scraper"
)

func TestParseMovieIDFromURL(t *testing.T) {
	p := New()
	for _, rawURL := range []string{
		"https://jav.st/ja/movies/svdvd/svdvd00089/",
		"https://jav.st/movies/svdvd/svdvd00089/",
		"https://jav.st/zh/movies/svdvd/svdvd00089?from=search",
	} {
		id, err := p.ParseMovieIDFromURL(rawURL)
		require.NoError(t, err)
		require.Equal(t, "svdvd00089", id)
	}
	for _, rawURL := range []string{
		"https://jav.st.example.org/ja/movies/svdvd/svdvd00089/",
		"https://jav.st/ja/movies/svdvd/",
		"https://jav.st/ja/movies/svdvd%2fsvdvd00089/",
	} {
		_, err := p.ParseMovieIDFromURL(rawURL)
		require.ErrorIs(t, err, provider.ErrInvalidURL)
	}
}

func TestMovieDetailAndIndex(t *testing.T) {
	const japanesePath = "/ja/movies/svdvd/svdvd00089/"
	const indexedPath = "/movies/svdvd/svdvd00089/"
	const fullCover = "https://pics.jav.st/svdvd/svdvd00089/svdvd00089.jpg"
	const frontCover = "https://pics.jav.st/svdvd/svdvd00089/svdvd00089-front.jpg"

	var requests atomic.Int32
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]indexEntry{
			{
				Title: "Indexed title", URL: server.URL + indexedPath, Code: "SVDVD-089", Cover: fullCover, Front: frontCover,
				ReleaseDate: "2009-02-05", Actress: []string{"持田茜"},
			},
			{Title: "Invalid entry", URL: "https://example.org" + indexedPath, Code: "SVDVD-089"},
		})
	})
	mux.HandleFunc(japanesePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<section class="video">
<h1 class="video__title">日文标题</h1>
<div class="video__poster"><a href="` + fullCover + `" data-fslightbox="poster"><img class="poster" src="` + frontCover + `"></a></div>
<div class="video__info">
<div class="info__row"><div class="info__title">品番</div><div class="info__value">SVDVD-089</div></div>
<div class="info__row"><div class="info__title">配信開始日</div><div class="info__value">2009-02-05</div></div>
<div class="info__row"><div class="info__title">収録時間</div><div class="info__value">120</div></div>
<div class="info__row"><div class="info__title">監督</div><div class="info__value">----</div></div>
<div class="info__row"><div class="info__title">メーカー</div><div class="info__value">サディスティックヴィレッジ</div></div>
<div class="info__row"><div class="info__title">レーベル</div><div class="info__value">サディスティックヴィレッジ</div></div>
<a class="info__genre">ジャンル名</a><a class="info__actress">持田茜</a>
</div></section>`))
	})
	mux.HandleFunc(indexedPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<h1 class="video__title">English title</h1>
<div class="video__poster"><a href="` + fullCover + `" data-fslightbox="poster"></a></div>
<div class="video__info"><div class="info__row"><div class="info__title">ID</div><div class="info__value">SVDVD-089</div></div></div>`))
	})

	p := &JAVST{Scraper: scraper.NewDefaultScraper(Name, server.URL, Priority, language.Japanese)}
	info, err := p.GetMovieInfoByURL(server.URL + japanesePath)
	require.NoError(t, err)
	require.Equal(t, "svdvd00089", info.ID)
	require.Equal(t, "SVDVD-089", info.Number)
	require.Equal(t, "日文标题", info.Title)
	require.Equal(t, fullCover, info.CoverURL)
	require.Equal(t, frontCover, info.ThumbURL)
	require.Equal(t, "2009-02-05", time.Time(info.ReleaseDate).Format(time.DateOnly))
	require.Equal(t, 120, info.Runtime)
	require.Equal(t, "サディスティックヴィレッジ", info.Maker)
	require.Equal(t, info.Maker, info.Label)
	require.Equal(t, []string{"持田茜"}, []string(info.Actors))
	require.Equal(t, []string{"ジャンル名"}, []string(info.Genres))
	require.Empty(t, info.Director)
	require.Empty(t, info.PreviewImages)
	require.Empty(t, info.PreviewVideoURL)
	require.Zero(t, requests.Load(), "direct URL does not need the index")

	results, err := p.SearchMovie("svdvd-89")
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, "svdvd00089", results[0].ID)
	require.Equal(t, "SVDVD-089", results[0].Number)
	require.Equal(t, server.URL+indexedPath, results[0].Homepage)
	require.Equal(t, frontCover, results[0].ThumbURL)
	require.Equal(t, fullCover, results[0].CoverURL)

	byID, err := p.GetMovieInfoByID("SVDVD00089")
	require.NoError(t, err)
	require.Equal(t, info.Number, byID.Number)
	require.Equal(t, "English title", byID.Title)
	require.Empty(t, byID.ThumbURL)
	_, err = p.GetMovieInfoByID("not-indexed")
	require.ErrorIs(t, err, provider.ErrInfoNotFound)
	require.EqualValues(t, 1, requests.Load(), "search and ID lookups reuse the index")
}
