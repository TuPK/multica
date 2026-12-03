// Package config reads and validates the platform service's environment.
package config

import (
	"encoding/json"
	"errors"
	"math"
	"net/mail"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/mfa"
	"github.com/TuPK/multica/platform-management/internal/money"
	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

const (
	defaultAPIPort     = "8095"
	defaultConsolePort = "30001"
	defaultSMTPPort    = "25"

	defaultConsoleOrigin = "http://localhost:30001"

	minSessionSecretBytes = 32

	// EmailVariable names the email requirement in an Error when no provider
	// is configured: either of the two variables starts a provider.
	EmailVariable = "RESEND_API_KEY or SMTP_HOST"
)

// Email providers. SMTP wins when both are configured, as in the Delegora
// server's email service.
const (
	ProviderResend = "resend"
	ProviderSMTP   = "smtp"
)

// Error is the one error type Load returns. Variable names the environment
// variable at fault; Reason never contains the variable's value.
type Error struct {
	Variable string
	Reason   string
}

func (e *Error) Error() string { return e.Variable + ": " + e.Reason }

// Email holds the settings for the provider that was configured. The sender
// itself is not part of this package.
type Email struct {
	Provider string
	// From is the sender address: RESEND_FROM_EMAIL for Resend,
	// SMTP_FROM_EMAIL for SMTP.
	From string

	ResendAPIKey string

	SMTPHost        string
	SMTPPort        string
	SMTPUsername    string
	SMTPPassword    string
	SMTPTLSImplicit bool
	SMTPTLSInsecure bool
	// SMTPEHLOName is the raw SMTP_EHLO_NAME; the sender chooses the fallback.
	SMTPEHLOName string
}

// Billing holds the order settings.
type Billing struct {
	// VATRate is BILLING_VAT_RATE; 0.10 when it is not set.
	VATRate billing.Rate
	// Currencies is PLATFORM_CURRENCIES: the currencies the platform sells in,
	// lower case, in the order given; only the default currency when it is not
	// set. Amounts are minor units of the plan currency.
	Currencies []string
	// BusinessDiscountRequiresVerification is PLATFORM_BUSINESS_DISCOUNT_REQUIRES_VERIFICATION;
	// true when it is not set. With it on, the Business discount on usage
	// charges applies only to a verified billing profile (spec D45).
	BusinessDiscountRequiresVerification bool
	// UsageDueDays is PLATFORM_USAGE_DUE_DAYS: the days a usage invoice may stay
	// unpaid before the subscription goes past_due; 7 when it is not set.
	UsageDueDays int
	// UsageMinInvoice is PLATFORM_USAGE_MIN_INVOICE: the smallest monthly usage
	// invoice, in the currency's smallest unit; 10000 when it is not set. Less
	// carries over to the next month.
	UsageMinInvoice int64
}

// VATRateOf returns the VAT rate for a currency. Only the default currency has
// BILLING_VAT_RATE; any other currency is 0 (spec 7.4 rule 4). No
// BILLING_VAT_RATE_<CURRENCY> variable is read yet, as the default currency is
// the only one enabled by default.
func (b Billing) VATRateOf(currency string) billing.Rate {
	if currency == money.Default {
		return b.VATRate
	}
	zero, _ := billing.ParseRate("0") // constant input, cannot fail
	return zero
}

// Price holds the limits of a plan price change (spec 7b.4 rules 4, 5 and 7).
type Price struct {
	// NoticeDays is PLATFORM_PRICE_NOTICE_DAYS: the days of notice before a
	// price increase takes effect for paid subscribers; 30 when it is not set.
	NoticeDays int
	// ConfirmPct is PLATFORM_PRICE_CONFIRM_PCT: the change, in percent, above
	// which the admin must confirm; 50 when it is not set.
	ConfirmPct int
	// Max is PLATFORM_PRICE_MAX: the largest price of one unit; 1000000000
	// when it is not set.
	Max int64
}

// Payments holds the payment provider settings (spec 7.2).
type Payments struct {
	// Registry maps each currency to its provider, from PAYMENT_PROVIDERS and
	// PAYMENT_WEBHOOK_SECRET_<NAME>.
	Registry *billing.Registry
	// WebhookPort is PLATFORM_WEBHOOK_PORT; empty means the webhook listener is off.
	WebhookPort string
	// WebhookMaxBytes is PAYMENT_WEBHOOK_MAX_BYTES: the body limit of a webhook
	// notice in bytes; 65536 when it is not set.
	WebhookMaxBytes int64
}

// Einvoice holds the e-invoice provider settings (spec 7.3). The provider is
// off when Provider is empty.
type Einvoice struct {
	// Provider is PLATFORM_EINVOICE_PROVIDER: empty or "sepay".
	Provider string
	// SepayAPIKey is PLATFORM_EINVOICE_SEPAY_API_KEY, as client_id:client_secret.
	SepayAPIKey string
	// SepayBaseURL is PLATFORM_EINVOICE_SEPAY_BASE_URL.
	SepayBaseURL string
	// SepayProviderAccountID is PLATFORM_EINVOICE_SEPAY_PROVIDER_ACCOUNT_ID.
	SepayProviderAccountID string
	// StartAt is PLATFORM_EINVOICE_START_AT: orders paid before it get no invoice.
	StartAt time.Time
	// MaxAttempts is PLATFORM_EINVOICE_MAX_ATTEMPTS; 8 when it is not set.
	MaxAttempts int
}

// Fleet holds the settings of the managed machines. Without APIURL the fleet
// routes are not served and the platform offers no machines.
type Fleet struct {
	// APIURL is PLATFORM_FLEET_API_URL: the public address of the Delegora API,
	// which a machine is given to call. Empty turns the fleet off.
	APIURL string
	// GatewayURL is PLATFORM_FLEET_GATEWAY_URL: the address of the model gateway
	// a machine is given. Optional.
	GatewayURL string
	// TokenTTL is PLATFORM_FLEET_TOKEN_TTL: how long a new node token is valid.
	// Default 720h.
	TokenTTL time.Duration
	// MaxNodes is PLATFORM_FLEET_MAX_NODES: how many machines may hold a running
	// container. Default 0, which creates none until an operator sets a number.
	MaxNodes int
	// QueueDSN is PLATFORM_FLEET_QUEUE_DSN: a connection string for the Delegora
	// server database, read-only use, to see the task queue. Empty means the
	// queue cannot be read; the lifecycle then stops no machine for idleness.
	QueueDSN string
}

// Configured reports whether the fleet is on.
func (f Fleet) Configured() bool { return f.APIURL != "" }

// ManagedAgent holds the settings the platform writes managed agents through.
// Both are optional. Without either,
// a create or a name or model change answers 503 managed_agent_api_unconfigured;
// the cap, pause and resume need no server call and still work.
type ManagedAgent struct {
	// APIBaseURL is DELEGORA_API_BASE_URL: the Delegora server's address, with no
	// trailing slash.
	APIBaseURL string
	// OperatorToken is MANAGED_AGENT_OPERATOR_TOKEN: a personal access token of the
	// operator account, starting mul_. It is sent only as a bearer header and is
	// never logged.
	OperatorToken string
}

// Configured reports whether the server API can be called: both settings are set.
func (m ManagedAgent) Configured() bool { return m.APIBaseURL != "" && m.OperatorToken != "" }

type Config struct {
	Billing       Billing
	Einvoice      Einvoice
	Fleet         Fleet
	ModelGateway  ModelGateway
	ManagedAgent  ManagedAgent
	Payments      Payments
	Price         Price
	DatabaseURL   string
	RedisURL      string
	AdminEmails   []string
	SessionSecret string
	// MFASecretKey is DELEGORA_MFA_SECRET_KEY decoded: the key Delegora seals
	// TOTP secrets with, shared so the console can check staff codes.
	MFASecretKey []byte
	// PaymentConfigKey is PLATFORM_PAYMENT_CONFIG_KEY decoded, or nil when unset.
	// Unset is allowed while platform_payment_account is empty; the start check in
	// paymentaccount.CheckKey refuses a table with rows and no key.
	PaymentConfigKey []byte
	APIPort          string
	ConsolePort      string
	Email            Email
	// DevVerificationCode is PLATFORM_DEV_VERIFICATION_CODE: empty, or six
	// digits that staff sign in with in development. Never set in production.
	DevVerificationCode string
	FrontendOrigin      string
	// AppURL is the origin of the Delegora web app, as scheme://host[:port],
	// lower case and without a trailing slash. The billing routes build the
	// address of an order page from it.
	AppURL string

	// AdminCIDRs restricts the console to these networks. Empty means no
	// restriction.
	AdminCIDRs []netip.Prefix
	// TrustedCIDRs are the networks from which the API believes X-User-ID. The
	// default is the loopback and RFC 1918 private ranges.
	TrustedCIDRs []netip.Prefix
	// ConsoleOrigin is the console's origin as scheme://host[:port], lower
	// case and without a trailing slash: the first of ConsoleOrigins.
	ConsoleOrigin string
	// ConsoleOrigins lists every origin the console may be opened from. The
	// console is often reached by a LAN address as well as localhost.
	ConsoleOrigins []string
	// SecureCookies sets the Secure attribute on the session cookie.
	SecureCookies bool
	// APIRateCeiling is PLATFORM_API_RATE_CEILING: the API rate per minute a
	// limited plan gets when it leaves the rate empty (spec 7b.3 rule 2).
	APIRateCeiling int64
	// AccountCreatePerHour is PLATFORM_ACCOUNT_CREATE_PER_HOUR: the account
	// requests one staff member may create in an hour (spec 7b.5 rule 1).
	AccountCreatePerHour int
	// IndividualMaxSeats is PLATFORM_INDIVIDUAL_MAX_SEATS: the most seats an
	// individual account may be created with (spec 7b.1, 7b.5 rule 6).
	IndividualMaxSeats int
	// ApprovalActions is PLATFORM_APPROVAL_ACTIONS: the immediate-deletion actions
	// that a second system_admin must approve (spec R6 section 3c.6). Empty by
	// default, which keeps the direct deletion; only tenant.delete_now and
	// account.delete_now are allowed.
	ApprovalActions []string
}

// Load reads the configuration through getenv and reports every problem it
// finds, each as an *Error inside the returned error.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	fail := func(variable, reason string) {
		errs = append(errs, &Error{Variable: variable, Reason: reason})
	}
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }
	required := func(name string) string {
		v := get(name)
		if v == "" {
			fail(name, "is required")
		}
		return v
	}

	var cfg Config
	cfg.DatabaseURL = required("DATABASE_URL")

	cfg.RedisURL = required("REDIS_URL")
	if cfg.RedisURL != "" {
		if u, err := url.Parse(cfg.RedisURL); err != nil || (u.Scheme != "redis" && u.Scheme != "rediss" && u.Scheme != "unix") {
			fail("REDIS_URL", "must be a redis://, rediss:// or unix:// URL")
		}
	}

	if raw := required("PLATFORM_ADMIN_EMAILS"); raw != "" {
		admins, err := parseAdminEmails(raw)
		if err != nil {
			fail("PLATFORM_ADMIN_EMAILS", err.Error())
		}
		cfg.AdminEmails = admins
	}

	// The secret is read untrimmed: its length is counted in bytes as given.
	cfg.SessionSecret = getenv("PLATFORM_SESSION_SECRET")
	switch {
	case strings.TrimSpace(cfg.SessionSecret) == "":
		fail("PLATFORM_SESSION_SECRET", "is required")
	case len(cfg.SessionSecret) < minSessionSecretBytes:
		fail("PLATFORM_SESSION_SECRET", "must be at least "+strconv.Itoa(minSessionSecretBytes)+" bytes")
	}

	// The same variable and value as the Delegora server's, so the console can
	// open the TOTP secrets that Delegora sealed.
	if raw := get(mfa.EnvKey); raw == "" {
		fail(mfa.EnvKey, "is required")
	} else if key, err := mfa.ParseKey(raw); err != nil {
		fail(mfa.EnvKey, err.Error())
	} else {
		cfg.MFASecretKey = key
	}

	if raw := get(paymentaccount.EnvKey); raw != "" {
		if key, err := paymentaccount.ParseKey(raw); err != nil {
			fail(paymentaccount.EnvKey, err.Error())
		} else {
			cfg.PaymentConfigKey = key
		}
	}

	cfg.APIPort = portOrDefault(get("PLATFORM_API_PORT"), defaultAPIPort)
	cfg.ConsolePort = portOrDefault(get("PLATFORM_CONSOLE_PORT"), defaultConsolePort)
	apiOK := validPort(cfg.APIPort)
	consoleOK := validPort(cfg.ConsolePort)
	if !apiOK {
		fail("PLATFORM_API_PORT", "must be a port number from 1 to 65535")
	}
	if !consoleOK {
		fail("PLATFORM_CONSOLE_PORT", "must be a port number from 1 to 65535")
	}
	if apiOK && consoleOK && cfg.APIPort == cfg.ConsolePort {
		fail("PLATFORM_CONSOLE_PORT", "must differ from PLATFORM_API_PORT")
	}

	cfg.DevVerificationCode = loadDevVerificationCode(get, fail)
	cfg.Email = loadEmail(get, getenv, fail, cfg.DevVerificationCode != "")
	cfg.FrontendOrigin = get("FRONTEND_ORIGIN")

	if raw := get("PLATFORM_ADMIN_CIDRS"); raw != "" {
		cidrs, err := parseCIDRs(raw)
		if err != nil {
			fail("PLATFORM_ADMIN_CIDRS", err.Error())
		}
		cfg.AdminCIDRs = cidrs
	}

	cfg.TrustedCIDRs = trust.DefaultCIDRs()
	if raw := get("PLATFORM_TRUSTED_CIDRS"); raw != "" {
		cidrs, err := parseCIDRs(raw)
		if err != nil {
			fail("PLATFORM_TRUSTED_CIDRS", err.Error())
		}
		cfg.TrustedCIDRs = cidrs
	}

	cfg.ConsoleOrigins = loadConsoleOrigins(get("PLATFORM_CONSOLE_ORIGIN"), fail)
	cfg.ConsoleOrigin = cfg.ConsoleOrigins[0]

	cfg.SecureCookies = true
	switch strings.ToLower(get("PLATFORM_SECURE_COOKIES")) {
	case "", "true":
	case "false":
		cfg.SecureCookies = false
	default:
		fail("PLATFORM_SECURE_COOKIES", "must be true or false")
	}

	if raw := required("PLATFORM_APP_URL"); raw != "" {
		if normalized, ok := normalizeOrigin(raw); ok {
			cfg.AppURL = normalized
		} else {
			fail("PLATFORM_APP_URL", "must be an absolute http or https origin such as https://app.example.com")
		}
	}

	cfg.Billing = loadBilling(get, fail)
	cfg.Payments = loadPayments(get, getenv, fail, cfg.APIPort, cfg.ConsolePort)

	cfg.APIRateCeiling = plan.DefaultAPIRateCeiling
	if raw := get("PLATFORM_API_RATE_CEILING"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			fail("PLATFORM_API_RATE_CEILING", "must be a whole number, 1 or more")
		} else {
			cfg.APIRateCeiling = n
		}
	}

	cfg.AccountCreatePerHour = wholeNumber(get, fail, "PLATFORM_ACCOUNT_CREATE_PER_HOUR", 30)
	cfg.IndividualMaxSeats = wholeNumber(get, fail, "PLATFORM_INDIVIDUAL_MAX_SEATS", 5)

	cfg.Price = Price{
		NoticeDays: wholeNumber(get, fail, "PLATFORM_PRICE_NOTICE_DAYS", 30),
		ConfirmPct: wholeNumber(get, fail, "PLATFORM_PRICE_CONFIRM_PCT", 50),
		Max:        int64(wholeNumber(get, fail, "PLATFORM_PRICE_MAX", 1_000_000_000)),
	}
	if cfg.Price.ConfirmPct > 100 {
		fail("PLATFORM_PRICE_CONFIRM_PCT", "must be a whole number from 1 to 100")
	}

	cfg.Einvoice = loadEinvoice(get, fail)
	cfg.ManagedAgent = loadManagedAgent(get, fail)
	cfg.Fleet = loadFleet(get, fail)
	cfg.ModelGateway = loadModelGateway(get, fail)

	cfg.ApprovalActions = approvalActions(get("PLATFORM_APPROVAL_ACTIONS"), fail)

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

