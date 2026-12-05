package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/platform-management/accountdeletion"
	"github.com/TuPK/multica/platform-management/accountguard"
	"github.com/TuPK/multica/platform-management/consent"
	"github.com/TuPK/multica/server/internal/auth"
	"github.com/TuPK/multica/server/internal/logger"
	"github.com/TuPK/multica/server/internal/planlimit"
	"github.com/TuPK/multica/server/internal/trial"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Sign-in creates an account only through public signup (signupOpenFor). A new
// account starts with approval_status 'pending' and cannot enter a workspace
// until an operator approves it in platform management. Accounts made by
// platform management and invitations never pass through here.
var (
	ErrAccountNotRegistered = errors.New("this account is not registered to use the service")
	ErrAccountNotActive     = errors.New("this account is not active")
	ErrAccountPendingApproval = errors.New("this account is waiting for approval")
	ErrEmailNotAllowed      = errors.New("email address or domain not allowed on this instance")
)

const (
	googleLoginCodeAccountDisabled      = "account_disabled"
	googleLoginCodeAccountNotRegistered = "account_not_registered"
	googleLoginCodeAccountNotActive     = "account_not_active"
	googleLoginCodeAccountWithoutEmail  = "google_account_no_email"
	googleLoginCodeInvalidOAuthCode     = "oauth_code_invalid"

	// Returned by the email code endpoints when a login targets an address
	// with no account. Clients match on this code, not on the English text.
	accountNotRegisteredCode = "account_not_registered"

	// Returned when an account waits for operator approval. No session is
	// issued for it, on any sign-in path.
	accountPendingApprovalCode = "account_pending_approval"
)

// approvalStatusPending is the approval_status of a public signup that an
// operator has not yet approved or rejected.
const approvalStatusPending = "pending"

const (
	devVerificationCodeEnv = "DELEGORA_DEV_VERIFICATION_CODE"

	// Per-email cross-code lockout defaults: after 10 consecutive failed
	// verification attempts across one or more codes, lock the email for 15m
	// so requesting fresh codes cannot bypass the per-code 5-attempt cap.
	defaultVerificationEmailLockoutThreshold = 10
	defaultVerificationEmailLockoutDuration  = 15 * time.Minute
)

// supportedLanguages mirrors `SUPPORTED_LOCALES` in packages/core/i18n/types.ts.
// Keep both lists in sync when adding a locale — the user-controlled `language`
// field round-trips through GetMe back into i18n.changeLanguage(), so without
// validation an arbitrary string would persist and echo to every device.
var supportedLanguages = map[string]struct{}{
	"en":      {},
	"zh-Hans": {},
	"zh-Hant": {},
	"ko":      {},
	"ja":      {},
	"fr":      {},
	"es":      {},
	"ru":      {},
	"pt-BR":   {},
}

type UserResponse struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	AvatarURL *string `json:"avatar_url"`
	Language  *string `json:"language"`
	// Pinned IANA tz; nil = no preference (use browser-detected tz).
	Timezone                *string         `json:"timezone"`
	OnboardedAt             *string         `json:"onboarded_at"`
	OnboardingQuestionnaire json.RawMessage `json:"onboarding_questionnaire"`
	ProfileDescription      string          `json:"profile_description"`
	// UIMode is "full" or "simple". Always serialized; clients read a missing
	// or unknown value as "full".
	UIMode string `json:"ui_mode"`
	// Always serialized (null when unset): clients treat a missing key as
	// "server cannot track What's new" and suppress the auto-opening card.
	WhatsNewSeenVersion *string `json:"whats_new_seen_version"`
	// Star prompt bookkeeping. The count is always serialized: clients treat
	// a missing key as "server cannot track the prompt" and never show it.
	StarPromptShownCount  int32   `json:"star_prompt_shown_count"`
	StarPromptLastShownAt *string `json:"star_prompt_last_shown_at"`
	StarPromptStarredAt   *string `json:"star_prompt_starred_at"`
	CreatedAt             string  `json:"created_at"`
	UpdatedAt             string  `json:"updated_at"`
	// ConsentRequired is set by GET /api/me only, and omitted when empty.
	ConsentRequired []consent.Required `json:"consent_required,omitempty"`
	// DeletionScheduledAt is set by GET /api/me only, and only while the
	// account is waiting to be deleted (RFC 3339, UTC).
	DeletionScheduledAt *string `json:"deletion_scheduled_at,omitempty"`
	// ApprovalStatus is pending, approved or rejected (public signup needs operator
	// approval). Always serialized. Clients treat a missing key as approved (an
	// older server has no gate) and an unknown value as pending.
	ApprovalStatus string `json:"approval_status"`
	// IsPlatformStaff reports whether the user has an active platform_staff row.
	IsPlatformStaff bool `json:"is_platform_staff"`
	// IsPlatformSystemAdmin reports whether the user is an active system_admin
	// of the platform. Set on the account's own profile responses only.
	IsPlatformSystemAdmin bool `json:"is_platform_system_admin"`
	// TrialEndsAt is the end of the account's trial (RFC 3339, UTC). Set on the
	// account's own profile responses only, and omitted for an account with no trial.
	TrialEndsAt *string `json:"trial_ends_at,omitempty"`
	// TrialExpired is true when the trial has ended and no workspace of the account
	// is on a paid plan. The app shows the upgrade screen while it is true.
	TrialExpired bool `json:"trial_expired"`
}

