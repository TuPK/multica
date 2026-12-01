package service

import (
	"context"
	"errors"
	"math/big"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/managedagent"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// ManagedChargeResult counts what one RecordManagedTaskCharges pass did.
type ManagedChargeResult struct {
	// Recorded is the number of charge rows written.
	Recorded int
	// Unpriced is the number of tasks skipped because a usage row has no provider cost.
	Unpriced int
	// MissingPricing is the number of tasks skipped because the pricing row in force
	// lacks a value, or there is none.
	MissingPricing int
}

// RecordManagedTaskCharges writes one managed_agent_task_charge row for each
// terminal task of a metered managed agent that has none yet. A failed task keeps
// its model cost and is rated zero.
// A row is keyed by task_id, so a second pass adds nothing.
//
// It writes nothing unless the managed_agents_metering flag is on. A task is
// skipped, and counted, when a usage row has no provider cost, or when the pricing
// row in force lacks a value. Nothing is charged on a guess.
func (s *TaskService) RecordManagedTaskCharges(ctx context.Context, maxRows int32) (ManagedChargeResult, error) {
	var res ManagedChargeResult
	if !featureflags.ManagedAgentsMeteringEnabled(ctx, s.FeatureFlags) {
		return res, nil
	}
	rows, err := s.Queries.ListManagedTasksAwaitingCharge(ctx, maxRows)
	if err != nil {
		return res, err
	}
	for _, row := range rows {
		if row.UnpricedRows > 0 {
			res.Unpriced++
			continue
		}
		completed := row.CompletedAt.Time
		pricing, err := s.Queries.GetManagedAgentPricingAt(ctx, pgtype.Timestamptz{Time: completed, Valid: true})
		if errors.Is(err, pgx.ErrNoRows) {
			res.MissingPricing++
			continue
		}
		if err != nil {
			return res, err
		}
		price, ok := managedPriceOf(pricing)
		if !ok {
			res.MissingPricing++
			continue
		}
		succeeded := row.Status == "completed"
		costVND, ratedVND, err := managedagent.RateTask(row.CostUsdTicks, succeeded, price)
		if err != nil {
			return res, err
		}
		outcome := "failed"
		if succeeded {
			outcome = "succeeded"
		}
		inserted, err := s.Queries.InsertManagedAgentTaskCharge(ctx, db.InsertManagedAgentTaskChargeParams{
			TaskID:      row.TaskID,
			WorkspaceID: row.WorkspaceID,
			AgentID:     row.AgentID,
			Period:      completed.UTC().Format("2006-01"),
			CUsdTicks:   row.CostUsdTicks,
			CVnd:        costVND,
			RatedVnd:    ratedVND,
			Outcome:     outcome,
		})
		if err != nil {
			return res, err
		}
		res.Recorded += int(inserted)
	}
	return res, nil
}

// managedPriceOf converts a pricing row to the integers the rating uses. ok is
// false when a value the rating needs is missing, so the caller does not charge.
func managedPriceOf(p db.ManagedAgentPricing) (managedagent.Price, bool) {
	if !p.FxVndPerUsd.Valid || !p.K.Valid || !p.FloorVnd.Valid {
		return managedagent.Price{}, false
	}
	fx, ok := scaledFactor(p.FxVndPerUsd)
	if !ok {
		return managedagent.Price{}, false
	}
	k, ok := scaledFactor(p.K)
	if !ok {
		return managedagent.Price{}, false
	}
	return managedagent.Price{FxScaled: fx, KScaled: k, FloorVND: p.FloorVnd.Int64}, true
}

// scaledFactor returns n times managedagent.FactorScale as an integer. ok is
// false when that is not a whole number (more than four decimal places) or does
// not fit int64.
func scaledFactor(n pgtype.Numeric) (int64, bool) {
	if !n.Valid || n.Int == nil {
		return 0, false
	}
	v := new(big.Rat).SetInt(n.Int)
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(absInt32(n.Exp))), nil)
	if n.Exp >= 0 {
		v.Mul(v, new(big.Rat).SetInt(pow))
	} else {
		v.Quo(v, new(big.Rat).SetInt(pow))
	}
	v.Mul(v, big.NewRat(managedagent.FactorScale, 1))
	if !v.IsInt() || !v.Num().IsInt64() {
		return 0, false
	}
	return v.Num().Int64(), true
}

func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
