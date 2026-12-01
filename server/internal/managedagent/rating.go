package managedagent

import (
	"errors"
	"math/big"
)

// Pricing scales. A price is stored with four decimal places (numeric(14,4) and
// numeric(10,4)), so the rating works on integers: FX and k are multiplied by
// FactorScale before they reach this package, and the cost in USD ticks is
// 10^-10 USD.
const (
	FactorScale = 10_000
	// UsdTicksPerUSD is the number of provider cost ticks in one USD.
	UsdTicksPerUSD = 10_000_000_000
)

// ErrRatingOverflow reports an amount that does not fit the bigint columns.
var ErrRatingOverflow = errors.New("managed agent rating: amount exceeds int64")

// Price holds the values of one managed_agent_pricing row that rating needs.
// Scaled values are the stored decimal times FactorScale.
type Price struct {
	FxScaled int64
	KScaled  int64
	FloorVND int64
}

// RateTask returns the model cost of a task in VND (c_vnd) and the amount rated
// to the customer (rated_vnd), before VAT.
//
//	c_vnd     = round_half_up(cost_usd_ticks * fx / 10^10)
//	rated_vnd = max(floor, round_half_up(k * c_vnd)) for a succeeded task
//	rated_vnd = 0 for a failed task (its model cost is still recorded)
//
// round_half_up rounds .5 up. Inputs are non-negative. The products use big
// integers, and an amount that does not fit int64 returns ErrRatingOverflow.
func RateTask(costUSDTicks int64, succeeded bool, p Price) (costVND, ratedVND int64, err error) {
	costVND, err = roundHalfUpDiv(
		new(big.Int).Mul(big.NewInt(costUSDTicks), big.NewInt(p.FxScaled)),
		new(big.Int).Mul(big.NewInt(UsdTicksPerUSD), big.NewInt(FactorScale)),
	)
	if err != nil {
		return 0, 0, err
	}
	if !succeeded {
		return costVND, 0, nil
	}
	rated, err := roundHalfUpDiv(
		new(big.Int).Mul(big.NewInt(costVND), big.NewInt(p.KScaled)),
		big.NewInt(FactorScale),
	)
	if err != nil {
		return 0, 0, err
	}
	if rated < p.FloorVND {
		rated = p.FloorVND
	}
	return costVND, rated, nil
}

// roundHalfUpDiv returns num/den rounded half up, for non-negative num and
// positive den.
func roundHalfUpDiv(num, den *big.Int) (int64, error) {
	q := new(big.Int).Mul(num, big.NewInt(2))
	q.Add(q, den)
	q.Quo(q, new(big.Int).Lsh(den, 1))
	if !q.IsInt64() {
		return 0, ErrRatingOverflow
	}
	return q.Int64(), nil
}