// MaxProfileDescriptionLen caps the user-supplied profile_description body.
// Picked at 2000 chars per MUL-2406: enough room for role / stack / a few
// preferences, short enough that injecting it into every agent brief
// doesn't move the needle on prompt cost.
const MaxProfileDescriptionLen = 2000

func (h *Handler) userToResponse(u db.User) UserResponse {
	// JSONB column is []byte with DEFAULT '{}', so it's never nil at the DB
	// level. Defensive coalesce just in case a future ALTER makes the column
	// nullable and some row comes back with no default applied.
	q := u.OnboardingQuestionnaire
	if len(q) == 0 {
		q = []byte("{}")
	}
	return UserResponse{
		ID:                      uuidToString(u.ID),
		Name:                    u.Name,
		Email:                   u.Email,
		AvatarURL:               h.resolveAvatarURLPtr(textToPtr(u.AvatarUrl)),
		Language:                textToPtr(u.Language),
		Timezone:                textToPtr(u.Timezone),
		OnboardedAt:             timestampToPtr(u.OnboardedAt),
		OnboardingQuestionnaire: json.RawMessage(q),
		ProfileDescription:      u.ProfileDescription,
		UIMode:                  u.UiMode,
		WhatsNewSeenVersion:     textToPtr(u.WhatsNewSeenVersion),
		StarPromptShownCount:    u.StarPromptShownCount,
		StarPromptLastShownAt:   timestampToPtr(u.StarPromptLastShownAt),
		StarPromptStarredAt:     timestampToPtr(u.StarPromptStarredAt),
		CreatedAt:               timestampToString(u.CreatedAt),
		UpdatedAt:               timestampToString(u.UpdatedAt),
		ApprovalStatus:          u.ApprovalStatus,
	}
}

type LoginResponse struct {
	Token string       `json:"token"`
	User  UserResponse `json:"user"`
}

type SendCodeRequest struct {
	Email string `json:"email"`
	// Intent is "login" or "signup". See parseAuthIntent.
	Intent string `json:"intent"`
}

type VerifyCodeRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
	// Intent is "login" or "signup". See parseAuthIntent.
	Intent string `json:"intent"`
}

// authIntent says what an email code request is for. A login signs in an
// existing account and never creates one. A signup opens an account for an
// unregistered address, when the signup gate (signupOpenFor) allows it.
type authIntent string

const (
	authIntentLogin  authIntent = "login"
	authIntentSignup authIntent = "signup"
)

// parseAuthIntent reads the intent of a code request. A missing intent is a
// login, so the strict behavior is the default. A desktop build from before
// intent was added sends none, and its sign-up screen therefore gets the login
// refusal for an unregistered address until that build is updated. An unknown
// value is rejected instead of guessed.
func parseAuthIntent(raw string) (authIntent, bool) {
	switch raw {
	case "", string(authIntentLogin):
		return authIntentLogin, true
	case string(authIntentSignup):
		return authIntentSignup, true
	}
	return "", false
}

func generateCode() (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(buf[:]) % 1000000
	return fmt.Sprintf("%06d", n), nil
}

func isDevVerificationCode(code string) bool {
	if isProductionEnv() {
		return false
	}

	devCode := strings.TrimSpace(os.Getenv(devVerificationCodeEnv))
	if !isSixDigitCode(devCode) {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(code), []byte(devCode)) == 1
}

func isProductionEnv() bool {
	return auth.IsProductionEnv()
}

func (h *Handler) verificationLockoutPolicy() (threshold int32, duration time.Duration) {
	threshold = defaultVerificationEmailLockoutThreshold
	if h.VerificationLockoutThreshold > 0 {
		threshold = int32(h.VerificationLockoutThreshold)
	}
	duration = defaultVerificationEmailLockoutDuration
	if h.VerificationLockoutDuration > 0 {
		duration = h.VerificationLockoutDuration
	}
	return threshold, duration
}

