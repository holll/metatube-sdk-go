package engine

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/provider/javst"
)

func TestJAVSTRouting(t *testing.T) {
	e := New(nil)
	named, err := e.GetMovieProviderByName(javst.Name)
	require.NoError(t, err)
	byURL, err := e.GetMovieProviderByURL("https://jav.st/ja/movies/svdvd/svdvd00089/")
	require.NoError(t, err)
	require.Same(t, named, byURL)
}
