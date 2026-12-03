// Command platform-server runs the platform management service: the API
// listener and the console listener, in one process.
package main

import (
	"context"
	"fmt"
	"github.com/TuPK/multica/platform-management/internal/legalhold"
	"github.com/TuPK/multica/platform-management/internal/quota"
	"github.com/TuPK/multica/platform-management/internal/signupapproval"
	"github.com/TuPK/multica/platform-management/internal/tenantstatus"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/TuPK/multica/platform-management/accountguard"
	"github.com/TuPK/multica/platform-management/internal/accountcache"
	"github.com/TuPK/multica/platform-management/internal/accountrequest"
	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/billingapi"
	"github.com/TuPK/multica/platform-management/internal/config"
	"github.com/TuPK/multica/platform-management/internal/console"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/deletionrequest"
	"github.com/TuPK/multica/platform-management/internal/einvoice"
	"github.com/TuPK/multica/platform-management/internal/entitlement"
	"github.com/TuPK/multica/platform-management/internal/fleet"
	"github.com/TuPK/multica/platform-management/internal/fleetadmin"
	"github.com/TuPK/multica/platform-management/internal/invoice"
	"github.com/TuPK/multica/platform-management/internal/jobs"
	"github.com/TuPK/multica/platform-management/internal/lifecycle"
	"github.com/TuPK/multica/platform-management/internal/mailer"
	"github.com/TuPK/multica/platform-management/internal/managedagent"
	"github.com/TuPK/multica/platform-management/internal/memberrequest"
	"github.com/TuPK/multica/platform-management/internal/mfa"
	"github.com/TuPK/multica/platform-management/internal/modelgateway"
	"github.com/TuPK/multica/platform-management/internal/money"
	"github.com/TuPK/multica/platform-management/internal/notification"
	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/refund"
	"github.com/TuPK/multica/platform-management/internal/paymentnotice"
	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/platformauth"
	"github.com/TuPK/multica/platform-management/internal/pricechange"
	"github.com/TuPK/multica/platform-management/internal/quotaalert"
	"github.com/TuPK/multica/platform-management/internal/schemacheck"
	"github.com/TuPK/multica/platform-management/internal/seat"
	"github.com/TuPK/multica/platform-management/internal/server"
	"github.com/TuPK/multica/platform-management/internal/staff"
	"github.com/TuPK/multica/platform-management/internal/subscription"
	"github.com/TuPK/multica/platform-management/internal/trust"
	"github.com/TuPK/multica/platform-management/internal/usage"
	"github.com/TuPK/multica/platform-management/internal/workspacestatus"
	"github.com/TuPK/multica/platform-management/workspacestate"
)