func (h *Handler) recordVerificationFailure(ctx context.Context, email string) {
	threshold, duration := h.verificationLockoutPolicy()
	if _, err := h.Queries.RecordVerificationCodeFailure(ctx, db.RecordVerificationCodeFailureParams{
		Email:            email,
		LockoutThreshold: threshold,
		LockoutSeconds:   duration.Seconds(),
	}); err != nil {
		slog.Warn("failed to record verification code failure", "email", email, "error", err)
	}
}

func isSixDigitCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, ch := range code {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// issueJWT signs a session token. amr records how the user signed in; every
// caller states it, so a new sign-in path cannot forget the claim.
func (h *Handler) issueJWT(user db.User, amr []string) (string, error) {
	if user.DeletedAt.Valid {
		return "", auth.ErrAccountDeleted
	}
	if auth.IsTemporarilyDisabledUser(uuidToString(user.ID), user.Email) {
		return "", auth.ErrTemporarilyDisabledUser
	}
	// Every sign-in path ends here, so a pending account cannot obtain a
	// token through any of them.
	if user.ApprovalStatus == approvalStatusPending {
		return "", ErrAccountPendingApproval
	}
	// `sid` identifies this login for as long as it lasts: sliding renewal
	// copies it forward, so it stays put while `exp` moves. The CSRF token is
	// bound to it rather than to the token string, which is what lets the
	// auth cookie be re-issued mid-session without invalidating CSRF tokens
	// other tabs are already holding (MUL-7436).
	sid, err := auth.NewSessionID()
	if err != nil {
		return "", err
	}
	// `auth_time` is the login time that renewal preserves; "sign out of all
	// devices" compares it with sessions_valid_after.
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":              uuidToString(user.ID),
		"email":            user.Email,
		"name":             user.Name,
		"sid":              sid,
		"exp":              now.Add(auth.AuthTokenTTL()).Unix(),
		"iat":              now.Unix(),
		auth.AuthTimeClaim: now.Unix(),
		auth.AMRClaim:      amr,
	})
	return token.SignedString(auth.JWTSecret())
}

// sessionAMRFromRequest returns the sign-in methods of the caller's own
// session token, for a token minted from that session. A credential that is
// not one of our session JWTs reads like a token without the claim: ["otp"].
func sessionAMRFromRequest(r *http.Request) []string {
	raw, _ := sessionTokenFromRequest(r)
	claims, err := auth.ParseSessionToken(raw)
	if err != nil {
		return auth.SessionAMR(nil)
	}
	return auth.SessionAMR(claims)
}

// findManagedUser returns the registered, active user for an email. It never
// creates a user: an email without a Delegora user row gets ErrAccountNotRegistered,
// and a user whose platform account is not active gets ErrAccountNotActive.
// A user with no platform_account row counts as active, as in accountguard.
func (h *Handler) findManagedUser(ctx context.Context, email string) (db.User, error) {
	if auth.IsTemporarilyDisabledUserEmail(email) {
		return db.User{}, auth.ErrTemporarilyDisabledUser
	}
	if !auth.IsEmailAccessAllowed(email) {
		return db.User{}, ErrEmailNotAllowed
	}

	user, err := h.Queries.GetUserByEmail(ctx, email)
	if isNotFound(err) {
		return db.User{}, ErrAccountNotRegistered
	}
	if err != nil {
		return db.User{}, err
	}
	if auth.IsTemporarilyDisabledUser(uuidToString(user.ID), user.Email) {
		return db.User{}, auth.ErrTemporarilyDisabledUser
	}

	state, err := h.Queries.AccountState(ctx, user.ID)
	if err != nil && !isNotFound(err) {
		return db.User{}, err
	}
	if err == nil && state.Status != string(accountguard.Active) {
		return db.User{}, ErrAccountNotActive
	}
	// Refused here, before a code is sent or a login continues. The account
	// exists, so the user is told to wait rather than to sign up.
	if user.ApprovalStatus == approvalStatusPending {
		return db.User{}, ErrAccountPendingApproval
	}
	return user, nil
}

// accountPendingApproval reports whether a user is still waiting for operator
// approval, for paths that renew a session the user already holds.
func (h *Handler) accountPendingApproval(ctx context.Context, userID pgtype.UUID) (bool, error) {
	user, err := h.Queries.GetUser(ctx, userID)
	if err != nil {
		return false, err
	}
	return user.ApprovalStatus == approvalStatusPending, nil
}

// signupOpenFor reports whether an unregistered email may open a new account
// through the email code sign-in. A domain on SIGNUP_BLOCKED_EMAIL_DOMAINS (the list
// platform management applies to account requests) never may. A listed address or
// domain may. With an allowlist configured nobody else may. Otherwise ALLOW_SIGNUP
// decides.
func (h *Handler) signupOpenFor(email string) bool {
	if planlimit.EmailDomainBlocked(email, planlimit.ParseBlockedDomains(os.Getenv(planlimit.BlockedDomainsEnv))) {
		return false
	}
	if h.emailAllowlisted(email) {
		return true
	}
	// With an allowlist configured, only listed addresses and domains may open an account.
	if len(h.cfg.AllowedEmails) > 0 || len(h.cfg.AllowedEmailDomains) > 0 {
		return false
	}
	return h.cfg.AllowSignup
}

