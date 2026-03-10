package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// eodService is the default implementation of EoDService.
type eodService struct {
	svc *Services
}

// RunEoDRequest carries the data needed to run EoD processing for one account.
type RunEoDRequest struct {
	AccountID     model.ID  // account to process
	BusinessDay   time.Time // calendar date being closed (UTC midnight)
	CutOffUTC     time.Time // exact UTC moment that defines the end of the business day
	EoDConfigID   model.ID  // FK → EndOfDayConfig governing the cut-off rules for this account
	PrincipalID   model.ID  // operator or system identity performing the action
	CorrelationID model.ID  // trace ID linking this run to an originating scheduler event
}

// RunEoDResult summarises the outcome of an EoD processing run.
type RunEoDResult struct {
	AccountID   model.ID                      // account that was processed
	BusinessDay time.Time                     // business day that was closed
	Snapshots   []*model.DailyBalanceSnapshot // one snapshot per active bucket processed
	SweepCount  int                           // number of EOD sweep rules that were executed
}

// RunEoD processes End-of-Day for a single account. For each active bucket it:
//  1. Assigns business_day to all unassigned ledger entries up to cut-off.
//  2. Aggregates the day's credits and debits.
//  3. Produces a DailyBalanceSnapshot (correction if one already exists for the day).
//  4. Updates accrued interest on the bucket balance.
//  5. Executes any active EOD-triggered sweep rules.
//
// The operation is bounded by EoDTimeout. Per-bucket errors are non-fatal and
// are surfaced as events; the run continues with remaining buckets.
func (es *eodService) RunEoD(ctx context.Context, req RunEoDRequest) (*RunEoDResult, error) {
	eoTimeout := timer.After(ctx, es.svc.opts.EoDTimeout)
	select {
	case <-eoTimeout:
		return nil, fmt.Errorf("RunEoD: %w", errTimeout)
	default:
	}

	businessDayStr := req.BusinessDay.UTC().Format("2006-01-02")

	buckets, err := es.svc.store.AccountBuckets(ctx, req.AccountID)
	if err != nil {
		return nil, fmt.Errorf("list buckets: %w", err)
	}

	result := &RunEoDResult{
		AccountID:   req.AccountID,
		BusinessDay: req.BusinessDay,
	}

	for _, bucketDef := range buckets {
		// Check timeout before each bucket.
		select {
		case <-eoTimeout:
			return result, fmt.Errorf("EoD timeout after processing %d buckets", len(result.Snapshots))
		default:
		}

		ver, err := es.svc.store.CurrentBucketVersion(ctx, bucketDef.BucketID)
		if err != nil || ver.BucketStatus == model.BucketStatusClosed {
			continue
		}

		snapshot, err := es.processBucket(ctx, req, bucketDef, ver, businessDayStr)
		if err != nil {
			es.svc.emit(model.NewEvent(model.EventEoDCompleted, bucketDef.BucketID,
				req.PrincipalID, req.CorrelationID, map[string]any{
					"error":     err.Error(),
					"bucket_id": bucketDef.BucketID,
				}))
			continue
		}
		if snapshot != nil {
			result.Snapshots = append(result.Snapshots, snapshot)
		}
	}

	// Execute EOD-triggered sweeps.
	sweepCount, _ := es.runEoDSweeps(ctx, req)
	result.SweepCount = sweepCount

	es.svc.emit(model.NewEvent(model.EventEoDCompleted, req.AccountID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"account_id":     req.AccountID,
			"business_day":   businessDayStr,
			"snapshot_count": len(result.Snapshots),
			"sweep_count":    result.SweepCount,
		}))

	return result, nil
}