// wholeNumber reads name as a whole number of 1 or more, or returns def when it
// is empty.
func wholeNumber(get func(string) string, fail func(variable, reason string), name string, def int) int {
	raw := get(name)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		fail(name, "must be a whole number, 1 or more")
		return def
	}
	return n
}

// loadDevVerificationCode reads the development sign-in code. It refuses a
// malformed code, and any code when APP_ENV is production.
func loadDevVerificationCode(get func(string) string, fail func(variable, reason string)) string {
	const name = "PLATFORM_DEV_VERIFICATION_CODE"
	code := get(name)
	if code == "" {
		return ""
	}
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		fail(name, "must be empty or exactly six digits")
		return ""
	}
	if strings.EqualFold(get("APP_ENV"), "production") {
		fail(name, "must not be set when APP_ENV is production")
		return ""
	}
	return code
}

// loadBilling reads the VAT rate and the bank details. The bank details may be
// empty; the caller logs which ones are.
func loadBilling(get func(string) string, fail func(variable, reason string)) Billing {
	b := Billing{
		VATRate: billing.DefaultVATRate, BusinessDiscountRequiresVerification: true,
		UsageDueDays:    wholeNumber(get, fail, "PLATFORM_USAGE_DUE_DAYS", 7),
		UsageMinInvoice: int64(wholeNumber(get, fail, "PLATFORM_USAGE_MIN_INVOICE", 10000)),
	}
	if raw := get("BILLING_VAT_RATE"); raw != "" {
		rate, err := billing.ParseRate(raw)
		if err != nil {
			fail("BILLING_VAT_RATE", err.Error())
		} else {
			b.VATRate = rate
		}
	}
	b.Currencies = []string{money.Default}
	if raw := get("PLATFORM_CURRENCIES"); raw != "" {
		b.Currencies = b.Currencies[:0]
		for _, entry := range strings.Split(raw, ",") {
			code := strings.ToLower(strings.TrimSpace(entry))
			if _, err := money.Exponent(code); err != nil {
				fail("PLATFORM_CURRENCIES", "unknown currency \""+code+"\"")
				continue
			}
			b.Currencies = append(b.Currencies, code)
		}
	}
	switch raw := get("PLATFORM_BUSINESS_DISCOUNT_REQUIRES_VERIFICATION"); raw {
	case "", "true":
	case "false":
		b.BusinessDiscountRequiresVerification = false
	default:
		fail("PLATFORM_BUSINESS_DISCOUNT_REQUIRES_VERIFICATION", "must be true or false")
	}
	return b
}

