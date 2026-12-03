package javbus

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

func TestDetailNumberMatchesURL(t *testing.T) {
	for _, tc := range []struct {
		slug, number string
		wantErr      error
	}{
		{"abc-001", "ABC_1", nil},
		{"th101-000-110942", "TH101_000_110942", nil},
		{"ABC-123", "XYZ-999", provider.ErrIncompleteMetadata},
	} {
		t.Run(tc.slug, func(t *testing.T) {
			p := New()
			p.ClonedCollector().WithTransport(identityTransport(func(r *http.Request) (*http.Response, error) {
				body := fmt.Sprintf(`<a class="bigImage"><img src="/fixture.jpg" title="Fixture"></a><div class="col-md-3 info"><p><span>品番:</span><span>%s</span></p></div>`, tc.number)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}))
			info, err := p.GetMovieInfoByURL(fmt.Sprintf(movieURL, tc.slug))
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, info)
				return
			}
			require.NoError(t, err)
			require.True(t, info.IsValid())
			require.Equal(t, tc.number, info.Number)
		})
	}
}