const (
	// consoleDistDir is relative to the working directory; the image's
	// WORKDIR holds console/dist next to the binary.
	consoleDistDir = "console/dist"

	startupTimeout  = 15 * time.Second
	shutdownGrace   = 10 * time.Second
	mailHTTPTimeout = 20 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("platform-server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer pool.Close()

	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return &config.Error{Variable: "REDIS_URL", Reason: "cannot be parsed as a Redis URL"}
	}
	rdb := redis.NewClient(redisOpts)
	defer rdb.Close()

	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	if err := pool.Ping(startCtx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	if err := schemacheck.Check(startCtx, pool, schemacheck.Required); err != nil {
		return err
	}

	// An empty plan table gets the embedded catalogue; a table with rows is
	// staff's and is left alone.
	planRunner := plan.NewPgxRunner(pool)
	if _, err := plan.SeedEnabled(startCtx, planRunner, slog.Default(), cfg.Billing.Currencies); err != nil {
		return fmt.Errorf("load the plan catalogue: %w", err)
	}

	queries := db.New(pool)
	store := staff.NewStore(queries)

	// The key must open what Delegora sealed, or no staff member can sign in.
	mfaCrypto, err := mfa.NewCrypto(cfg.MFASecretKey)
	if err != nil {
		return &config.Error{Variable: mfa.EnvKey, Reason: "is not a usable key"}
	}
	mfaStore := staff.NewMFAStore(queries)
	if err := mfa.CheckKey(startCtx, mfaCrypto, mfaStore); err != nil {
		return err
	}

	// With no payment account stored the key may be unset; with rows it must open them.
	if err := paymentaccount.CheckKey(startCtx, cfg.PaymentConfigKey, queries); err != nil {
		return err
	}

	seeder := staff.NewSeeder(queries, cfg.AdminEmails, slog.Default())
	// An administrator without a Delegora account is logged and skipped; only a
	// database error stops the start.
	if err := seeder.SeedAll(startCtx); err != nil {
		return err
	}

	var smtpDialer mailer.SMTPDialer
	if cfg.Email.Provider == config.ProviderSMTP {
		smtpDialer = mailer.NewSMTPDialer(cfg.Email)
	}
	// With no provider (allowed only with a dev code) the sign-in handler gets
	// a nil Mailer and sends nothing, and the console sends no reset notice.
	var signInMail platformauth.Mailer
	var consoleMail console.Mailer
	var welcomeMail accountrequest.WelcomeMailer
	var deletionMail deletionrequest.DeletionMailer
	var signupApprovalMail signupapproval.Mailer
	var meteringMail managedagent.MeteringMailer
	var paymentAccountMail console.PaymentAccountMailer
	if cfg.Email.Provider != "" {
		m, err := mailer.New(cfg.Email, &http.Client{Timeout: mailHTTPTimeout}, smtpDialer, slog.Default())
		if err != nil {
			return err
		}
		signInMail = m
		consoleMail = m
		welcomeMail = m
		deletionMail = m
		signupApprovalMail = m
		meteringMail = m
		paymentAccountMail = m
	}
	accountCache := accountcache.NewCache(rdb)
	guard := accountguard.New(store, accountCache)
	auth := platformauth.New(platformauth.Deps{
		Config: platformauth.Config{
			SessionSecret:  cfg.SessionSecret,
			ConsoleOrigin:  cfg.ConsoleOrigin,
			ConsoleOrigins: cfg.ConsoleOrigins,
			SecureCookies:  cfg.SecureCookies,
			AdminCIDRs:     cfg.AdminCIDRs,
			AdminEmails:    cfg.AdminEmails,

			DevVerificationCode: cfg.DevVerificationCode,
		},
		Directory: store,
		Seeder:    seeder,
		Guard:     guard,
		Codes:     platformauth.NewRedisCodes(rdb),
		Limiter:   platformauth.NewRedisLimiter(rdb),
		Mailer:    signInMail,
		MFA:       mfaStore,
		Crypto:    mfaCrypto,
		Log:       slog.Default(),
	})

	// The entitlement policy, and the staff writes that clear its cache.
	policy := entitlement.NewService(entitlement.NewPgxLoader(pool), time.Now, slog.Default())
	billingAPI := subscription.NewConsole(subscription.ConsoleDeps{
		RequireStaff:      auth.RequirePlatformStaff,
		RequireOrigin:     auth.RequireOrigin,
		Plans:             plan.NewPgxReader(pool),
		PlanHistory:       plan.NewPgxReader(pool),
		Tenants:           subscription.NewPgxTenantWorkspaces(pool),
		PlanRunner:        planRunner,
		Subscriptions:     subscription.NewService(subscription.NewPgxRunner(pool), policy),
		Profiles:          subscription.NewProfileService(subscription.NewPgxProfileRunner(pool)),
		Emails:            store,
		Cache:             policy,
		EnabledCurrencies: cfg.Billing.Currencies,
		Log:               slog.Default(),
	})

	// The routes Delegora's clients call. The billing routes carry X-User-ID and
	// no credential, so they run behind the trusted-peer rule.
	peers := trust.New(cfg.TrustedCIDRs)
	billingReads := subscription.NewAPI(subscription.APIDeps{
		Subscriptions: subscription.NewPgxReader(pool),
		Plans:         plan.NewPgxReader(pool),
		Members:       subscription.NewPgxMembers(pool),
		Pending:       subscription.NewPgxPending(pool),
		PriceChanges:  pricechange.NewPgxStore(pool),
		Usage:         usage.NewView(pool, cfg.Billing.BusinessDiscountRequiresVerification),
		Log:           slog.Default(),
	}).Handler(peers.RequireUser)
	routes := []server.Route{{Pattern: entitlement.PolicyPattern, Handler: policy.Handler()}}
	for _, pattern := range subscription.APIPatterns {
		routes = append(routes, server.Route{Pattern: pattern, Handler: billingReads})
	}
	billingProfile := subscription.NewProfileAPI(subscription.ProfileAPIDeps{
		Service:  subscription.NewProfileService(subscription.NewPgxProfileRunner(pool)),
		Profiles: subscription.NewPgxProfiles(pool),
		Members:  subscription.NewPgxMembers(pool),
		Log:      slog.Default(),
	}).Handler(peers.RequireUser)
	routes = append(routes,
		server.Route{Pattern: subscription.ProfilePattern, Handler: billingProfile},
		server.Route{Pattern: subscription.ProfileReadPattern, Handler: billingProfile})
	// New orders take the name of the default currency's provider. Confirmation by the webhook
	// is wired in P42.4 and P42.5; until then staff confirm them in the console.
	_, defaultProvider, err := cfg.Payments.Registry.ForCurrency(money.Default)
	if err != nil {
		return err
	}
	orders, err := billing.New(billing.Deps{
		Runner: billing.NewPgxRunner(pool), Provider: defaultProvider,
		Workspaces: workspacestate.New(nil, accountCache), Entitlements: policy, Log: slog.Default(),
	})
	if err != nil {
		return err
	}

	reconciler := billing.NewReconciler(orders, billing.NewPgxReconcileStore(pool))

	// Step 3 of an account request and its welcome (spec 7b.5). With no email
	// provider the job still finishes the accounts and sends no welcome.
	accountFinalizer, err := accountrequest.NewFinalizer(accountrequest.FinalizerDeps{
		Store: accountrequest.NewPgxFinalizeStore(pool), Plans: plan.NewPgxReader(pool), Cache: policy,
		Mailer: welcomeMail, AppURL: cfg.AppURL, Log: slog.Default(),
	})
	if err != nil {
		return err
	}

	einvoices, err := newEinvoiceService(cfg, invoice.NewPgxStore(pool))
	if err != nil {
		return err
	}

	// The console confirms orders through the same service that creates them.
	approvalActions := map[string]bool{}
	for _, name := range cfg.ApprovalActions {
		approvalActions[name] = true
	}
	deletions := deletionrequest.New(deletionrequest.Deps{
		Runner: deletionrequest.NewPgxRunner(pool), Reader: deletionrequest.NewPgxReader(pool),
		Cache: guard, Accounts: accountChanges{cache: guard, pub: accountcache.NewPublisher(rdb)},
		Owners: deletionrequest.NewPgxReader(pool), Mail: deletionMail, Log: slog.Default(),
		ApprovalActions: approvalActions,
	})
	// The lifecycle mail sender: the price-change notices, the quota warnings and
	// the quota result emails use it; nil sends none.
	var noticeSender lifecycle.Sender
	if cfg.Email.Provider != "" {
		sender, err := lifecycle.NewMailSender(cfg.Email, &http.Client{Timeout: mailHTTPTimeout}, smtpDialer, time.Now, slog.Default())
		if err != nil {
			return err
		}
		noticeSender = sender
	}
	// Managed agents (platform API Phase 1). The Delegora server API is called only
	// when both of its settings are set; without them a create or a name or model
	// change answers 503, and the cap, pause and resume still work.
	var managedServer managedagent.Server
	if cfg.ManagedAgent.Configured() {
		managedServer = managedagent.NewClient(cfg.ManagedAgent.APIBaseURL, cfg.ManagedAgent.OperatorToken)
	}
	// Phase 2: the billing store, and the notice of metering to the owners and admins
	// of a workspace. With no email provider the switch to metering is refused.
	managedAgents := managedagent.New(managedagent.Deps{
		Store: managedagent.NewPgxStore(pool), Server: managedServer, Log: slog.Default(),
		Billing: managedagent.NewPgxBilling(pool), Mail: meteringMail, Contacts: lifecycle.NewPgxStore(pool),
	})
	notifications := notification.New(pool)
	// Without PLATFORM_PAYMENT_CONFIG_KEY the payment account routes list, approve and
	// retire, and answer 503 where a version must be sealed or opened.
	var paymentCipher *paymentaccount.Cipher
	if len(cfg.PaymentConfigKey) > 0 {
		paymentCipher, err = paymentaccount.NewCipher(cfg.PaymentConfigKey, paymentaccount.CurrentKeyID)
		if err != nil {
			return &config.Error{Variable: paymentaccount.EnvKey, Reason: "is not a usable key"}
		}
	}
	paymentAccounts := paymentaccount.NewService(pool, paymentCipher)
	// The managed machines. Without PLATFORM_FLEET_API_URL the console's fleet routes
	// answer 503. Without PLATFORM_FLEET_DRIVER=docker no machine host driver is
	// wired, so a create, stop or removal from the console fails with a 502 and no
	// sweep runs.
	fleetDriver := newFleetDriver(cfg.Fleet)
	capStore := modelgateway.NewPgCapStore(pool)
	var fleetOps console.FleetOps
	var fleetMetrics *fleet.Metrics
	if cfg.Fleet.Configured() {
		fleetStore := fleet.NewStore(pool)
		var fleetAdmin *fleetadmin.Admin
		fleetMetrics = fleet.NewMetrics(fleet.MetricsSource{
			Running: func(ctx context.Context) (int, error) { return fleetAdmin.Running(ctx) },
			Usage:   func(ctx context.Context) (fleet.UsageSnapshot, error) { return fleetAdmin.UsageSnapshot(ctx) },
		})
		fleetQueue, closeFleetQueue, err := newFleetQueue(ctx, cfg.Fleet)
		if err != nil {
			return err
		}
		defer closeFleetQueue()
		fleetNodes := fleet.NewService(fleet.ServiceDeps{
			Store: fleetStore, Driver: fleetDriver, Queue: fleetQueue, Observer: fleetMetrics,
			APIURL: cfg.Fleet.APIURL, GatewayURL: cfg.Fleet.GatewayURL, TokenTTL: cfg.Fleet.TokenTTL,
			MaxNodes: cfg.Fleet.MaxNodes, Log: slog.Default(),
		})
		fleetAdmin = fleetadmin.New(fleetadmin.Deps{
			Nodes: fleetNodes, Lister: fleetStore, Usage: modelgateway.NewPgStore(pool),
			Caps: capStore, Audit: fleet.AuditWriter(pool), Log: slog.Default(),
		})
		fleetOps = fleetAdmin
		if cfg.Fleet.Driver == config.FleetDriverDocker {
			sweepCtx, stopSweep := context.WithCancel(ctx)
			sweepDone := make(chan struct{})
			go func() {
				defer close(sweepDone)
				fleetNodes.Run(sweepCtx, fleetSweepEvery)
			}()
			defer func() {
				stopSweep()
				<-sweepDone
			}()
		}
	}
	consoleAPI := console.New(console.Deps{
		Fleet:         fleetOps,
		RequireStaff:  auth.RequirePlatformStaff,
		QuotaMail:     noticeSender,
		RequireOrigin: auth.RequireOrigin,
		RateCounter:   console.RedisRateCounter{RDB: rdb},
		Reader:        console.NewPgxReader(pool),
		Runner:        console.NewPgxRunner(pool),
		Workspaces: workspacestatus.New(workspacestatus.NewPgxRunner(pool),
			workspacestate.New(nil, accountCache), slog.Default()),
		Cache:      guard,
		Notifier:   accountcache.NewPublisher(rdb),
		Payments:   orders,
		Reconciler: reconciler,
		Members: memberrequest.New(memberrequest.Deps{
			Runner: memberrequest.NewPgxRunner(pool), Reader: memberrequest.NewPgxReader(pool),
			Seats: memberSeats{seat.NewService(seat.NewPgxRunner(pool), time.Now)}, Log: slog.Default(),
		}),
		Deletions:       deletions,
		Quota: quota.New(quota.Deps{Pool: pool, Cache: policy}),
		Notifications: notifications,
		SignupApprovals: signupapproval.New(signupapproval.Deps{
			Pool: pool, Mailer: signupApprovalMail, AppURL: cfg.AppURL, Log: slog.Default(),
		}),
		TenantStatuses: tenantstatus.New(pool, guard),
		LegalHolds:      legalhold.New(pool),
		ManagedAgents:   managedAgents,
		Accounts: accountrequest.New(accountrequest.Deps{
			Runner: accountrequest.NewPgxRunner(pool), Reader: accountrequest.NewPgxReader(pool),
			Plans: plan.NewPgxReader(pool), Limiter: platformauth.NewRedisLimiter(rdb),
			CreatePerHour: cfg.AccountCreatePerHour, IndividualMaxSeats: cfg.IndividualMaxSeats,
			Welcome: accountFinalizer,
		}),
		Einvoices: einvoices,
		PaymentAccounts:    paymentAccounts,
		PaymentAccountMail: paymentAccountMail,
		Refunds:            refund.New(pool, policy),
		Logins:    console.NewPgxLogins(pool),
		Emails:    store,
		Mailer:    consoleMail,
		Log:       slog.Default(),
	})

	// Self-service changes and cancellations (spec 7b.1). The order of a charged
	// change is written by the same billing service that creates the others.
	planChanges := subscription.NewPlanChanges(subscription.NewPgxRunner(pool), policy,
		subscription.NewPgxPendingOrders(pool), time.Now)
	billingWrites, err := billingapi.New(billingapi.Deps{
		Changes:            planChanges,
		ChangeOrders:       orders,
		IndividualMaxSeats: cfg.IndividualMaxSeats,
		Subscriptions:      subscription.NewPgxReader(pool),
		Plans:              plan.NewPgxReader(pool),
		Members:            subscription.NewPgxMembers(pool),
		Orders:             billing.CurrencyGate{Registry: cfg.Payments.Registry, Next: orders},
		Activator:          orders,
		Workspaces:         billingapi.NewPgxWorkspaces(pool),
		UsageDebts:         subscription.NewPgxPendingOrders(pool),
		PendingOrders:      billingapi.NewPgxPendingOrderReader(pool),
		Accounts:           paymentaccount.NewReader(pool, paymentCipher),
		Providers:          cfg.Payments.Registry,
		VATRate:            cfg.Billing.VATRate,
		AppURL:             cfg.AppURL,
		Log:                slog.Default(),
	})
	if err != nil {
		return err
	}
	billingWritesHandler := billingWrites.Handler(peers.RequireUser)
	for _, pattern := range billingapi.Patterns {
		routes = append(routes, server.Route{Pattern: pattern, Handler: billingWritesHandler})
	}
	// The seat protocol of Delegora's seat client. It takes no credential, like
	// the entitlement policy route.
	seatAPI := seat.NewHandler(seat.NewService(seat.NewPgxRunner(pool), time.Now), slog.Default()).Mux()
	for _, pattern := range seat.Patterns {
		routes = append(routes, server.Route{Pattern: pattern, Handler: seatAPI})
	}
	// The managed machines (/api/v1/nodes and /api/v1/pat/verify). Both stay on
	// the API listener, which is internal; the verify route takes no credential.
	// Until a machine host driver exists, creating a machine fails with a 502.
	if cfg.Fleet.Configured() {
		fleetAPI := fleet.NewAPI(fleet.APIDeps{
			Store: fleet.NewStore(pool), Driver: fleetDriver,
			APIURL: cfg.Fleet.APIURL, GatewayURL: cfg.Fleet.GatewayURL, TokenTTL: cfg.Fleet.TokenTTL,
			Observer: fleetMetrics, Log: slog.Default(),
		})
		fleetNodes := fleetAPI.NodesHandler(peers.RequireUser)
		for _, pattern := range fleet.NodePatterns {
			routes = append(routes, server.Route{Pattern: pattern, Handler: fleetNodes})
		}
		routes = append(routes, server.Route{Pattern: fleet.VerifyPattern, Handler: fleetAPI.VerifyHandler()})
		// The fleet metrics, on the API listener only: ratios and counts, no identifiers.
		routes = append(routes, server.Route{Pattern: fleet.MetricsPattern, Handler: fleetMetrics.Handler()})

		// The model gateway. It authenticates a node by the same token store as the
		// verify route, and refuses every request until both caps are set in the console.
		// The caps are read from platform_model_cap, and a read is reused for 30 seconds.
		prices := make(modelgateway.Prices, len(cfg.ModelGateway.Prices))
		for model, p := range cfg.ModelGateway.Prices {
			prices[model] = modelgateway.Price(p)
		}
		gateway, err := modelgateway.New(modelgateway.Deps{
			Verifier: fleet.NewStore(pool), Store: modelgateway.NewPgStore(pool),
			Caps: modelgateway.NewCachedCaps(capStore, modelgateway.MaxCapAge, nil),
			Config: modelgateway.Config{
				UpstreamURL: cfg.ModelGateway.UpstreamURL, UpstreamKey: cfg.ModelGateway.UpstreamKey,
				Prices: prices,
			},
			Log: slog.Default(),
		})
		if err != nil {
			return err
		}
		routes = append(routes, server.Route{Pattern: modelgateway.Pattern, Handler: gateway})
		if cfg.ModelGateway.UpstreamKey == "" {
			slog.Warn("the model gateway refuses every request: the provider key is not configured")
		}
	}

	// The background jobs. Each takes an advisory lock by name, so several
	// platform instances share one schedule.
	runner := jobs.New(jobs.NewPoolLocker(pool))
	// The approval expiry runs every minute (spec R6 section 3c.6, rule 4).
	if err := runner.Register("deletion_approval_expiry", time.Minute, func(ctx context.Context) error {
		_, err := deletions.ExpireApprovals(ctx)
		return err
	}); err != nil {
		return err
	}
	// The bell: one notice per staff member for each queue item that waits (see internal/notification).
	if err := runner.Register(notification.JobName, notification.Interval, notifications.Job()); err != nil {
		return err
	}
	orderExpiry, err := lifecycle.NewOrderExpirer(lifecycle.NewPgxStore(pool), slog.Default())
	if err != nil {
		return err
	}
	if err := runner.Register(lifecycle.OrderExpiryJobName, lifecycle.OrderExpiryInterval, orderExpiry.Job(time.Now)); err != nil {
		return err
	}
	if welcomeMail == nil {
		slog.Warn("account welcome emails are off: no email provider is configured")
	}
	if err := runner.RegisterAccountRequestFinalize(accountFinalizer.RunOnce); err != nil {
		return err
	}
	if cfg.Email.Provider == "" {
		slog.Warn("lifecycle notices are off: no email provider is configured")
	} else {
		lifecycleJob, err := lifecycle.New(lifecycle.Deps{
			Store: lifecycle.NewPgxStore(pool), Mail: noticeSender,
			Workspaces: workspacestate.New(nil, accountCache), Entitlements: policy,
			AppURL: cfg.AppURL, UsageDueDays: cfg.Billing.UsageDueDays, Log: slog.Default(),
		})
		if err != nil {
			return err
		}
		if err := runner.Register(lifecycle.JobName, lifecycle.Interval, lifecycleJob.Job(time.Now)); err != nil {
			return err
		}
	}

	// The usage jobs (spec 7b.3). The rating sends the 80 percent notice through
	// the lifecycle mail sender; nil sends none.
	usageRater := usage.NewRater(pool, usage.RaterConfig{
		RequireVerification: cfg.Billing.BusinessDiscountRequiresVerification,
		VATRate:             cfg.Billing.VATRate, Mail: noticeSender, AppURL: cfg.AppURL,
	})
	if err := runner.Register(usage.JobName, usage.Interval, usageRater.Job(time.Now)); err != nil {
		return err
	}
	usageInvoicer := usage.NewInvoicer(pool, usage.InvoicerConfig{VATRate: cfg.Billing.VATRate, MinInvoice: cfg.Billing.UsageMinInvoice})
	if err := runner.Register(usage.JobNameInvoicing, usage.Interval, usageInvoicer.Job(time.Now)); err != nil {
		return err
	}

	// The quota warnings at 80 and 100 percent of a counted limit (spec R6
	// section 3c.5). They use the lifecycle mail sender; nil sends none.
	quotaJob := quotaalert.Job{Source: quotaalert.NewPgxSource(pool), Notices: lifecycle.NewPgxStore(pool), Mail: noticeSender, AppURL: cfg.AppURL}
	if err := runner.Register(quotaalert.JobName, quotaalert.Interval, quotaJob.Job(time.Now)); err != nil {
		return err
	}

	// The plan price-change schedule (spec 7b.4): the apply job and the staff routes.
	priceSvc, err := pricechange.New(pricechange.Deps{
		Store: pricechange.NewPgxStore(pool), Mail: noticeSender, Cache: policy,
		Settings: priceSettings(cfg), AppURL: cfg.AppURL, Log: slog.Default(),
	})
	if err != nil {
		return err
	}
	if err := runner.Register(pricechange.JobName, pricechange.Interval, priceSvc.Job(time.Now)); err != nil {
		return err
	}
	if err := registerPaymentJobs(runner, reconciler, einvoices); err != nil {
		return err
	}
	priceChanges := pricechange.NewHandler(pricechange.HandlerDeps{
		RequireStaff: auth.RequirePlatformStaff, RequireOrigin: auth.RequireOrigin,
		Service: priceSvc, Emails: store, Log: slog.Default(),
	})
	platformHandler := newPlatformMux(priceChanges, server.NewPlatformHandler(auth, consoleAPI, billingAPI))

	apiLn, err := net.Listen("tcp", ":"+cfg.APIPort)
	if err != nil {
		return fmt.Errorf("listen on PLATFORM_API_PORT: %w", err)
	}
	consoleLn, err := net.Listen("tcp", ":"+cfg.ConsolePort)
	if err != nil {
		apiLn.Close()
		return fmt.Errorf("listen on PLATFORM_CONSOLE_PORT: %w", err)
	}
	var webhookLn net.Listener
	if cfg.Payments.WebhookPort != "" {
		webhookLn, err = net.Listen("tcp", ":"+cfg.Payments.WebhookPort)
		if err != nil {
			apiLn.Close()
			consoleLn.Close()
			return fmt.Errorf("listen on PLATFORM_WEBHOOK_PORT: %w", err)
		}
	}

	health := server.HealthHandler(
		server.Check{Name: "database", Ping: pool.Ping},
		server.Check{Name: "redis", Ping: func(ctx context.Context) error { return rdb.Ping(ctx).Err() }},
	)
	// The console reaches the API through the API's own socket, on loopback.
	apiURL := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", cfg.APIPort)}

	slog.Info("platform-server starting", "api_port", cfg.APIPort, "console_port", cfg.ConsolePort)
	jobsCtx, stopJobs := context.WithCancel(ctx)
	jobsDone := make(chan struct{})
	go func() {
		defer close(jobsDone)
		_ = runner.Run(jobsCtx)
	}()
	listeners := []server.Listener{
		{Name: "api", Listener: apiLn, Handler: server.NewAPIHandler(peers, health, platformHandler, routes...)},
		{Name: "console", Listener: consoleLn, Handler: server.NewConsoleHandler(health, apiURL, consoleDistDir)},
	}
	if webhookLn != nil {
		listeners = append(listeners, server.Listener{Name: "webhook", Listener: webhookLn, Handler: billing.NewWebhookHandler(billing.WebhookDeps{
			Registry: cfg.Payments.Registry, Notices: paymentnotice.NewPgxStore(pool), Reconciler: reconciler, Log: slog.Default(),
			Currencies: cfg.Billing.Currencies, Verifier: paymentAccounts,
		})})
	}
	err = server.Serve(ctx, shutdownGrace, listeners...)
	stopJobs()
	<-jobsDone
	// Let a code that was just requested finish sending.
	auth.Wait()
	return err
}

// fleetSweepEvery is how often the machine lifecycle runs when the Docker
// driver is on.
const fleetSweepEvery = time.Minute

// newFleetDriver returns the Docker Engine driver when PLATFORM_FLEET_DRIVER is
// "docker", and the driver that refuses every call otherwise.
func newFleetDriver(f config.Fleet) fleet.Driver {
	if f.Driver == config.FleetDriverDocker {
		return fleet.NewDockerDriver(fleet.DockerConfig{})
	}
	return fleet.UnavailableDriver{}
}

// newFleetQueue returns the read-only queue reader only when the Docker driver
// is on and PLATFORM_FLEET_QUEUE_DSN is set; otherwise the lifecycle sees no
// queue and stops no machine for idleness. The returned func releases the reader.
func newFleetQueue(ctx context.Context, f config.Fleet) (fleet.QueueReader, func(), error) {
	if f.Driver != config.FleetDriverDocker || f.QueueDSN == "" {
		return fleet.NoQueue{}, func() {}, nil
	}
	q, err := fleet.NewPGQueue(ctx, f.QueueDSN)
	if err != nil {
		return nil, nil, err
	}
	return q, q.Close, nil
}

// newPlatformMux routes the price-change staff routes to priceChanges. A PUT to
// /api/platform/plans/{key} that carries a price field is refused with
// price_field_via_schedule before the console sees it (spec 7b.4 rule 2). The
// refusal sits here, not in the console, because the console's package cannot
// import pricechange without a cycle. Every other path goes to rest.
func newPlatformMux(priceChanges, rest http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, pattern := range pricechange.Patterns {
		mux.Handle(pattern, priceChanges)
	}
	mux.Handle("/api/platform/plans/{key}", pricechange.RefusePriceFields(rest))
	mux.Handle("/", rest)
	return mux
}

// priceSettings returns the price-change limits of the configuration.
func priceSettings(cfg config.Config) pricechange.Settings {
	return pricechange.Settings{NoticeDays: cfg.Price.NoticeDays, ConfirmPct: cfg.Price.ConfirmPct, Max: cfg.Price.Max}
}

// newEinvoiceService builds the e-invoice service. With no provider configured
// the provider is nil and the service stays off (spec 7.3 rule 9).
func newEinvoiceService(cfg config.Config, store invoice.Store) (*invoice.Service, error) {
	e := cfg.Einvoice
	if e.Provider != "sepay" {
		return invoice.NewService(store, nil, invoice.Config{}), nil
	}
	taxRate, err := cfg.Billing.VATRateOf(money.Default).Percent()
	if err != nil {
		return nil, fmt.Errorf("BILLING_VAT_RATE: %w", err)
	}
	provider, err := einvoice.New(einvoice.Config{
		BaseURL: e.SepayBaseURL, APIKey: e.SepayAPIKey, ProviderAccountID: e.SepayProviderAccountID, TaxRate: taxRate,
	})
	if err != nil {
		return nil, err
	}
	return invoice.NewService(store, provider, invoice.Config{StartAt: e.StartAt, MaxAttempts: e.MaxAttempts}), nil
}

// memberSeats frees the seat a canceled member request may hold, through the
// platform's own seat service.
type memberSeats struct{ svc *seat.Service }

func (m memberSeats) Release(ctx context.Context, workspaceID, token string) error {
	_, err := m.svc.Release(ctx, workspaceID, token)
	return err
}

// accountChanges is the deletionrequest.AccountNotifier: it drops the cached account
// state and publishes the change to the Delegora server, as the console does.
type accountChanges struct {
	cache interface {
		Invalidate(ctx context.Context, userID string) error
	}
	pub interface {
		Publish(ctx context.Context, userID, kind string) error
	}
}

func (a accountChanges) Invalidate(ctx context.Context, userID string) error {
	return a.cache.Invalidate(ctx, userID)
}

func (a accountChanges) Publish(ctx context.Context, userID, kind string) error {
	return a.pub.Publish(ctx, userID, kind)
}