const einvoiceProviderSepay = "sepay"

// loadEinvoice reads the e-invoice provider. The SePay variables are read only
// when the provider is sepay; a reason never contains a value.
func loadEinvoice(get func(string) string, fail func(variable, reason string)) Einvoice {
	e := Einvoice{Provider: get("PLATFORM_EINVOICE_PROVIDER")}
	e.MaxAttempts = wholeNumber(get, fail, "PLATFORM_EINVOICE_MAX_ATTEMPTS", 8)
	switch e.Provider {
	case "":
		return e
	case einvoiceProviderSepay:
	default:
		fail("PLATFORM_EINVOICE_PROVIDER", "must be empty or sepay")
		return e
	}

	e.SepayAPIKey = get("PLATFORM_EINVOICE_SEPAY_API_KEY")
	id, secret, found := strings.Cut(e.SepayAPIKey, ":")
	if !found || id == "" || secret == "" {
		fail("PLATFORM_EINVOICE_SEPAY_API_KEY", "is required, as client_id:client_secret")
	}

	e.SepayBaseURL = get("PLATFORM_EINVOICE_SEPAY_BASE_URL")
	u, err := url.Parse(e.SepayBaseURL)
	if err != nil || u.Scheme != "https" || (u.Host != "einvoice-api.sepay.vn" && u.Host != "einvoice-api-sandbox.sepay.vn") {
		fail("PLATFORM_EINVOICE_SEPAY_BASE_URL", "must be https://einvoice-api.sepay.vn or https://einvoice-api-sandbox.sepay.vn")
	}

	e.SepayProviderAccountID = get("PLATFORM_EINVOICE_SEPAY_PROVIDER_ACCOUNT_ID")
	var account pgtype.UUID
	if err := account.Scan(e.SepayProviderAccountID); err != nil {
		fail("PLATFORM_EINVOICE_SEPAY_PROVIDER_ACCOUNT_ID", "is required, as a UUID")
	}

	at, err := time.Parse(time.RFC3339, get("PLATFORM_EINVOICE_START_AT"))
	if err != nil {
		fail("PLATFORM_EINVOICE_START_AT", "is required, as an RFC 3339 time such as 2026-02-01T00:00:00+07:00")
	}
	e.StartAt = at.UTC()
	return e
}