// emailAllowlisted reports whether ALLOWED_EMAILS or ALLOWED_EMAIL_DOMAINS lists the address.
func (h *Handler) emailAllowlisted(email string) bool {
	if contains(h.cfg.AllowedEmails, email) {
		return true
	}
	at := strings.LastIndexByte(email, '@')
	if at < 0 {
		return false
	}
	return contains(h.cfg.AllowedEmailDomains, email[at+1:])
}

// createPendingSignupUser creates the account for a public signup. The name is
// the part of the email before @, as the other provisioning paths name a user.
// A concurrent sign-in that created the same account first is reused.
func (h *Handler) createPendingSignupUser(ctx context.Context, email string) (db.User, error) {
	name := email
	if at := strings.IndexByte(email, '@'); at > 0 {
		name = email[:at]
	}
	user, err := h.Queries.CreateSignupUser(ctx, db.CreateSignupUserParams{
		Name:        name,
		Email:       email,
		TrialEndsAt: pgtype.Timestamptz{Time: time.Now().Add(trial.SignupDays * 24 * time.Hour), Valid: true},
	})
	if err == nil {
		return user, nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return h.findManagedUser(ctx, email)
	}
	return db.User{}, err
}

func contains(slice []string, s string) bool {
	for _, item := range slice {
		if strings.EqualFold(item, s) {
			return true
		}
	}
	return false
}

