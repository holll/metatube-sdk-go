package getchu

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/language"

	"github.com/metatube-community/metatube-sdk-go/common/parser"
	"github.com/metatube-community/metatube-sdk-go/model"
	"github.com/metatube-community/metatube-sdk-go/provider"
	"github.com/metatube-community/metatube-sdk-go/provider/internal/scraper"
)

const (
	RetailName = "GetchuRetail"
	retailHost = "www.getchu.com"
	retailURL  = "https://" + retailHost + "/item/"
	agePath    = "/php/attestation.html"
)

var (
	_                   provider.MovieProvider = (*Retail)(nil)
	retailIDPattern                            = regexp.MustCompile(`(?i)^(?:GETCHURETAIL[-_])?([1-9][0-9]*)$`)
	retailCoverPattern                         = regexp.MustCompile(`^package\.(?:jpg|jpeg|png|webp)$`)
	retailSamplePattern                        = regexp.MustCompile(`^sample[0-9]+\.(?:jpg|jpeg|png|webp)$`)
)

// Retail uses a separate provider identity: retail and download IDs are not interchangeable.
type Retail struct{ *scraper.Scraper }

func NewRetail() *Retail {
	p := &Retail{scraper.NewDefaultScraper(RetailName, retailURL, Priority, language.Japanese, scraper.WithDetectCharset())}
	p.ClonedCollector().SetRedirectHandler(func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 || r.URL.Scheme != "https" {
			return provider.ErrInvalidURL
		}
		id, err := p.ParseMovieIDFromURL(via[0].URL.String())
		if err != nil {
			return err
		}
		if retailAgePrompt(r.URL, id) {
			return nil
		}
		target, err := p.ParseMovieIDFromURL(r.URL.String())
		if err == nil && target != id {
			return provider.ErrInfoNotFound
		}
		return err
	})
	return p
}

func (p *Retail) NormalizeMovieID(raw string) string {
	if m := retailIDPattern.FindStringSubmatch(strings.TrimSpace(raw)); len(m) == 2 {
		return m[1]
	}
	return ""
}

func (p *Retail) GetMovieInfoByID(raw string) (*model.MovieInfo, error) {
	if id := p.NormalizeMovieID(raw); id != "" {
		return p.GetMovieInfoByURL(retailURL + id)
	}
	return nil, provider.ErrInvalidID
}

func validRetailURL(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, retailHost) &&
		u.User == nil && u.Opaque == "" && u.Fragment == "" && u.RawFragment == "" &&
		!u.ForceQuery && !strings.Contains(u.EscapedPath(), "%")
}

func (p *Retail) ParseMovieIDFromURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || !validRetailURL(u) || (u.RawQuery != "" && u.RawQuery != "gc=gc") {
		return "", provider.ErrInvalidURL
	}
	id, ok := strings.CutPrefix(u.Path, "/item/")
	id = strings.TrimSuffix(id, "/")
	if !ok || !idPattern.MatchString(id) {
		return "", provider.ErrInvalidURL
	}
	return id, nil
}

func retailAgePrompt(u *url.URL, id string) bool {
	if !validRetailURL(u) || u.Path != agePath {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	targets := q["aurl"]
	return err == nil && len(q) == 1 && len(targets) == 1 &&
		(targets[0] == retailURL+id || targets[0] == retailURL+id+"/" ||
			targets[0] == retailURL+id+"?gc=gc" || targets[0] == retailURL+id+"/?gc=gc")
}

func (p *Retail) GetMovieInfoByURL(raw string) (*model.MovieInfo, error) {
	id, err := p.ParseMovieIDFromURL(raw)
	if err != nil {
		return nil, err
	}
	item := retailURL + id
	if strings.HasSuffix(raw, "?gc=gc") {
		item += "?gc=gc"
	}
	doc, final, err := visitDocument(p.ClonedCollector(), item)
	if err != nil {
		return nil, err
	}
	if retailAgePrompt(final, id) {
		// Follow the site's published continue link once, only back to this product.
		title := doc.Find("title").Text()
		if strings.HasSuffix(item, "?gc=gc") || (!strings.Contains(title, "年齢認証") && !strings.Contains(title, "年齢確認")) {
			return nil, ErrChallenge
		}
		next := ""
		doc.Find("a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
			if strings.TrimSpace(a.Text()) != "【すすむ】" {
				return true
			}
			href := mediaURL(a.AttrOr("href", ""), final)
			if href == item+"?gc=gc" || href == item+"/?gc=gc" {
				next = href
			}
			return next == ""
		})
		if next == "" {
			return nil, ErrChallenge
		}
		doc, final, err = visitDocument(p.ClonedCollector(), next)
		if err != nil {
			return nil, err
		}
	}
	if retailAgePrompt(final, id) || challenge(doc) {
		return nil, ErrChallenge
	}
	if finalID, err := p.ParseMovieIDFromURL(final.String()); err != nil || finalID != id {
		return nil, provider.ErrInfoNotFound
	}
	if canonical, ok := doc.Find(`meta[property="og:url"]`).First().Attr("content"); ok {
		u, err := url.Parse(mediaURL(canonical, final))
		if err != nil || !validRetailURL(u) {
			return nil, provider.ErrInvalidURL
		}
		// Current item pages still advertise a legacy /soft.phtml URL as og:url.
		if u.Path == "/soft.phtml" {
			if u.RawQuery != "id="+id {
				return nil, provider.ErrInfoNotFound
			}
		} else if canonicalID, err := p.ParseMovieIDFromURL(u.String()); err != nil || canonicalID != id {
			return nil, provider.ErrInfoNotFound
		}
	}
	return parseRetail(doc, final, id)
}