// loadManagedAgent reads the operator API settings of the managed agents. A
// value that is set must be well formed. A reason never contains the value.
func loadManagedAgent(get func(string) string, fail func(variable, reason string)) ManagedAgent {
	var m ManagedAgent
	if raw := get("DELEGORA_API_BASE_URL"); raw != "" {
		u, err := url.Parse(raw)
		switch {
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(raw, "/"):
			fail("DELEGORA_API_BASE_URL", "must be an absolute http or https URL with no trailing slash")
		case u.Scheme == "http" && !isLoopbackHost(u.Hostname()):
			// The operator token goes out in a header, so it must not cross a network in clear text.
			fail("DELEGORA_API_BASE_URL", "must use https unless the host is localhost or a loopback address")
		default:
			m.APIBaseURL = raw
		}
	}
	if raw := get("MANAGED_AGENT_OPERATOR_TOKEN"); raw != "" {
		if !strings.HasPrefix(raw, "mul_") || len(raw) == len("mul_") {
			fail("MANAGED_AGENT_OPERATOR_TOKEN", "must be a personal access token that starts with mul_")
		} else {
			m.OperatorToken = raw
		}
	}
	return m
}

const (
	defaultFleetTokenTTL = 720 * time.Hour
	minFleetTokenTTL     = time.Hour
	maxFleetTokenTTL     = 90 * 24 * time.Hour
	maxFleetNodes        = 10000
)

