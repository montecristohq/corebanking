package service

import (
	"context"
	"fmt"
	"time"

	"gitlab.com/possumco/finance"
	"gitlab.com/possumco/timer"

	"gitlab.com/possumco/corebanking/model"
)

// sweepService is the default implementation of SweepService.
type sweepService struct {
	svc *Services
}

// CreateSweepRuleRequest carries data for creating a new sweep rule.
type CreateSweepRuleRequest struct {
	AccountID            model.ID               // account to which this rule belongs
	RuleName             string                 // human-readable name for the rule
	RuleType             model.SweepRuleType    // EXPLICIT (specific buckets) or POLICY_DRIVEN (algorithm)
	Priority             int                    // evaluation order; lower number = evaluated first
	IsActive             bool                   // whether the rule is enabled for automatic execution
	SourceBucketID       model.ID               // source (debit) bucket; required for EXPLICIT rules
	TargetBucketID       model.ID               // destination (credit) bucket; required for EXPLICIT rules
	Trigger              *model.SweepTrigger    // when the rule fires (EOD, BALANCE_THRESHOLD, etc.); nil = manual
	AmountType           *model.SweepAmountType // how the sweep amount is calculated; nil = full balance
	FixedAmountMinor     *int64                 // required when AmountType is FIXED
	ThresholdAmountMinor *int64                 // required when AmountType is EXCESS_ABOVE_THRESHOLD
	TargetBalanceMinor   *int64                 // required when AmountType is TO_TARGET_BALANCE
	Schedule             string                 // cron expression for SCHEDULE trigger (optional)
	FXProcess            *model.FXProcess       // FX execution process for cross-currency sweeps (optional)
	PolicyID             model.ID               // FK → SweepPolicy; required for POLICY_DRIVEN rules
	PolicyParameters     map[string]string      // overrides for configurable policy parameters (optional)
	MaxSingleSweepMinor  *int64                 // upper clamp on sweep amount in minor units; nil = no limit
	MinSingleSweepMinor  *int64                 // if calculated amount < this value the sweep is skipped; nil = no minimum
	PrincipalID          model.ID               // operator or system identity performing the action
	CorrelationID        model.ID               // trace ID linking this request to an originating event
	RecordReason         string                 // audit note explaining the reason for creating the rule
}

// CreateSweepRule creates a new sweep rule definition.
func (ss *sweepService) CreateSweepRule(ctx context.Context, req CreateSweepRuleRequest) (*model.SweepRuleDefinition, error) {
	timeout := timer.After(ctx, ss.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("CreateSweepRule: %w", errTimeout)
	default:
	}

	now := model.Now()
	rule := &model.SweepRuleDefinition{
		RuleID:    model.NewID(),
		AccountID: req.AccountID,
		BiTemporalRecord: model.BiTemporalRecord{
			VtFrom:       now,
			StFrom:       now,
			RecordedBy:   req.PrincipalID,
			RecordReason: req.RecordReason,
		},
		RuleName:             req.RuleName,
		RuleType:             req.RuleType,
		IsActive:             req.IsActive,
		Priority:             req.Priority,
		SourceBucketID:       req.SourceBucketID,
		TargetBucketID:       req.TargetBucketID,
		Trigger:              req.Trigger,
		AmountType:           req.AmountType,
		FixedAmountMinor:     req.FixedAmountMinor,
		ThresholdAmountMinor: req.ThresholdAmountMinor,
		TargetBalanceMinor:   req.TargetBalanceMinor,
		Schedule:             req.Schedule,
		FXProcess:            req.FXProcess,
		PolicyID:             req.PolicyID,
		PolicyParameters:     req.PolicyParameters,
		MaxSingleSweepMinor:  req.MaxSingleSweepMinor,
		MinSingleSweepMinor:  req.MinSingleSweepMinor,
	}

	if err := ss.svc.store.InsertSweepRuleDefinition(ctx, rule); err != nil {
		return nil, fmt.Errorf("insert sweep rule: %w", err)
	}
	return rule, nil
}

// ListActiveRules returns all active sweep rules for an account.
func (ss *sweepService) ListActiveRules(ctx context.Context, accountID model.ID) ([]*model.SweepRuleDefinition, error) {
	return ss.svc.store.ActiveSweepRules(ctx, accountID)
}

// ExecuteSweepRequest carries data for executing a single sweep rule.
type ExecuteSweepRequest struct {
	Rule          *model.SweepRuleDefinition // the rule definition version to execute
	BusinessDay   time.Time                  // business day for which the sweep is being run
	TriggerType   model.SweepTrigger         // how the sweep was triggered (EOD, MANUAL, etc.)
	TriggerCtx    map[string]any             // contextual metadata recorded on the execution (optional)
	PrincipalID   model.ID                   // operator or system identity performing the action
	CorrelationID model.ID                   // trace ID linking this request to an originating event
}

