package sourcesinvoices

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPriceTermsIncludesTax(t *testing.T) {
	for _, rate := range []int{0, 100, 300, 600, 1255, 1300, 9999, 10000} {
		for _, gross := range []int64{1, 2, 3, 53, 100, 101, 499, 10001, maxSafeInteger - 1, maxSafeInteger} {
			line := priceTerms(gross, invoiceRule{TaxBPS: &rate}, 0)
			expected := new(big.Rat).Mul(big.NewRat(gross, 1), big.NewRat(10000, int64(10000+rate))).FloatString(0)
			require.Equal(t, expected, big.NewInt(line.NetCents).String())
			require.Equal(t, gross, line.NetCents+line.TaxCents)
			require.GreaterOrEqual(t, line.TaxCents, int64(0))
			require.NotNil(t, line.TaxBPS)
			require.Zero(t, line.FeeCents)
			priced := priceTerms(gross, invoiceRule{FeeBPS: rate}, 0)
			fee := new(big.Rat).Mul(big.NewRat(gross, 1), big.NewRat(int64(rate), 10000)).FloatString(0)
			require.Equal(t, fee, big.NewInt(priced.FeeCents).String())
			require.Equal(t, gross, priced.NetCents)
		}
	}
	exempt := priceTerms(101, invoiceRule{}, 0)
	require.Nil(t, exempt.TaxBPS)
	require.Zero(t, exempt.TaxCents)
	require.Equal(t, int64(101), exempt.NetCents)
}