// loadFleet reads the machine settings. A value that is set must be well
// formed. A reason never contains the value.
func loadFleet(get func(string) string, fail func(variable, reason string)) Fleet {
	f := Fleet{TokenTTL: defaultFleetTokenTTL}
	absolute := func(name string) string {
		raw := get(name)
		if raw == "" {
			return ""
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(raw, "/") {
			fail(name, "must be an absolute http or https URL with no trailing slash")
			return ""
		}
		return raw
	}
	f.APIURL = absolute("PLATFORM_FLEET_API_URL")
	f.GatewayURL = absolute("PLATFORM_FLEET_GATEWAY_URL")
	if raw := get("PLATFORM_FLEET_TOKEN_TTL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < minFleetTokenTTL || d > maxFleetTokenTTL {
			fail("PLATFORM_FLEET_TOKEN_TTL", "must be a duration between 1h and 2160h")
		} else {
			f.TokenTTL = d
		}
	}
	if raw := get("PLATFORM_FLEET_MAX_NODES"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > maxFleetNodes {
			fail("PLATFORM_FLEET_MAX_NODES", "must be a whole number between 0 and 10000")
		} else {
			f.MaxNodes = n
		}
	}
	f.QueueDSN = get("PLATFORM_FLEET_QUEUE_DSN")
	return f
}