// processBucket handles EoD for a single bucket. All ledger mutations (assign
// business_day, summarise) happen in one atomic transaction; the balance update
// happens in a separate atomic transaction immediately after.
func (es *eodService) processBucket(
	ctx context.Context,
	req RunEoDRequest,
	bucketDef *model.BucketDefinition,
	ver *model.BucketVersion,
	businessDayStr string,
) (*model.DailyBalanceSnapshot, error) {
	db := es.svc.store.DB()
	now := model.Now()

	// Check whether a snapshot already exists for this business day.
	existing, _ := es.svc.store.SnapshotForDay(ctx, bucketDef.BucketID, req.BusinessDay)

	// Determine opening balance from the prior day's snapshot.
	var openingBalance int64
	if prior, err := es.svc.store.SnapshotForDay(ctx, bucketDef.BucketID,
		req.BusinessDay.AddDate(0, 0, -1)); err == nil {
		openingBalance = prior.ClosingBalance
	}

	// Transaction 1: assign business_day + summarise.
	var creditCount, debitCount int
	var creditTotal, debitTotal int64
	if err := func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin tx: %w", err)
		}
		defer tx.Rollback()

		if err := es.svc.store.AssignBusinessDay(ctx, tx, bucketDef.BucketID, businessDayStr, req.CutOffUTC); err != nil {
			return fmt.Errorf("assign business day: %w", err)
		}

		var err2 error
		creditCount, creditTotal, debitCount, debitTotal, err2 = es.svc.store.DayLedgerSummary(ctx, tx, bucketDef.BucketID, businessDayStr)
		if err2 != nil {
			return fmt.Errorf("day ledger summary: %w", err2)
		}
		return tx.Commit()
	}(); err != nil {
		return nil, err
	}

	// Get current balance for the snapshot closing balance.
	currentBal, err := es.svc.store.CurrentBucketBalance(ctx, bucketDef.BucketID)
	if err != nil {
		return nil, fmt.Errorf("get current balance: %w", err)
	}

	// Compute accrued interest if an interest structure is configured.
	var accruedInterest int64
	if ver.InterestStructureID != "" {
		accruedInterest = es.computeInterest(ctx, ver, currentBal, req.BusinessDay)
	}

	// Build the snapshot record.
	isCorrected := existing != nil
	correctionOf := ""
	if isCorrected {
		correctionOf = existing.SnapshotID
	}

	snapshot := &model.DailyBalanceSnapshot{
		SnapshotID:      model.NewID(),
		BucketID:        bucketDef.BucketID,
		AccountID:       req.AccountID,
		BusinessDay:     req.BusinessDay,
		EoDConfigID:     req.EoDConfigID,
		CutOffDatetime:  req.CutOffUTC,
		OpeningBalance:  openingBalance,
		ClosingBalance:  currentBal.CurrentBalance.Amount(),
		CreditCount:     creditCount,
		CreditTotal:     creditTotal,
		DebitCount:      debitCount,
		DebitTotal:      debitTotal,
		AccruedInterest: accruedInterest,
		Currency:        bucketDef.Currency,
		ProducedAt:      now,
		ProducedBy:      req.PrincipalID,
		IsCorrected:     isCorrected,
		CorrectionOf:    correctionOf,
		StFrom:          now,
	}

	if err := es.svc.store.InsertDailyBalanceSnapshot(ctx, snapshot); err != nil {
		return nil, fmt.Errorf("insert snapshot: %w", err)
	}

	// Transaction 2: update bucket balance with new accrued interest.
	if accruedInterest != 0 {
		curr := currentBal.CurrentBalance.Currency()
		newBal := &model.BucketBalance{
			BalanceID:        model.NewID(),
			BucketID:         bucketDef.BucketID,
			AccountID:        req.AccountID,
			StFrom:           now,
			CurrentBalance:   currentBal.CurrentBalance,
			AvailableBalance: finance.New(model.AvailableBalance(currentBal.CurrentBalance.Amount(), currentBal.ReservedAmount.Amount(), 0), curr),
			ReservedAmount:   currentBal.ReservedAmount,
			AccruedInterest:  finance.New(currentBal.AccruedInterest.Amount()+accruedInterest, curr),
			AccruedFees:      currentBal.AccruedFees,
		}
		if err := func() error {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if err := es.svc.store.UpdateBucketBalance(ctx, tx, newBal); err != nil {
				return err
			}
			return tx.Commit()
		}(); err != nil {
			// Non-fatal: snapshot is already written; log but continue.
			_ = err
		}
	}

	return snapshot, nil
}

// runEoDSweeps executes all EOD-triggered sweep rules for the account.
// If the account opts in to sweep optimisation (SweepOptimise=true), rules are
// executed in cost-optimal order and the default bucket is protected so that
// next-day standing-order and direct-debit obligations can always be met.
// Otherwise rules are executed in priority order (lowest priority number first).
func (es *eodService) runEoDSweeps(ctx context.Context, req RunEoDRequest) (int, error) {
	rules, err := es.svc.store.ActiveSweepRules(ctx, req.AccountID)
	if err != nil {
		return 0, fmt.Errorf("list sweep rules: %w", err)
	}

	// Filter to EOD-triggered rules.
	var eodRules []*model.SweepRuleDefinition
	for _, r := range rules {
		if r.Trigger != nil && *r.Trigger == model.SweepTriggerEOD {
			eodRules = append(eodRules, r)
		}
	}

	// Determine sweep order mode.
	acctVer, err := es.svc.store.CurrentAccountVersion(ctx, req.AccountID)
	optimise := err == nil && acctVer.SweepOptimise

	// Sort by priority (ascending) — baseline ordering used in both modes.
	sort.Slice(eodRules, func(i, j int) bool {
		return eodRules[i].Priority < eodRules[j].Priority
	})

	// Calculate default-bucket reservation for next-day obligations.
	var defaultBucketReserve int64
	if optimise {
		defaultBucketReserve = es.nextDayObligations(ctx, req.AccountID, req.BusinessDay)
	}

	// Fetch the account's default bucket ID for reservation enforcement.
	var defaultBucketID model.ID
	if defaultBucketReserve > 0 {
		if acct, err2 := es.svc.store.GetAccount(ctx, req.AccountID); err2 == nil {
			defaultBucketID = acct.DefaultBucketID
		}
	}

	count := 0
	triggerCtx := map[string]any{"business_day": req.BusinessDay.Format("2006-01-02")}
	for _, rule := range eodRules {
		// In optimise mode, enforce the default-bucket floor before executing
		// any sweep whose source is the default bucket.
		if defaultBucketReserve > 0 && rule.SourceBucketID == defaultBucketID {
			srcBal, balErr := es.svc.store.CurrentBucketBalance(ctx, rule.SourceBucketID)
			if balErr != nil {
				continue
			}
			headroom := srcBal.AvailableBalance.Amount() - defaultBucketReserve
			if headroom <= 0 {
				// No room above the reserve — skip this sweep.
				continue
			}
			// If the rule would sweep more than the headroom, temporarily cap
			// it by setting a MaxSingleSweepMinor on a copy of the rule.
			ruleCopy := *rule
			if ruleCopy.MaxSingleSweepMinor == nil || *ruleCopy.MaxSingleSweepMinor > headroom {
				ruleCopy.MaxSingleSweepMinor = &headroom
			}
			rule = &ruleCopy
		}

		exec, err := es.svc.Sweep.ExecuteSweep(ctx, ExecuteSweepRequest{
			Rule:          rule,
			BusinessDay:   req.BusinessDay,
			TriggerType:   model.SweepTriggerEOD,
			TriggerCtx:    triggerCtx,
			PrincipalID:   req.PrincipalID,
			CorrelationID: req.CorrelationID,
		})
		if err == nil && exec != nil && exec.Status == model.SweepCompleted {
			count++
		}
	}
	return count, nil
}

