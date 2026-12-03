package fanza

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/provider/fanza/internal/search"
)

func TestFANZAGraphQLUsesProviderProxy(t *testing.T) {
	connects := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			connects <- r.Host
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()

	p := New()
	require.NoError(t, p.SetProxy(proxy.URL))
	_, err := p.GetMovieInfoByURL(fmt.Sprintf(movieDigitalAmateurURL, "sd008"))
	require.Error(t, err)
	select {
	case host := <-connects:
		assert.Equal(t, "api.video.dmm.co.jp:443", host)
	default:
		t.Error("GraphQL request did not reach the configured proxy")
	}
}

func TestMovieSearchKeywords(t *testing.T) {
	for _, tt := range []struct {
		keyword string
		want    []string
	}{
		{"SSIS-001", []string{"ssis00001#", "ssis001", "ssis1"}},
		{"ssis_001", []string{"ssis00001#", "ssis001", "ssis1"}},
		{"ssis001", []string{"ssis001", "ssis00001#", "ssis1"}},
		{"ssis1", []string{"ssis1", "ssis00001#"}},
		{"ssis00001", []string{"ssis00001", "ssis00001#", "ssis1"}},
		{"ssis-123456", []string{"ssis123456#", "ssis123456"}},
		{"h_068mxgs1184bod", []string{"h_068mxgs1184bod"}},
		{"作品名", []string{"作品名"}},
	} {
		t.Run(tt.keyword, func(t *testing.T) {
			assert.Equal(t, tt.want, movieSearchKeywords(tt.keyword))
		})
	}
}

func TestSearchMovieVariants(t *testing.T) {
	for _, tt := range []struct {
		name       string
		keyword    string
		pages      [][]string
		queries    []string
		wantIDs    []string
		detailID   string
		detailBody string
	}{
		{"exact-first", "SSIS-001", [][]string{{"ssis00001"}}, []string{"ssis00001#"}, []string{"ssis00001"}, "", ""},
		{"not-found-variant", "SSIS-001", [][]string{nil, {"ssis00001"}}, []string{"ssis00001#", "ssis001"}, []string{"ssis00001"}, "", ""},
		{"ignore-near-match", "SSIS-001", [][]string{{"ssis00002"}, {"ssis00001", "ssis00003"}}, []string{"ssis00001#", "ssis001"}, []string{"ssis00001"}, "", ""},
		{"third-variant", "SSIS-001", [][]string{nil, nil, {"ssis00001"}}, []string{"ssis00001#", "ssis001", "ssis1"}, []string{"ssis00001"}, "", ""},
		{"bounded-miss", "SSIS-001", [][]string{{"ssis00002"}, nil, {"ssis00003"}}, []string{"ssis00001#", "ssis001", "ssis1"}, nil, "ssis001", `{"data":{"ppvContent":null}}`},
		{"compact-original-first", "ssis001", [][]string{{"ssis00001"}}, []string{"ssis001"}, []string{"ssis00001"}, "", ""},
		{"title-search-unchanged", "作品名", [][]string{{"ssis00001", "ssis00002"}}, []string{"作品名"}, []string{"ssis00001", "ssis00002"}, "", ""},
		{"title-miss-skips-detail", "作品名", [][]string{{}}, []string{"作品名"}, nil, "", ""},
		{"amateur-detail-fallback", "SD-008", [][]string{{"sd00009"}, nil, nil}, []string{"sd00008#", "sd008", "sd8"}, []string{"sd008"}, "sd008", `{"data":{"ppvContent":{"id":"sd008","floor":"AMATEUR","title":"title"}}}`},
		{"reject-different-detail-id", "SD-008", [][]string{nil, nil, nil}, []string{"sd00008#", "sd008", "sd8"}, nil, "sd008", `{"data":{"ppvContent":{"id":"sd00008","floor":"AMATEUR","title":"title"}}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := New()
			var queries []string
			p.ClonedCollector().WithTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				parts := strings.SplitN(r.URL.Path, "searchstr=", 2)
				require.Len(t, parts, 2)
				queries = append(queries, strings.SplitN(parts[1], "/", 2)[0])
				index := len(queries) - 1
				require.Less(t, index, len(tt.pages))
				var resp search.ResponseWrapper
				for _, id := range tt.pages[index] {
					resp.BackendResponse.Contents.Data = append(resp.BackendResponse.Contents.Data, search.Product{
						ContentID: id, Title: "title", DetailURL: "https://video.dmm.co.jp/av/content/?id=" + id,
					})
				}
				// Keep coverage for RSC rows that exceed bufio.Scanner's default limit.
				padding := ""
				if tt.name == "exact-first" {
					padding = strings.Repeat("x", 128*1024)
				}
				data, err := json.Marshal([]any{resp, padding})
				require.NoError(t, err)
				line, err := json.Marshal("0:" + string(data) + "\n")
				require.NoError(t, err)
				body := `<html><script>self.__next_f.push([1,` + string(line) + `])</script></html>`
				status := http.StatusOK
				if tt.pages[index] == nil {
					body = `<html></html>`
					if tt.name == "not-found-variant" {
						status = http.StatusNotFound
					}
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}))
			var detailCalls int
			p.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				detailCalls++
				require.NotEmpty(t, tt.detailID, "unexpected detail lookup")
				assert.Equal(t, tt.queries, queries, "detail lookup must follow search")
				assert.Equal(t, "https://api.video.dmm.co.jp/graphql", r.URL.String())
				var request struct {
					Variables struct {
						ID        string `json:"id"`
						IsAmateur bool   `json:"isAmateur"`
					} `json:"variables"`
				}
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				assert.Equal(t, tt.detailID, request.Variables.ID)
				assert.True(t, request.Variables.IsAmateur)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tt.detailBody)), Request: r}, nil
			})
			results, err := p.SearchMovie(tt.keyword)
			require.NoError(t, err)
			assert.Equal(t, tt.queries, queries)
			if tt.detailID != "" {
				assert.Equal(t, 1, detailCalls)
				if len(tt.wantIDs) > 0 {
					require.Len(t, results, 1)
					assert.Equal(t, "SD-008", results[0].Number)
					assert.Equal(t, "https://video.dmm.co.jp/amateur/content/?id=sd008", results[0].Homepage)
				}
			}
			var ids []string
			for _, r := range results {
				ids = append(ids, r.ID)
			}
			assert.ElementsMatch(t, tt.wantIDs, ids)
		})
	}
}
