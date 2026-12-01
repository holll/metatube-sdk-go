package javst

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gocolly/colly/v2"
	"golang.org/x/text/language"

	"github.com/metatube-community/metatube-sdk-go/common/fetch"
	"github.com/metatube-community/metatube-sdk-go/common/number"
	"github.com/metatube-community/metatube-sdk-go/common/parser"
	"github.com/metatube-community/metatube-sdk-go/model"
	"github.com/metatube-community/metatube-sdk-go/provider"
	"github.com/metatube-community/metatube-sdk-go/provider/internal/scraper"
)

var (
	_ provider.MovieProvider = (*JAVST)(nil)
	_ provider.MovieSearcher = (*JAVST)(nil)
	_ provider.Fetcher       = (*JAVST)(nil)
)

const (
	Name     = "JAVST"
	Priority = 1000 - 8
	baseURL  = "https://jav.st/"
)

type JAVST struct {
	*fetch.Fetcher
	*scraper.Scraper

	indexMu      sync.Mutex
	index        []indexEntry
	indexExpires time.Time
}

type indexEntry struct {
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Code        string   `json:"code"`
	Cover       string   `json:"cover"`
	Front       string   `json:"front"`
	ReleaseDate string   `json:"release_date"`
	Actress     []string `json:"actress"`
	id          string
}

func New() *JAVST {
	return &JAVST{
		Fetcher: fetch.Default(&fetch.Config{Referer: baseURL}),
		Scraper: scraper.NewDefaultScraper(Name, baseURL, Priority, language.Japanese,
			scraper.WithRequestTimeout(time.Minute)),
	}
}

func (*JAVST) NormalizeMovieID(id string) string {
	return strings.ToLower(strings.TrimSpace(id))
}

func (*JAVST) NormalizeMovieKeyword(keyword string) string {
	return strings.TrimSpace(keyword)
}

func (j *JAVST) ParseMovieIDFromURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, j.URL().Host) {
		return "", provider.ErrInvalidURL
	}
	m := moviePath.FindStringSubmatch(u.EscapedPath())
	if m == nil {
		return "", provider.ErrInvalidURL
	}
	return m[1], nil
}

func (j *JAVST) GetMovieInfoByID(id string) (*model.MovieInfo, error) {
	id = j.NormalizeMovieID(id)
	if id == "" {
		return nil, provider.ErrInvalidID
	}
	entries, err := j.movieIndex()
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.id == id {
			return j.GetMovieInfoByURL(entry.URL)
		}
	}
	return nil, provider.ErrInfoNotFound
}

func (j *JAVST) GetMovieInfoByURL(rawURL string) (*model.MovieInfo, error) {
	id, err := j.ParseMovieIDFromURL(rawURL)
	if err != nil {
		return nil, err
	}
	info := &model.MovieInfo{
		ID: id, Provider: j.Name(), Homepage: rawURL,
		Actors: []string{}, Genres: []string{}, PreviewImages: []string{},
	}
	c := j.ClonedCollector()
	c.OnHTML(".video__title", func(e *colly.HTMLElement) {
		info.Title = strings.TrimSpace(e.Text)
	})
	c.OnHTML(`.video__poster a[data-fslightbox="poster"]`, func(e *colly.HTMLElement) {
		if href := e.Attr("href"); href != "" {
			info.CoverURL = e.Request.AbsoluteURL(href)
		}
		if src := e.ChildAttr("img.poster", "src"); src != "" {
			info.ThumbURL = e.Request.AbsoluteURL(src)
		}
	})
	c.OnHTML(".video__info .info__row", func(e *colly.HTMLElement) {
		value := strings.TrimSpace(e.ChildText(".info__value"))
		if value == "----" {
			return
		}
		switch strings.TrimSpace(e.ChildText(".info__title")) {
		case "品番", "ID", "识别码":
			info.Number = value
		case "配信開始日", "Date", "发行日期":
			info.ReleaseDate = parser.ParseDate(value)
		case "収録時間", "Length", "长度":
			info.Runtime = parser.ParseInt(value)
		case "監督", "Director", "导演":
			info.Director = value
		case "メーカー", "Maker", "制作商":
			info.Maker = value
		case "レーベル", "Label", "发行商":
			info.Label = value
		}
	})
	c.OnHTML(".video__info .info__genre", func(e *colly.HTMLElement) {
		if genre := strings.TrimSpace(e.Text); genre != "" {
			info.Genres = append(info.Genres, genre)
		}
	})
	c.OnHTML(".video__info .info__actress", func(e *colly.HTMLElement) {
		if actor := strings.TrimSpace(e.Text); actor != "" {
			info.Actors = append(info.Actors, actor)
		}
	})
	if err := c.Visit(rawURL); err != nil {
		return nil, err
	}
	if !info.IsValid() {
		return nil, provider.ErrIncompleteMetadata
	}
	return info, nil
}

func (j *JAVST) SearchMovie(keyword string) ([]*model.MovieSearchResult, error) {
	keyword = j.NormalizeMovieKeyword(keyword)
	if keyword == "" {
		return nil, provider.ErrInvalidKeyword
	}
	entries, err := j.movieIndex()
	if err != nil {
		return nil, err
	}
	var results []*model.MovieSearchResult
	prefix := numberPrefix(keyword)
	for _, entry := range entries {
		if !strings.EqualFold(keyword, entry.id) && !strings.EqualFold(keyword, entry.Code) &&
			(!strings.EqualFold(prefix, numberPrefix(entry.Code)) || !number.Equivalent(keyword, entry.Code)) {
			continue
		}
		results = append(results, &model.MovieSearchResult{
			ID: entry.id, Number: entry.Code, Title: entry.Title,
			Provider: j.Name(), Homepage: entry.URL, CoverURL: entry.Cover, ThumbURL: entry.Front,
			ReleaseDate: parser.ParseDate(entry.ReleaseDate), Actors: slices.Clone(entry.Actress),
		})
	}
	return results, nil
}

func (j *JAVST) movieIndex() ([]indexEntry, error) {
	j.indexMu.Lock()
	defer j.indexMu.Unlock()
	if time.Now().Before(j.indexExpires) {
		return j.index, nil
	}

	var entries []indexEntry
	var decodeErr error
	c := j.ClonedCollector()
	c.MaxBodySize = 64 << 20 // The frontend index is about 36 MB decoded.
	c.OnResponse(func(r *colly.Response) {
		decodeErr = json.Unmarshal(r.Body, &entries)
	})
	if err := c.Visit(j.URL().ResolveReference(&url.URL{Path: "/index.json"}).String()); err != nil {
		return nil, err
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	valid := entries[:0]
	for _, entry := range entries {
		id, err := j.ParseMovieIDFromURL(entry.URL)
		if err != nil || entry.Title == "" || entry.Code == "" {
			continue
		}
		entry.id = id
		valid = append(valid, entry)
	}
	if len(valid) == 0 {
		return nil, provider.ErrIncompleteMetadata
	}
	j.index, j.indexExpires = valid, time.Now().Add(time.Hour)
	return j.index, nil
}

var moviePath = regexp.MustCompile(`^/(?:(?:ja|zh)/)?movies/[a-z0-9_-]+/([a-z0-9_-]+)/?$`)

func numberPrefix(code string) string {
	return strings.TrimRight(code, "0123456789-_")
}

func init() {
	provider.Register(Name, New)
}