func parseRetail(doc *goquery.Document, final *url.URL, id string) (*model.MovieInfo, error) {
	info := &model.MovieInfo{
		ID: id, Number: "GETCHURETAIL-" + id, Provider: RetailName, Homepage: retailURL + id,
		Title: strings.TrimSpace(doc.Find("#soft-title").First().Text()), Actors: []string{}, Genres: []string{}, PreviewImages: []string{},
	}
	asset := func(raw string) (string, string) {
		href := mediaURL(raw, final)
		u, err := url.Parse(href)
		if err != nil || !validRetailURL(u) {
			return "", ""
		}
		name, ok := strings.CutPrefix(u.Path, "/brandnew/"+id+"/")
		if !ok {
			return "", ""
		}
		return href, name
	}
	cover := func(raw string) string {
		href, name := asset(raw)
		name = strings.TrimPrefix(strings.TrimPrefix(name, "rc"), "c")
		if suffix, ok := strings.CutPrefix(name, id); ok && retailCoverPattern.MatchString(suffix) {
			return href
		}
		return ""
	}
	info.CoverURL = cover(doc.Find(`meta[property="og:image"]`).First().AttrOr("content", ""))
	doc.Find("a.highslide[href]").Each(func(_ int, a *goquery.Selection) {
		raw := a.AttrOr("href", "")
		if info.CoverURL == "" {
			info.CoverURL = cover(raw)
		}
		href, name := asset(raw)
		if suffix, ok := strings.CutPrefix(name, "c"+id); ok && retailSamplePattern.MatchString(suffix) {
			info.PreviewImages = appendUnique(info.PreviewImages, href)
		}
	})
	doc.Find("#soft-title").First().Closest("table").Find("tr").Each(func(_ int, tr *goquery.Selection) {
		cells := tr.ChildrenFiltered("td")
		if cells.Length() != 2 {
			return
		}
		value := cells.Last()
		switch strings.TrimRight(strings.TrimSpace(cells.First().Text()), ":：") {
		case "サークル", "ブランド":
			value = value.Clone()
			value.Find(`a[href*="search_brand_id="]`).Each(func(_ int, a *goquery.Selection) {
				if strings.HasPrefix(strings.TrimSpace(a.Text()), "（この") {
					a.Remove()
				}
			})
			info.Label = strings.TrimSpace(value.Text())
		case "発売日":
			info.ReleaseDate = parser.ParseDate(strings.TrimSpace(value.Text()))
		case "サブジャンル":
			value.Find(`a[href*="sub_genre_id="]`).Each(func(_ int, a *goquery.Selection) {
				info.Genres = appendUnique(info.Genres, strings.TrimSpace(a.Text()))
			})
		}
	})
	doc.Find("h3.tabletitle").EachWithBreak(func(_ int, h *goquery.Selection) bool {
		if strings.TrimSpace(h.Text()) != "作品紹介" {
			return true
		}
		info.Summary = summary(h.NextFiltered(".tablebody"))
		return false
	})
	info.ThumbURL, info.BigCoverURL, info.BigThumbURL = info.CoverURL, info.CoverURL, info.CoverURL
	if !info.IsValid() {
		return nil, provider.ErrIncompleteMetadata
	}
	return info, nil
}

func init() { provider.Register(RetailName, NewRetail) }
