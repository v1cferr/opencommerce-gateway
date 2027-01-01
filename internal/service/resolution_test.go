package service

import (
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
)

// Stores write the resolution of a screen in several ways. Of the monitors in
// four real lists, most said "Quad HD" or "WQHD", and few "QHD".
func TestResolutionsInOtherWords(t *testing.T) {
	for _, c := range []struct {
		query, title string
		want         relevance
	}{
		{"monitor 27 qhd", `Monitor Exemplo View, 27", Quad HD, 180Hz`, relevanceMatch},
		{"monitor 27 qhd", "Monitor Exemplo 27 WQHD 144Hz", relevanceMatch},
		{"monitor 27 quad hd", "Monitor Exemplo 27 QHD 144Hz", relevanceMatch},
		{"monitor 27 1440p", "Monitor Exemplo 27 2560x1440 144Hz", relevanceMatch},
		{"monitor 27 2560 x 1440", "Monitor Exemplo 27 QHD 144Hz", relevanceMatch},
		{"monitor 27 2560x1440", "Monitor Exemplo 27 QHD 144Hz", relevanceMatch},
		{"monitor 24 full hd", "Monitor Exemplo 24 FHD 100Hz", relevanceMatch},
		{"monitor 24 1080p", "Monitor Exemplo 24 Full HD 100Hz", relevanceMatch},
		{"monitor 27 4k", "Monitor Exemplo 27 UHD 60Hz", relevanceMatch},
		{"smart tv 50 ultra hd", "Smart TV Exemplo 50 4K", relevanceMatch},
		{"monitor 27 qhd", "Monitor Exemplo 27 Full HD 144Hz", relevanceOther},
		{"monitor 27 qhd", "Monitor Exemplo 27 4K Ultra HD 144Hz", relevanceOther},
		{"monitor 27 full hd", "Monitor Exemplo 27 Quad HD 144Hz", relevanceOther},
		{"monitor 34 qhd", "Monitor Exemplo 34 UWQHD 144Hz", relevanceOther},
		{"monitor 34 qhd", "Monitor Exemplo 34 3440x1440 144Hz", relevanceOther},
		{"monitor 49 qhd", "Monitor Exemplo 49 Dual QHD 144Hz", relevanceOther},
		{"monitor 27 full hd", "Monitor Exemplo 27 HD 75Hz", relevanceOther},
	} {
		if got := titleRelevance(c.query, &commerce.Field[string]{Status: commerce.StatusVerified, Value: &c.title}); got != c.want {
			t.Errorf("%q, %q: %d, want %d", c.query, c.title, got, c.want)
		}
	}
	// What an address may write in another way is no word to look for in it.
	for _, query := range []string{"monitor 27 qhd", "monitor 27 1440p", "monitor 27 quad hd"} {
		for _, address := range []string{"monitor exemplo 27 quad hd 180hz", "monitor exemplo 27 wqhd", "monitor exemplo 27 2560x1440"} {
			if AddressFit(query, address) != sitemap.Fits {
				t.Errorf("%q does not fit %q", address, query)
			}
			for _, w := range AddressTerms(query) {
				if !strings.Contains(address, w) {
					t.Errorf("%q: %q is not in %q, which fits", query, w, address)
				}
			}
		}
	}
}