func (h *Handler) SendCode(w http.ResponseWriter, r *http.Request) {
	var req SendCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}
	intent, ok := parseAuthIntent(req.Intent)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid intent")
		return
	}
	// A login gets a code only for a registered, active account, so the refusal
	// comes before any code is stored or emailed. A signup may open an
	// unregistered address when the signup gate allows it.
	if _, err := h.findManagedUser(r.Context(), email); err != nil && !(intent == authIntentSignup && errors.Is(err, ErrAccountNotRegistered) && h.signupOpenFor(email)) {
		switch {
		case errors.Is(err, auth.ErrTemporarilyDisabledUser):
			writeError(w, http.StatusForbidden, auth.TemporarilyDisabledUserError)
		case errors.Is(err, ErrAccountPendingApproval):
			writeErrorCode(w, http.StatusForbidden, accountPendingApprovalCode, err.Error())
		case errors.Is(err, ErrAccountNotRegistered) && intent == authIntentLogin:
			writeErrorCode(w, http.StatusForbidden, accountNotRegisteredCode, err.Error())
		case errors.Is(err, ErrAccountNotRegistered), errors.Is(err, ErrAccountNotActive), errors.Is(err, ErrEmailNotAllowed):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to lookup user")
		}
		return
	}

	// Rate limit: max 1 code per 60 seconds per email
	latest, err := h.Queries.GetLatestCodeByEmail(r.Context(), db.GetLatestCodeByEmailParams{
		Email: email, Purpose: auth.VerificationPurposeLogin,
	})
	if err == nil && time.Since(latest.CreatedAt.Time) < 60*time.Second {
		writeError(w, http.StatusTooManyRequests, "please wait before requesting another code")
		return
	}

	code, err := generateCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate code")
		return
	}

	// Invalidate prior unused codes for this email so only the newest code can
	// be redeemed.
	if err := h.Queries.InvalidateActiveVerificationCodes(r.Context(), db.InvalidateActiveVerificationCodesParams{
		Email: email, Purpose: auth.VerificationPurposeLogin,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store verification code")
		return
	}

	codeHash := auth.HashVerificationCode(email, code)
	_, err = h.Queries.CreateVerificationCode(r.Context(), db.CreateVerificationCodeParams{
		Email:     email,
		CodeHash:  codeHash,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(10 * time.Minute), Valid: true},
		Purpose:   auth.VerificationPurposeLogin,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store verification code")
		return
	}

	if err := h.EmailService.SendVerificationCode(email, code); err != nil {
		slog.Error("failed to send verification code", "email", email, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to send verification code")
		return
	}

	// Best-effort cleanup of expired codes and stale lockout rows.
	_ = h.Queries.DeleteExpiredVerificationCodes(r.Context())
	_ = h.Queries.DeleteExpiredVerificationCodeLockouts(r.Context())

	writeJSON(w, http.StatusOK, map[string]string{"message": "Verification code sent"})
}

func (h *Handler) VerifyCode(w http.ResponseWriter, r *http.Request) {
	var req VerifyCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	code := strings.TrimSpace(req.Code)

	if email == "" || code == "" {
		writeError(w, http.StatusBadRequest, "email and code are required")
		return
	}
	intent, ok := parseAuthIntent(req.Intent)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid intent")
		return
	}
	if auth.IsTemporarilyDisabledUserEmail(email) {
		writeError(w, http.StatusForbidden, auth.TemporarilyDisabledUserError)
		return
	}

	if !auth.IsEmailAccessAllowed(email) {
		writeError(w, http.StatusForbidden, ErrEmailNotAllowed.Error())
		return
	}

	// Enforce per-email lockout before consuming attempts or verifying any code
	// (including newly issued codes).
	lockout, err := h.Queries.GetVerificationCodeLockout(r.Context(), email)
	if err != nil && !isNotFound(err) {
		writeError(w, http.StatusInternalServerError, "failed to verify code")
		return
	}
	if err == nil && lockout.LockedUntil.Valid && lockout.LockedUntil.Time.After(time.Now()) {
		retryAfter := int(math.Ceil(time.Until(lockout.LockedUntil.Time).Seconds()))
		if retryAfter < 1 {
			retryAfter = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(w, http.StatusTooManyRequests, "too many failed attempts, please try again later")
		return
	}

	// Atomically claim one attempt on the latest active code before comparing
	// so concurrent requests cannot exceed the per-code attempt ceiling.
	dbCode, err := h.Queries.ConsumeVerificationCodeAttempt(r.Context(), db.ConsumeVerificationCodeAttemptParams{
		Email: email, Purpose: auth.VerificationPurposeLogin,
	})
	if err != nil {
		if isNotFound(err) {
			// No live code means nothing was guessed, so this does not count
			// toward the email lockout: otherwise anyone who knows an address
			// could lock its owner out without ever requesting a code.
			writeError(w, http.StatusBadRequest, "invalid or expired code")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to verify code")
		return
	}

	matched := isDevVerificationCode(code)
	if !matched {
		if dbCode.CodeHash != "" {
			matched = auth.VerifyVerificationCodeHash(email, code, dbCode.CodeHash)
		} else if dbCode.Code != "" {
			// Transitional fallback only for in-flight rows written by a
			// pre-upgrade replica during rolling deployment (10m code TTL).
			matched = subtle.ConstantTimeCompare([]byte(code), []byte(dbCode.Code)) == 1
		}
	}
	if !matched {
		h.recordVerificationFailure(r.Context(), email)
		writeError(w, http.StatusBadRequest, "invalid or expired code")
		return
	}

	rowsAffected, err := h.Queries.MarkVerificationCodeUsed(r.Context(), dbCode.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify code")
		return
	}
	if rowsAffected == 0 {
		writeError(w, http.StatusBadRequest, "invalid or expired code")
		return
	}

	if err := h.Queries.ResetVerificationCodeLockout(r.Context(), email); err != nil {
		slog.Warn("failed to reset verification code lockout", "email", email, "error", err)
	}

	user, err := h.findManagedUser(r.Context(), email)
	if errors.Is(err, ErrAccountNotRegistered) && intent == authIntentSignup && h.signupOpenFor(email) {
		user, err = h.createPendingSignupUser(r.Context(), email)
	}
	// A new public signup is created pending. The account exists, but it gets
	// no session until an operator approves it.
	if err == nil && user.ApprovalStatus == approvalStatusPending {
		err = ErrAccountPendingApproval
	}
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrTemporarilyDisabledUser):
			writeError(w, http.StatusForbidden, auth.TemporarilyDisabledUserError)
		case errors.Is(err, ErrAccountPendingApproval):
			writeErrorCode(w, http.StatusForbidden, accountPendingApprovalCode, err.Error())
		case errors.Is(err, ErrAccountNotRegistered) && intent == authIntentLogin:
			writeErrorCode(w, http.StatusForbidden, accountNotRegisteredCode, err.Error())
		case errors.Is(err, ErrAccountNotRegistered), errors.Is(err, ErrAccountNotActive), errors.Is(err, ErrEmailNotAllowed):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			slog.Warn("login user lookup failed", append(logger.RequestAttrs(r), "error", err, "email", email)...)
			writeError(w, http.StatusInternalServerError, "failed to load user")
		}
		return
	}

	if h.challengeMFA(w, r, user, []string{auth.AMROTP}) {
		return
	}

	tokenString, err := h.issueJWT(user, []string{auth.AMROTP})
	if err != nil {
		if errors.Is(err, auth.ErrTemporarilyDisabledUser) {
			writeError(w, http.StatusForbidden, auth.TemporarilyDisabledUserError)
			return
		}
		if errors.Is(err, ErrAccountPendingApproval) {
			writeErrorCode(w, http.StatusForbidden, accountPendingApprovalCode, err.Error())
			return
		}
		slog.Warn("login failed", append(logger.RequestAttrs(r), "error", err, "email", req.Email)...)
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}
	if !h.recordLogin(w, r, user, "email_code") {
		return
	}

	// Set HttpOnly auth cookie (browser clients) + CSRF cookie.
	if err := auth.SetAuthCookies(w, tokenString); err != nil {
		slog.Warn("failed to set auth cookies", "error", err)
	}

	// Set CloudFront signed cookies for CDN access.
	if h.CFSigner != nil {
		for _, cookie := range h.CFSigner.SignedCookies(time.Now().Add(auth.AuthTokenTTL())) {
			http.SetCookie(w, cookie)
		}
	}

	slog.Info("user logged in", append(logger.RequestAttrs(r), "user_id", uuidToString(user.ID), "email", user.Email)...)
	writeJSON(w, http.StatusOK, LoginResponse{
		Token: tokenString,
		User:  h.userResponseForRequest(r.Context(), user),
	})
}