// ExecuteSweep executes a single sweep rule, calculating the amount and posting
// the ledger entries. The sweep amount is clamped by the rule's min/max limits.
// Cross-currency sweeps use the FXService; same-currency sweeps use PostTransfer.
func (ss *sweepService) ExecuteSweep(ctx context.Context, req ExecuteSweepRequest) (*model.SweepExecution, error) {
	timeout := timer.After(ctx, ss.svc.opts.TxTimeout)
	select {
	case <-timeout:
		return nil, fmt.Errorf("ExecuteSweep: %w", errTimeout)
	default:
	}

	rule := req.Rule
	now := model.Now()

	// Determine source and target from rule or policy.
	sourceBucketID := rule.SourceBucketID
	targetBucketID := rule.TargetBucketID

	// Get current source balance.
	srcBal, err := ss.svc.store.CurrentBucketBalance(ctx, sourceBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source balance: %w", err)
	}
	srcDef, err := ss.svc.store.GetBucketDefinition(ctx, sourceBucketID)
	if err != nil {
		return nil, fmt.Errorf("get source bucket: %w", err)
	}
	tgtDef, err := ss.svc.store.GetBucketDefinition(ctx, targetBucketID)
	if err != nil {
		return nil, fmt.Errorf("get target bucket: %w", err)
	}

	// Calculate sweep amount.
	sweepAmount, skipReason := ss.calculateSweepAmount(rule, srcBal)
	if sweepAmount <= 0 {
		exec := &model.SweepExecution{
			ExecutionID:    model.NewID(),
			RuleID:         rule.RuleID,
			RuleVtFrom:     rule.VtFrom,
			AccountID:      rule.AccountID,
			SourceBucketID: sourceBucketID,
			TargetBucketID: targetBucketID,
			TriggerType:    req.TriggerType,
			TriggerContext: req.TriggerCtx,
			SweepAmountMinor: 0,
			SourceCurrency: srcDef.Currency,
			TargetCurrency: tgtDef.Currency,
			ExecutedAt:     now,
			BusinessDay:    req.BusinessDay,
			Status:         model.SweepSkipped,
			SkipReason:     skipReason,
			StFrom:         now,
		}
		_ = ss.svc.store.InsertSweepExecution(ctx, exec)
		return exec, nil
	}

	var debitEntryID, creditEntryID, fxConvID model.ID

	srcCurr, _ := finance.Get(srcDef.Currency)
	if srcDef.Currency == tgtDef.Currency {
		// Same-currency sweep via PostTransfer.
		result, err := ss.svc.Ledger.PostTransfer(ctx, PostTransferRequest{
			AccountID:     rule.AccountID,
			FromBucketID:  sourceBucketID,
			ToBucketID:    targetBucketID,
			Amount:        finance.New(sweepAmount, srcCurr),
			OriginType:    model.OriginSweepExecution,
			PrincipalID:   req.PrincipalID,
			CorrelationID: req.CorrelationID,
			Narrative:     fmt.Sprintf("Sweep: %s", rule.RuleName),
		})
		if err != nil {
			exec := &model.SweepExecution{
				ExecutionID:      model.NewID(),
				RuleID:           rule.RuleID,
				RuleVtFrom:       rule.VtFrom,
				AccountID:        rule.AccountID,
				SourceBucketID:   sourceBucketID,
				TargetBucketID:   targetBucketID,
				TriggerType:      req.TriggerType,
				TriggerContext:   req.TriggerCtx,
				SweepAmountMinor: sweepAmount,
				SourceCurrency:   srcDef.Currency,
				TargetCurrency:   tgtDef.Currency,
				ExecutedAt:       now,
				BusinessDay:      req.BusinessDay,
				Status:           model.SweepFailed,
				FailureReason:    err.Error(),
				StFrom:           now,
			}
			_ = ss.svc.store.InsertSweepExecution(ctx, exec)
			return exec, fmt.Errorf("sweep transfer: %w", err)
		}
		debitEntryID = result.DebitEntry.EntryID
		creditEntryID = result.CreditEntry.EntryID
	} else {
		// Cross-currency sweep: create FX conversion request and execute it.
		fxProc := model.FXProcessInternal
		if rule.FXProcess != nil {
			fxProc = *rule.FXProcess
		}
		tgtCurr, _ := finance.Get(tgtDef.Currency)
		convReq, err := ss.svc.FX.CreateConversion(ctx, CreateConversionRequest{
			AccountID:             rule.AccountID,
			TriggeringInstruction: rule.RuleID,
			InstructionType:       model.FXInstrSweep,
			SourceBucketID:        sourceBucketID,
			TargetBucketID:        targetBucketID,
			SourceCurrency:        srcCurr,
			TargetCurrency:        tgtCurr,
			FixedSide:             model.FixedSideSource,
			FixedAmount:           finance.New(sweepAmount, srcCurr),
			FXProcess:             fxProc,
		})
		if err != nil {
			return nil, fmt.Errorf("create fx conversion for sweep: %w", err)
		}
		result, err := ss.svc.FX.ExecuteConversion(ctx, ExecuteConversionRequest{
			RequestID:     convReq.RequestID,
			PrincipalID:   req.PrincipalID,
			CorrelationID: req.CorrelationID,
		})
		if err != nil {
			return nil, fmt.Errorf("execute fx sweep: %w", err)
		}
		debitEntryID = result.DebitEntryID
		creditEntryID = result.CreditEntryID
		fxConvID = result.RequestID
	}

	exec := &model.SweepExecution{
		ExecutionID:      model.NewID(),
		RuleID:           rule.RuleID,
		RuleVtFrom:       rule.VtFrom,
		AccountID:        rule.AccountID,
		SourceBucketID:   sourceBucketID,
		TargetBucketID:   targetBucketID,
		TriggerType:      req.TriggerType,
		TriggerContext:   req.TriggerCtx,
		SweepAmountMinor: sweepAmount,
		SourceCurrency:   srcDef.Currency,
		TargetCurrency:   tgtDef.Currency,
		FXConversionID:   fxConvID,
		DebitEntryID:     debitEntryID,
		CreditEntryID:    creditEntryID,
		ExecutedAt:       now,
		BusinessDay:      req.BusinessDay,
		Status:           model.SweepCompleted,
		StFrom:           now,
	}
	if err := ss.svc.store.InsertSweepExecution(ctx, exec); err != nil {
		return nil, fmt.Errorf("insert sweep execution: %w", err)
	}

	ss.svc.emit(model.NewEvent(model.EventSweepExecuted, rule.AccountID,
		req.PrincipalID, req.CorrelationID, map[string]any{
			"rule_id":        rule.RuleID,
			"sweep_amount":   sweepAmount,
			"source_bucket":  sourceBucketID,
			"target_bucket":  targetBucketID,
		}))

	return exec, nil
}