// nextDayObligations returns the total amount (in the account's primary currency)
// that must be retained in the default bucket to honour all known next-day
// standing-order and direct-debit obligations.
func (es *eodService) nextDayObligations(ctx context.Context, accountID model.ID, businessDay time.Time) int64 {
	nextDay := businessDay.AddDate(0, 0, 1)

	// Standing orders due on the next business day.
	orders, _ := es.svc.store.ActiveStandingOrders(ctx, accountID)
	var total int64
	for _, o := range orders {
		if standingOrderDueOn(o, nextDay) {
			total += o.AmountMinor
		}
	}

	// Direct debit mandates: use max_amount_minor as a conservative reserve.
	mandates, _ := es.svc.store.ActiveDirectDebitMandates(ctx, accountID)
	for _, m := range mandates {
		if m.MaxAmountMinor != nil {
			total += *m.MaxAmountMinor
		}
	}
	return total
}

// standingOrderDueOn returns true if the standing order is scheduled to execute
// on the given date, based on its frequency and first-payment date.
func standingOrderDueOn(o *model.StandingOrder, date time.Time) bool {
	first := o.FirstPayment.UTC().Truncate(24 * time.Hour)
	d := date.UTC().Truncate(24 * time.Hour)
	if d.Before(first) {
		return false
	}
	if o.LastPayment != nil && d.After(o.LastPayment.UTC().Truncate(24*time.Hour)) {
		return false
	}
	switch o.Frequency {
	case model.PayFreqMonthly:
		// Due on the same day-of-month as first_payment.
		return d.Day() == first.Day()
	case model.PayFreqQuarterly:
		// Due every 3 months from first_payment.
		months := (d.Year()-first.Year())*12 + int(d.Month()-first.Month())
		return months%3 == 0 && d.Day() == first.Day()
	case model.PayFreqAnnually:
		return d.Month() == first.Month() && d.Day() == first.Day()
	case model.PayFreqAtMaturity:
		return false // not a recurring obligation
	default:
		return false
	}
}

// computeInterest calculates one day's accrued interest for a bucket using its
// interest structure. Returns the accrued amount in minor units.
func (es *eodService) computeInterest(ctx context.Context, ver *model.BucketVersion, bal *model.BucketBalance, _ time.Time) int64 {
	is, err := es.svc.store.GetInterestStructure(ctx, ver.InterestStructureID)
	if err != nil || len(is.Tiers) == 0 {
		return 0
	}

	balance := bal.CurrentBalance.Amount()
	if balance <= 0 {
		return 0
	}

	// Find the applicable tier (last matching tier wins for tiered structures).
	var annualRate float64
	for _, tier := range is.Tiers {
		if balance < tier.FromBalance {
			continue
		}
		if tier.ToBalance != nil && balance > *tier.ToBalance {
			continue
		}
		annualRate = tier.AnnualRate
	}
	if annualRate == 0 {
		return 0
	}

	// Daily interest = balance × annual_rate / divisor_days.
	// Computed in float64 then rounded to integer minor units.
	divisor := float64(is.AccrualBasis.DivisorDays())
	if divisor == 0 {
		divisor = 365
	}
	accrued := float64(balance) * annualRate / divisor
	return int64(accrued)
}

// GetSnapshot returns the latest snapshot for a bucket on a given business day.
func (es *eodService) GetSnapshot(ctx context.Context, bucketID model.ID, businessDay time.Time) (*model.DailyBalanceSnapshot, error) {
	return es.svc.store.SnapshotForDay(ctx, bucketID, businessDay)
}