// isLoopbackHost reports whether host is "localhost" or a loopback IP address.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

const (
	defaultWebhookMaxBytes = 65536
	maxWebhookMaxBytes     = 10 << 20
)

// loadPayments reads the payment providers, the webhook port and the webhook
// body limit. A provider that needs a webhook secret refuses the start when the
// secret is missing, and the platform must have a provider for the default
// currency, which amounts are billed in as minor units of the plan currency.
func loadPayments(get func(string) string, getenv func(string) string, fail func(variable, reason string), apiPort, consolePort string) Payments {
	secret := func(provider string) string {
		return strings.TrimSpace(getenv("PAYMENT_WEBHOOK_SECRET_" + strings.ToUpper(provider)))
	}
	p := Payments{WebhookMaxBytes: defaultWebhookMaxBytes}
	registry, err := billing.NewRegistry(getenv("PAYMENT_PROVIDERS"), secret)
	if err != nil {
		fail("PAYMENT_PROVIDERS", err.Error())
	} else if _, _, err := registry.ForCurrency(money.Default); err != nil {
		fail("PAYMENT_PROVIDERS", "must list a provider for "+money.Default)
	} else {
		p.Registry = registry
	}
	if raw := get("PLATFORM_WEBHOOK_PORT"); raw != "" {
		switch {
		case !validPort(raw):
			fail("PLATFORM_WEBHOOK_PORT", "must be a port number from 1 to 65535")
		case raw == apiPort || raw == consolePort:
			fail("PLATFORM_WEBHOOK_PORT", "must differ from PLATFORM_API_PORT and PLATFORM_CONSOLE_PORT")
		default:
			p.WebhookPort = raw
		}
	}
	if raw := getenv("PAYMENT_WEBHOOK_MAX_BYTES"); raw != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n < 1 || n > maxWebhookMaxBytes {
			fail("PAYMENT_WEBHOOK_MAX_BYTES", "must be a whole number of bytes from 1 to 10485760")
		} else {
			p.WebhookMaxBytes = n
		}
	}
	return p
}

