package managedagent

import (
	"errors"
	"testing"
)

// The prices in these tests are test values, not business values. They are
// chosen so the arithmetic is easy to check by hand: an FX of 1 is 10000 scaled,
// a multiplier of 1 is 10000 scaled, and one USD is 10^10 ticks.
func TestRateTask(t *testing.T) {
	unit := Price{FxScaled: 1 * FactorScale, KScaled: 1 * FactorScale, FloorVND: 0}
	cases := []struct {
		name      string
		ticks     int64
		succeeded bool
		price     Price
		wantCost  int64
		wantRated int64
	}{
		{
			name: "half a VND rounds up to one", ticks: 5_000_000_000, succeeded: true, price: unit,
			wantCost: 1, wantRated: 1,
		},
		{
			name: "just under half rounds down to zero", ticks: 4_999_999_999, succeeded: true, price: unit,
			wantCost: 0, wantRated: 0,
		},
		{
			name: "exact whole value", ticks: 10_000_000_000, succeeded: true, price: unit,
			wantCost: 1, wantRated: 1,
		},
		{
			name: "multiplier 1.5 on a whole cost", ticks: 10_000_000_000, succeeded: true,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 15_000, FloorVND: 0},
			wantCost: 1, wantRated: 2,
		},
		{
			name: "multiplier 1.5 rounds half up on the rated amount", ticks: 5_000_000_000, succeeded: true,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 15_000, FloorVND: 0},
			wantCost: 1, wantRated: 2,
		},
		{
			name: "floor applies when the formula gives less", ticks: 10_000_000_000, succeeded: true,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 1 * FactorScale, FloorVND: 7},
			wantCost: 1, wantRated: 7,
		},
		{
			name: "floor does not apply when the formula gives more", ticks: 100_000_000_000, succeeded: true,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 1 * FactorScale, FloorVND: 7},
			wantCost: 10, wantRated: 10,
		},
		{
			name: "failed task rates zero but keeps its model cost", ticks: 100_000_000_000, succeeded: false,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 15_000, FloorVND: 7},
			wantCost: 10, wantRated: 0,
		},
		{
			name: "zero cost succeeded task is rated at the floor", ticks: 0, succeeded: true,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 1 * FactorScale, FloorVND: 7},
			wantCost: 0, wantRated: 7,
		},
		{
			name: "large cost stays exact", ticks: 1_000_000_000_000_000_000, succeeded: true,
			price:    Price{FxScaled: 1 * FactorScale, KScaled: 1 * FactorScale, FloorVND: 0},
			wantCost: 100_000_000, wantRated: 100_000_000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cost, rated, err := RateTask(tc.ticks, tc.succeeded, tc.price)
			if err != nil {
				t.Fatalf("RateTask: %v", err)
			}
			if cost != tc.wantCost || rated != tc.wantRated {
				t.Fatalf("RateTask = (cost %d, rated %d), want (%d, %d)", cost, rated, tc.wantCost, tc.wantRated)
			}
		})
	}
}

func TestRateTaskReportsOverflowInsteadOfWrapping(t *testing.T) {
	// The model cost is 9e12 VND and the multiplier 10^7 makes the rated amount
	// 9e19, past int64.
	_, _, err := RateTask(9_000_000_000_000_000_000, true, Price{
		FxScaled: 100_000_000, KScaled: 100_000_000_000, FloorVND: 0,
	})
	if !errors.Is(err, ErrRatingOverflow) {
		t.Fatalf("err = %v, want ErrRatingOverflow", err)
	}
}
