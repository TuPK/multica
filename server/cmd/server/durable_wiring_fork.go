package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/scheduler"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
	"log/slog"
)

func registerDurableWiring(schedulerMgr *scheduler.Manager, queries *db.Queries, pool *pgxpool.Pool, taskSvc *service.TaskService, h *handler.Handler, flags *featureflag.Service) {
	// The durable services announce their changes on the server's bus (spec 14.5).
	service.SetDurableEventBus(taskSvc.Bus)
	// Every minute: a transition into done opens a work outcome, and due outcomes are settled (durable spec 2.4).
	durableJury := service.NewJuryService(queries, pool, taskSvc)
	durableJury.Flags = flags
	durableChecks := &service.VerificationService{Queries: queries, TxStarter: pool, Tasks: taskSvc, Jury: durableJury, Flags: flags}
	trackRecords := &service.TrackRecordService{Queries: queries, TxStarter: pool, Flags: flags}
	durableDossier := &service.DossierService{Queries: queries, TxStarter: pool, Issues: h.IssueService, Flags: flags}
	durableOutcomes := &service.OutcomeService{Queries: queries, TxStarter: pool, Flags: flags, Verification: durableChecks, TrackRecords: trackRecords}
	if err := schedulerMgr.Register(scheduler.DurableOutcomeJob(durableOutcomes)); err != nil {
		slog.Error("scheduler: register durable outcome", "error", err)
	}
	if err := schedulerMgr.Register(scheduler.DurableSeatCleanupJob(durableDossier)); err != nil {
		slog.Error("scheduler: register durable seat cleanup", "error", err)
	}
	// Weekly: skills due a necessity test open one each, at most two per squad (durable spec 10.3).
	// Monthly: flow gates that pass the merge-or-drop threshold are counted (durable spec 10.4).
	if err := schedulerMgr.Register(scheduler.DurableNecessityJob(h.NecessityService())); err != nil {
		slog.Error("scheduler: register durable necessity", "error", err)
	}
	if err := schedulerMgr.Register(scheduler.DurableFlowStageJob(h.NecessityService())); err != nil {
		slog.Error("scheduler: register durable flow stage", "error", err)
	}
	durablePredictions := &service.PredictionService{Queries: queries, TxStarter: pool, Tasks: taskSvc, Flags: flags}
	if err := schedulerMgr.Register(scheduler.PrincipalLearningJob(durablePredictions)); err != nil {
		slog.Error("scheduler: register principal learning", "error", err)
	}
	// Every minute: one work_step per completed agent task, for the evolution view (durable plan Phase 0).
	durableSteps := &service.StepService{Queries: queries}
	if err := schedulerMgr.Register(scheduler.DurableStepJob(durableSteps)); err != nil {
		slog.Error("scheduler: register durable step", "error", err)
	}
	if err := schedulerMgr.Register(scheduler.DurableMetricJob(durableOutcomes)); err != nil {
		slog.Error("scheduler: register durable metric", "error", err)
	}
	// Hourly: agent checks start in batches, off the work path (durable plan Phase 5).
	if err := schedulerMgr.Register(scheduler.DurableCheckBatchJob(durableChecks)); err != nil {
		slog.Error("scheduler: register durable check batch", "error", err)
	}
	if err := schedulerMgr.Register(scheduler.DurableJuryTimeoutJob(durableJury)); err != nil {
		slog.Error("scheduler: register durable jury timeout", "error", err)
	}
	if h.DurableIntents() != nil {
		if err := schedulerMgr.Register(scheduler.DurableIntentExpiryJob(h.DurableIntents())); err != nil {
			slog.Error("scheduler: register durable intent expiry", "error", err)
		}
	}
	// Daily: every pair with a settled outcome in 90 days is recomputed (durable spec 3.2).
	if err := schedulerMgr.Register(scheduler.DurableTrackRecordJob(trackRecords)); err != nil {
		slog.Error("scheduler: register durable track record", "error", err)
	}
	// Daily: squads move inside their autonomy envelopes on evidence (durable spec 3.4).
	envelopes := &service.EnvelopeService{Queries: queries, TxStarter: pool, Flags: flags}
	if err := schedulerMgr.Register(scheduler.DurableEnvelopeJob(envelopes)); err != nil {
		slog.Error("scheduler: register durable envelope", "error", err)
	}
	// Daily: every workspace's Reach Map is recomputed from the last 30 days (durable spec 11.2).
	reach := &service.ReachService{Queries: queries, Issues: h.IssueService, Verification: durableChecks, Flags: flags}
	if err := schedulerMgr.Register(scheduler.DurableReachJob(reach)); err != nil {
		slog.Error("scheduler: register durable reach", "error", err)
	}
	registerDurableShadowJobs(schedulerMgr, taskSvc.Shadow)
	registerRegulationJobs(schedulerMgr, &service.RegulationWatch{Queries: queries, TxStarter: pool, Issues: h.IssueService, Flags: flags})
}