// loadEmail reads the email provider. With noProviderOK (a dev code is set) an
// absent provider is not an error and the result is empty.
func loadEmail(get func(string) string, getenv func(string) string, fail func(variable, reason string), noProviderOK bool) Email {
	smtpHost := get("SMTP_HOST")
	resendKey := strings.TrimSpace(getenv("RESEND_API_KEY"))

	switch {
	case smtpHost != "":
		e := Email{
			Provider:        ProviderSMTP,
			From:            get("SMTP_FROM_EMAIL"),
			SMTPHost:        smtpHost,
			SMTPPort:        get("SMTP_PORT"),
			SMTPUsername:    getenv("SMTP_USERNAME"),
			SMTPPassword:    getenv("SMTP_PASSWORD"),
			SMTPTLSInsecure: getenv("SMTP_TLS_INSECURE") == "true",
			SMTPEHLOName:    get("SMTP_EHLO_NAME"),
		}
		if e.SMTPPort == "" {
			e.SMTPPort = defaultSMTPPort
		}
		if e.From == "" {
			fail("SMTP_FROM_EMAIL", "is required when SMTP_HOST is set")
		}
		switch mode := strings.ToLower(get("SMTP_TLS")); mode {
		case "":
			e.SMTPTLSImplicit = e.SMTPPort == "465"
		case "implicit", "smtps", "ssl":
			e.SMTPTLSImplicit = true
		case "starttls":
		default:
			fail("SMTP_TLS", "must be starttls, implicit, smtps or ssl")
		}
		return e
	case resendKey != "":
		e := Email{
			Provider:     ProviderResend,
			From:         get("RESEND_FROM_EMAIL"),
			ResendAPIKey: resendKey,
		}
		if e.From == "" {
			fail("RESEND_FROM_EMAIL", "is required when RESEND_API_KEY is set")
		}
		return e
	case noProviderOK:
		return Email{}
	default:
		fail(EmailVariable, "one email provider is required: RESEND_API_KEY with RESEND_FROM_EMAIL, or SMTP_HOST with SMTP_FROM_EMAIL")
		return Email{}
	}
}

func parseAdminEmails(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addr, err := mail.ParseAddress(part)
		if err != nil || addr.Address != part {
			return nil, errors.New("must be a comma-separated list of plain email addresses")
		}
		part = strings.ToLower(part)
		if !seen[part] {
			seen[part] = true
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("must list at least one email address")
	}
	return out, nil
}

func portOrDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func validPort(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == v
}

func parseCIDRs(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, errors.New("must be a comma-separated list of CIDRs such as 10.0.0.0/8")
		}
		out = append(out, prefix.Masked())
	}
	if len(out) == 0 {
		return nil, errors.New("must list at least one CIDR when set")
	}
	return out, nil
}

// normalizeOrigin accepts scheme://host[:port] with an http or https scheme
// and nothing after the host but an optional slash.
// loadConsoleOrigins reads PLATFORM_CONSOLE_ORIGIN: one origin, or several
// separated by commas. Empty means the default, the console on localhost.
func loadConsoleOrigins(raw string, fail func(variable, reason string)) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{defaultConsoleOrigin}
	}
	var origins []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		normalized, ok := normalizeOrigin(part)
		if !ok {
			fail("PLATFORM_CONSOLE_ORIGIN", "must be an absolute http or https origin such as https://console.example.com, or a comma-separated list of them")
			return []string{defaultConsoleOrigin}
		}
		origins = append(origins, normalized)
	}
	if len(origins) == 0 {
		return []string{defaultConsoleOrigin}
	}
	return origins
}

func normalizeOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", false
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", false
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), true
}

// approvalActions parses PLATFORM_APPROVAL_ACTIONS, a comma-separated list. An
// unknown name fails the start, so a typo cannot silently turn approval off.
func approvalActions(raw string, fail func(variable, reason string)) []string {
	var out []string
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		switch name {
		case "tenant.delete_now", "account.delete_now":
			out = append(out, name)
		default:
			fail("PLATFORM_APPROVAL_ACTIONS", "unknown action "+name+"; allowed: tenant.delete_now, account.delete_now")
		}
	}
	return out
}