// ListExecutions returns sweep execution history for an account.
func (ss *sweepService) ListExecutions(ctx context.Context, accountID model.ID) ([]*model.SweepExecution, error) {
	return ss.svc.store.SweepExecutionsForAccount(ctx, accountID)
}

// calculateSweepAmount determines how much to sweep based on the rule's AmountType.
// Returns (amount, skipReason) — if amount is 0, the sweep is skipped.
func (ss *sweepService) calculateSweepAmount(rule *model.SweepRuleDefinition, srcBal *model.BucketBalance) (int64, string) {
	available := srcBal.AvailableBalance.Amount()
	if available <= 0 {
		return 0, "no available balance to sweep"
	}

	var amount int64
	switch {
	case rule.AmountType == nil:
		// Default: sweep full available balance.
		amount = available

	case *rule.AmountType == model.SweepAmountFixed:
		if rule.FixedAmountMinor == nil {
			return 0, "fixed_amount_minor not set"
		}
		amount = *rule.FixedAmountMinor
		if amount > available {
			amount = available // sweep what's available
		}

	case *rule.AmountType == model.SweepAmountFullBalance:
		amount = available

	case *rule.AmountType == model.SweepAmountExcessAbove:
		if rule.ThresholdAmountMinor == nil {
			return 0, "threshold_amount_minor not set"
		}
		excess := available - *rule.ThresholdAmountMinor
		if excess <= 0 {
			return 0, fmt.Sprintf("balance %d does not exceed threshold %d", available, *rule.ThresholdAmountMinor)
		}
		amount = excess

	case *rule.AmountType == model.SweepAmountToTarget:
		if rule.TargetBalanceMinor == nil {
			return 0, "target_balance_minor not set"
		}
		if available <= *rule.TargetBalanceMinor {
			return 0, fmt.Sprintf("balance %d already at or below target %d", available, *rule.TargetBalanceMinor)
		}
		amount = available - *rule.TargetBalanceMinor
	}

	// Apply min/max limits.
	if rule.MinSingleSweepMinor != nil && amount < *rule.MinSingleSweepMinor {
		return 0, fmt.Sprintf("calculated sweep %d is below minimum %d", amount, *rule.MinSingleSweepMinor)
	}
	if rule.MaxSingleSweepMinor != nil && amount > *rule.MaxSingleSweepMinor {
		amount = *rule.MaxSingleSweepMinor
	}

	return amount, ""
}
