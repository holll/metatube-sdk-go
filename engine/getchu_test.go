package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/metatube-community/metatube-sdk-go/provider"
	"github.com/metatube-community/metatube-sdk-go/provider/getchu"
)

func TestGetchuRouting(t *testing.T) {
	e := New(nil)
	for raw, name := range map[string]string{
		"https://www.getchu.com/item/1064419": getchu.RetailName,
		"https://dl.getchu.com/i/item1064419": getchu.Name,
	} {
		p, err := e.GetMovieProviderByURL(raw)
		require.NoError(t, err)
		assert.Equal(t, name, p.Name())
		id, err := p.ParseMovieIDFromURL(raw)
		require.NoError(t, err)
		assert.Equal(t, "1064419", id)
	}
	_, err := e.GetMovieProviderByURL("https://www.getchu.com/php/")
	assert.ErrorIs(t, err, provider.ErrProviderNotFound)
}