func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	user, err := h.Queries.GetUser(r.Context(), parseUUID(userID))
	if errors.Is(err, pgx.ErrNoRows) {
		// The credential no longer identifies an existing user. Return the
		// same terminal status as an expired token so clients can sign in again.
		writeError(w, http.StatusUnauthorized, "user not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}

	resp := h.userResponseForRequest(r.Context(), user)
	pending, err := pendingConsents(r.Context(), h.Queries, user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load consent state")
		return
	}
	resp.ConsentRequired = pending
	schedule, err := h.Queries.GetAccountDeletionSchedule(r.Context(), user.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load account state")
		return
	}
	if err == nil && schedule.Status == accountdeletion.StatusPending && schedule.DeletionScheduledAt.Valid {
		when := formatDeletionTime(schedule.DeletionScheduledAt)
		resp.DeletionScheduledAt = &when
	}
	writeJSON(w, http.StatusOK, resp)
}

type UpdateMeRequest struct {
	Name               *string `json:"name"`
	AvatarURL          *string `json:"avatar_url"`
	Language           *string `json:"language"`
	ProfileDescription *string `json:"profile_description"`
	// UIMode is "full" or "simple"; nil leaves it untouched.
	UIMode *string `json:"ui_mode"`
	// IANA tz to pin; "" clears back to NULL; nil leaves untouched.
	Timezone *string `json:"timezone"`
}

type GoogleLoginRequest struct {
	Code        string `json:"code"`
	RedirectURI string `json:"redirect_uri"`
}

type googleTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
}

type googleUserInfo struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

func writeGoogleLoginActionableError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, auth.ErrTemporarilyDisabledUser):
		writeErrorCode(w, http.StatusForbidden, googleLoginCodeAccountDisabled, auth.TemporarilyDisabledUserError)
	case errors.Is(err, ErrAccountNotRegistered):
		writeErrorCode(w, http.StatusForbidden, googleLoginCodeAccountNotRegistered, ErrAccountNotRegistered.Error())
	case errors.Is(err, ErrAccountNotActive):
		writeErrorCode(w, http.StatusForbidden, googleLoginCodeAccountNotActive, ErrAccountNotActive.Error())
	case errors.Is(err, ErrAccountPendingApproval):
		writeErrorCode(w, http.StatusForbidden, accountPendingApprovalCode, ErrAccountPendingApproval.Error())
	default:
		return false
	}
	return true
}

// googleOAuthClient bounds each Google OAuth call. The API server sets no
// WriteTimeout, so an unanswered call would otherwise hold the handler open.
var googleOAuthClient = &http.Client{Timeout: 15 * time.Second}

func (h *Handler) googleHTTPClient() *http.Client {
	if h.googleOAuthHTTPClient != nil {
		return h.googleOAuthHTTPClient
	}
	return googleOAuthClient
}