// ModelPrice is what one model costs in US dollars per million tokens.
// CacheRead and CacheWrite default to Input when the operator leaves them out,
// which never undercounts.
type ModelPrice struct {
	Input, Output, CacheRead, CacheWrite float64
}

// ModelGateway holds the settings of the model gateway. The gateway refuses
// every request until both caps are set, and refuses a model that has no price.
type ModelGateway struct {
	// UpstreamURL is PLATFORM_MODEL_UPSTREAM_URL: the model provider's address.
	// Default https://api.anthropic.com.
	UpstreamURL string
	// UpstreamKey is PLATFORM_MODEL_UPSTREAM_KEY: the provider key. It goes on
	// the outbound request only and is never logged.
	UpstreamKey string
	// WorkspaceMonthlyUSD is PLATFORM_MODEL_CAP_WORKSPACE_MONTHLY_USD. Zero or
	// unset means not configured.
	WorkspaceMonthlyUSD float64
	// GlobalDailyUSD is PLATFORM_MODEL_CAP_GLOBAL_DAILY_USD. Zero or unset means
	// not configured.
	GlobalDailyUSD float64
	// Prices is PLATFORM_MODEL_PRICE_JSON by model name.
	Prices map[string]ModelPrice
}

// String and GoString keep the provider key out of a printed Config.
func (ModelGateway) String() string   { return "ModelGateway{redacted}" }
func (ModelGateway) GoString() string { return "ModelGateway{redacted}" }

const defaultModelUpstreamURL = "https://api.anthropic.com"

// loadModelGateway reads the gateway settings. A value that is set must be well
// formed. A reason never contains the value.
func loadModelGateway(get func(string) string, fail func(variable, reason string)) ModelGateway {
	m := ModelGateway{UpstreamURL: defaultModelUpstreamURL, UpstreamKey: get("PLATFORM_MODEL_UPSTREAM_KEY")}
	if raw := get("PLATFORM_MODEL_UPSTREAM_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(raw, "/") {
			fail("PLATFORM_MODEL_UPSTREAM_URL", "must be an absolute http or https URL with no trailing slash")
		} else {
			m.UpstreamURL = raw
		}
	}
	usd := func(name string) float64 {
		raw := get(name)
		if raw == "" {
			return 0
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
			fail(name, "must be a number of US dollars, zero or more")
			return 0
		}
		return v
	}
	m.WorkspaceMonthlyUSD = usd("PLATFORM_MODEL_CAP_WORKSPACE_MONTHLY_USD")
	m.GlobalDailyUSD = usd("PLATFORM_MODEL_CAP_GLOBAL_DAILY_USD")
	if raw := get("PLATFORM_MODEL_PRICE_JSON"); raw != "" {
		m.Prices = parseModelPrices(raw, fail)
	}
	return m
}

// parseModelPrices reads {"<model>": {"input": n, "output": n, "cache_read": n,
// "cache_write": n}} with prices in US dollars per million tokens. input and
// output are required.
func parseModelPrices(raw string, fail func(variable, reason string)) map[string]ModelPrice {
	const name, reason = "PLATFORM_MODEL_PRICE_JSON", "must be a JSON object of model name to {input, output[, cache_read, cache_write]} prices, each zero or more"
	var in map[string]struct {
		Input      *float64 `json:"input"`
		Output     *float64 `json:"output"`
		CacheRead  *float64 `json:"cache_read"`
		CacheWrite *float64 `json:"cache_write"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		fail(name, reason)
		return nil
	}
	ok := func(v *float64) bool { return v != nil && *v >= 0 && !math.IsInf(*v, 0) && !math.IsNaN(*v) }
	out := make(map[string]ModelPrice, len(in))
	for model, p := range in {
		if model == "" || !ok(p.Input) || !ok(p.Output) || (p.CacheRead != nil && !ok(p.CacheRead)) || (p.CacheWrite != nil && !ok(p.CacheWrite)) {
			fail(name, reason)
			return nil
		}
		mp := ModelPrice{Input: *p.Input, Output: *p.Output, CacheRead: *p.Input, CacheWrite: *p.Input}
		if p.CacheRead != nil {
			mp.CacheRead = *p.CacheRead
		}
		if p.CacheWrite != nil {
			mp.CacheWrite = *p.CacheWrite
		}
		out[model] = mp
	}
	return out
}