func (h *Handler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	var req GoogleLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Code == "" {
		writeError(w, http.StatusBadRequest, "code is required")
		return
	}

	clientID := os.Getenv("GOOGLE_CLIENT_ID")
	clientSecret := os.Getenv("GOOGLE_CLIENT_SECRET")
	if clientID == "" || clientSecret == "" {
		writeFeatureDisabled(w, "google_login_not_configured", "Google login is not configured")
		return
	}

	redirectURI := req.RedirectURI
	if redirectURI == "" {
		redirectURI = os.Getenv("GOOGLE_REDIRECT_URI")
	}

	// Exchange authorization code for tokens.
	tokenForm := url.Values{
		"code":          {req.Code},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
	}
	tokenReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(tokenForm.Encode()))
	if err != nil {
		slog.Error("failed to create google token request", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResp, err := h.googleHTTPClient().Do(tokenReq)
	if err != nil {
		slog.Error("google oauth token exchange failed", "error", err)
		writeError(w, http.StatusBadGateway, "failed to exchange code with Google")
		return
	}
	defer tokenResp.Body.Close()

	tokenBody, err := io.ReadAll(tokenResp.Body)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to read Google token response")
		return
	}

	if tokenResp.StatusCode != http.StatusOK {
		slog.Error("google oauth token exchange returned error", "status", tokenResp.StatusCode, "body", string(tokenBody))
		var tokenErr struct {
			Error string `json:"error"`
		}
		// Only a valid invalid_grant response identifies a rejected authorization
		// code. Configuration, provider and malformed responses are server failures.
		if err := json.Unmarshal(tokenBody, &tokenErr); err == nil &&
			tokenResp.StatusCode == http.StatusBadRequest && tokenErr.Error == "invalid_grant" {
			writeErrorCode(w, http.StatusBadRequest, googleLoginCodeInvalidOAuthCode, "failed to exchange code with Google")
			return
		}
		writeError(w, http.StatusBadGateway, "failed to exchange code with Google")
		return
	}

	var gToken googleTokenResponse
	if err := json.Unmarshal(tokenBody, &gToken); err != nil {
		writeError(w, http.StatusBadGateway, "failed to parse Google token response")
		return
	}
	if strings.TrimSpace(gToken.AccessToken) == "" {
		slog.Error("google oauth token response has no access token")
		writeError(w, http.StatusBadGateway, "invalid Google token response")
		return
	}

	// Fetch user info from Google.
	userInfoReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://www.googleapis.com/oauth2/v2/userinfo", nil)
	if err != nil {
		slog.Error("failed to create userinfo request", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	userInfoReq.Header.Set("Authorization", "Bearer "+gToken.AccessToken)

	userInfoResp, err := h.googleHTTPClient().Do(userInfoReq)
	if err != nil {
		slog.Error("google userinfo fetch failed", "error", err)
		writeError(w, http.StatusBadGateway, "failed to fetch user info from Google")
		return
	}
	defer userInfoResp.Body.Close()

	if userInfoResp.StatusCode != http.StatusOK {
		body, readErr := io.ReadAll(io.LimitReader(userInfoResp.Body, 4096))
		if readErr != nil {
			slog.Error("google userinfo error response could not be read", "status", userInfoResp.StatusCode, "error", readErr)
		} else {
			slog.Error("google userinfo returned error", "status", userInfoResp.StatusCode, "body", string(body))
		}
		writeError(w, http.StatusBadGateway, "failed to fetch user info from Google")
		return
	}

	var gUser *googleUserInfo
	if err := json.NewDecoder(userInfoResp.Body).Decode(&gUser); err != nil {
		writeError(w, http.StatusBadGateway, "failed to parse Google user info")
		return
	}
	if gUser == nil {
		writeError(w, http.StatusBadGateway, "invalid Google user info")
		return
	}

	email := strings.ToLower(strings.TrimSpace(gUser.Email))
	if email == "" {
		writeErrorCode(w, http.StatusBadRequest, googleLoginCodeAccountWithoutEmail, "Google did not provide an email address for this sign-in")
		return
	}

	if auth.IsTemporarilyDisabledUserEmail(email) {
		writeErrorCode(w, http.StatusForbidden, googleLoginCodeAccountDisabled, auth.TemporarilyDisabledUserError)
		return
	}

	user, err := h.findManagedUser(r.Context(), email)
	if err != nil {
		if writeGoogleLoginActionableError(w, err) {
			return
		}
		slog.Warn("login user lookup failed", append(logger.RequestAttrs(r), "error", err, "email", email)...)
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}

	// Update name and avatar from the Google profile when the name is still the
	// email prefix or the user has no avatar yet.
	needsUpdate := false
	newName := user.Name
	newAvatar := user.AvatarUrl

	if gUser.Name != "" && user.Name == strings.Split(email, "@")[0] {
		newName = gUser.Name
		needsUpdate = true
	}
	if gUser.Picture != "" && !user.AvatarUrl.Valid {
		newAvatar = pgtype.Text{String: gUser.Picture, Valid: true}
		needsUpdate = true
	}

	if needsUpdate {
		updated, err := h.Queries.UpdateUser(r.Context(), db.UpdateUserParams{
			ID:        user.ID,
			Name:      newName,
			AvatarUrl: newAvatar,
		})
		if err == nil {
			user = updated
		}
	}

	if h.challengeMFA(w, r, user, []string{auth.AMRGoogle}) {
		return
	}

	tokenString, err := h.issueJWT(user, []string{auth.AMRGoogle})
	if err != nil {
		if writeGoogleLoginActionableError(w, err) {
			return
		}
		slog.Warn("google login failed", append(logger.RequestAttrs(r), "error", err, "email", email)...)
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}
	if !h.recordLogin(w, r, user, "google") {
		return
	}

	if err := auth.SetAuthCookies(w, tokenString); err != nil {
		slog.Warn("failed to set auth cookies", "error", err)
	}

	if h.CFSigner != nil {
		for _, cookie := range h.CFSigner.SignedCookies(time.Now().Add(72 * time.Hour)) {
			http.SetCookie(w, cookie)
		}
	}

	slog.Info("user logged in via google", append(logger.RequestAttrs(r), "user_id", uuidToString(user.ID), "email", user.Email)...)
	writeJSON(w, http.StatusOK, LoginResponse{
		Token: tokenString,
		User:  h.userResponseForRequest(r.Context(), user),
	})
}

// IssueCliToken returns a fresh JWT for the authenticated user.
// This allows cookie-authenticated browser sessions to obtain a bearer token
// that can be handed off to the CLI via the cli_callback redirect.
//
// Machine credentials (mat_ task tokens, mcn_ cloud-node PATs) are refused
// here as well as at the router (MUL-8154), so a route refactor cannot turn
// a scoped agent credential into a long-lived session.
func (h *Handler) IssueCliToken(w http.ResponseWriter, r *http.Request) {
	if isMachineCredentialActor(r) {
		writeError(w, http.StatusForbidden, humanActorOnlyMessage)
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	user, err := h.Queries.GetUser(r.Context(), parseUUID(userID))
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	tokenString, err := h.issueJWT(user, sessionAMRFromRequest(r))
	if err != nil {
		if errors.Is(err, auth.ErrTemporarilyDisabledUser) {
			writeError(w, http.StatusForbidden, auth.TemporarilyDisabledUserError)
			return
		}
		if errors.Is(err, ErrAccountPendingApproval) {
			writeErrorCode(w, http.StatusForbidden, accountPendingApprovalCode, err.Error())
			return
		}
		slog.Warn("cli-token: failed to issue JWT", append(logger.RequestAttrs(r), "error", err, "user_id", userID)...)
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}
	if !h.recordLogin(w, r, user, "other") {
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"token": tokenString})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	auth.ClearAuthCookies(w)
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

func (h *Handler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	var req UpdateMeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	currentUser, err := h.Queries.GetUser(r.Context(), parseUUID(userID))
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	name := currentUser.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			writeError(w, http.StatusBadRequest, "name is required")
			return
		}
	}

	params := db.UpdateUserParams{
		ID:   currentUser.ID,
		Name: name,
	}
	if req.AvatarURL != nil {
		avatarURL, ok := h.acceptAvatarURL(w, r, *req.AvatarURL, currentUser.AvatarUrl.String)
		if !ok {
			return
		}
		params.AvatarUrl = pgtype.Text{String: avatarURL, Valid: true}
	}
	if req.Language != nil {
		lang := strings.TrimSpace(*req.Language)
		if _, ok := supportedLanguages[lang]; !ok {
			writeError(w, http.StatusBadRequest, "unsupported language")
			return
		}
		params.Language = pgtype.Text{String: lang, Valid: true}
	}
	if req.ProfileDescription != nil {
		// Count runes, not bytes: 2000 chars of Chinese must not be rejected
		// as ~6000 bytes. utf8.RuneCountInString handles invalid UTF-8 by
		// counting each bad byte as one rune, which still bounds the column.
		desc := strings.TrimSpace(*req.ProfileDescription)
		if utf8.RuneCountInString(desc) > MaxProfileDescriptionLen {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("profile_description exceeds %d characters", MaxProfileDescriptionLen))
			return
		}
		params.ProfileDescription = pgtype.Text{String: desc, Valid: true}
	}
	if req.UIMode != nil {
		mode := strings.TrimSpace(*req.UIMode)
		if mode != "full" && mode != "simple" {
			writeError(w, http.StatusBadRequest, "ui_mode must be full or simple")
			return
		}
		params.UiMode = pgtype.Text{String: mode, Valid: true}
	}

	if req.Timezone != nil {
		// Valid=false → column untouched; Valid=true + "" → clear to
		// NULL; Valid=true + IANA → set. Three-way semantics enforced
		// in the UpdateUser SQL CASE.
		tz := strings.TrimSpace(*req.Timezone)
		if tz != "" {
			if loc, err := time.LoadLocation(tz); err != nil || loc == nil {
				writeError(w, http.StatusBadRequest, "invalid timezone")
				return
			}
		}
		params.Timezone = pgtype.Text{String: tz, Valid: true}
	}

	updatedUser, err := h.Queries.UpdateUser(r.Context(), params)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update user")
		return
	}

	writeJSON(w, http.StatusOK, h.userResponseForRequest(r.Context(), updatedUser))
}
