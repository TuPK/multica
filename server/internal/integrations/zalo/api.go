package zalo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// This file is the Zalo Bot Platform surface the adapter needs: getMe
// (install-time validation), sendMessage, getUpdates (polling) and setWebhook.
// Every method is a POST to <base>/bot<token>/<method> with a JSON body and a
// JSON envelope back. The client is hand-rolled over net/http, as Telegram's is.
//
// The bot token is part of the request path. net/http puts the URL in its
// transport errors, and a server may echo the path in an error description, so
// every error leaving this file has the token removed first (redact).

// defaultAPIBase is the production Bot API host. Tests point the base at an
// httptest server; nothing in the test suite reaches this host.
const defaultAPIBase = "https://bot-api.zaloplatforms.com"

// apiBaseEnv overrides the Bot API host when no base is passed. It exists only so
// the end-to-end suite can point the server at a local fake; deployments leave it
// unset.
const apiBaseEnv = "DELEGORA_ZALO_API_BASE_URL"

// MaxMessageChars is the longest text sendMessage accepts, in characters.
const MaxMessageChars = 2000

const (
	// callTimeout bounds every call except getUpdates, which holds the request
	// open for its own timeout.
	callTimeout = 15 * time.Second
	// pollGrace is added to the getUpdates hold so the HTTP deadline does not
	// fire before Zalo answers an empty poll.
	pollGrace = 10 * time.Second
	// maxResponseBytes bounds how much of one response is read.
	maxResponseBytes = 1 << 20

	redactedToken = "[token]"
)

// ErrMessageLength means the text is empty or longer than MaxMessageChars. It is
// returned before any request is made.
var ErrMessageLength = fmt.Errorf("zalo: message text must be 1 to %d characters", MaxMessageChars)

// Bot is the identity getMe returns.
type Bot struct {
	// ID is the bot's account id; it is the routing key of the installation.
	ID string
	// Name is the account name Zalo shows for the bot.
	Name string
}

// User is the sender of a message.
type User struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	IsBot       bool   `json:"is_bot"`
}

// Chat is the conversation a message belongs to.
type Chat struct {
	ID       string `json:"id"`
	ChatType string `json:"chat_type"`
}

// Message is the subset of a Zalo message the adapter reads.
type Message struct {
	MessageID   string `json:"message_id"`
	Date        int64  `json:"date"`
	MessageType string `json:"message_type"`
	From        *User  `json:"from"`
	Chat        Chat   `json:"chat"`
	Text        string `json:"text"`
	// PhotoURL and Caption belong to an image message, VoiceURL to a voice
	// message, LinkURL and Title to a link message. Zalo documents the other
	// per-type fields too; only these are read.
	PhotoURL string `json:"photo_url"`
	Caption  string `json:"caption"`
	VoiceURL string `json:"voice_url"`
	LinkURL  string `json:"link_url"`
	Title    string `json:"title"`
}

// Update is one inbound event, as getUpdates returns it and as a webhook
// delivers it.
type Update struct {
	EventName string   `json:"event_name"`
	Message   *Message `json:"message"`
}

// botAPI is one bot's Bot API client. The install flow, the polling loop and
// the notifier depend on this interface, so tests substitute a fake and never
// reach Zalo.
type botAPI interface {
	GetMe(ctx context.Context) (Bot, error)
	SendMessage(ctx context.Context, chatID, text string) (messageID string, err error)
	// GetUpdates holds the request open for up to timeoutSecs. It returns nil,
	// nil when there is no event.
	GetUpdates(ctx context.Context, timeoutSecs int) (*Update, error)
	// SetWebhook registers url, and the secret Zalo sends back in the
	// X-Bot-Api-Secret-Token header (8 to 256 characters).
	SetWebhook(ctx context.Context, url, secret string) error
}

// requestError is a failure to complete the HTTP exchange (DNS, connection,
// timeout, cancellation). Its text names the method only; the cause is kept for
// errors.Is and errors.As, and has been redacted.
type requestError struct {
	method string
	cause  error
}

func (e *requestError) Error() string { return fmt.Sprintf("zalo: %s request failed", e.method) }
func (e *requestError) Unwrap() error { return e.cause }

// apiError is a non-OK answer from the Bot API.
type apiError struct {
	Code        int
	Description string
}

func (e *apiError) Error() string {
	if e.Description == "" {
		return fmt.Sprintf("zalo api: %d", e.Code)
	}
	return fmt.Sprintf("zalo api: %d %s", e.Code, e.Description)
}

// redactedError carries only already-redacted text. It is used for a cause
// whose own text held the token and whose type is not worth preserving.
type redactedError struct{ msg string }

func (e *redactedError) Error() string { return e.msg }

// apiClient implements botAPI over net/http.
type apiClient struct {
	base   string // no trailing slash
	token  string
	client *http.Client
}

var _ botAPI = (*apiClient)(nil)

func newAPIClient(base, token string, client *http.Client) *apiClient {
	if base == "" {
		base = strings.TrimSpace(os.Getenv(apiBaseEnv))
	}
	if base == "" {
		base = defaultAPIBase
	}
	if client == nil {
		client = &http.Client{}
	}
	return &apiClient{base: strings.TrimRight(base, "/"), token: token, client: client}
}

// envelope is the Bot API response wrapper.
type envelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
}

// redact removes the token, and the path segment it sits in, from s.
func (a *apiClient) redact(s string) string {
	if a.token == "" {
		return s
	}
	return strings.ReplaceAll(s, a.token, redactedToken)
}

// sanitizeTransportErr returns err with the token removed from every layer that
// prints it. A *url.Error (net/http's wrapper, which holds the request URL) is
// rebuilt around the redacted URL so errors.Is and errors.As on the inner error
// still classify a timeout or a cancellation.
func (a *apiClient) sanitizeTransportErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return &url.Error{Op: ue.Op, URL: a.redact(ue.URL), Err: a.sanitizeTransportErr(ue.Err)}
	}
	if text := err.Error(); strings.Contains(text, a.token) && a.token != "" {
		return &redactedError{msg: a.redact(text)}
	}
	return err
}

// call POSTs one method with params as the JSON body and decodes the result
// into out (skipped when out is nil, or when the result is null).
func (a *apiClient) call(ctx context.Context, method string, timeout time.Duration, params, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var body io.Reader
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("zalo: encode %s params: %w", method, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"/bot"+a.token+"/"+method, body)
	if err != nil {
		return fmt.Errorf("zalo: build %s request failed", method)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return &requestError{method: method, cause: a.sanitizeTransportErr(err)}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return &requestError{method: method, cause: a.sanitizeTransportErr(err)}
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		// Not the Bot API's JSON (a gateway page, say). The body is not quoted:
		// it may echo the request path.
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &apiError{Code: resp.StatusCode}
		}
		return fmt.Errorf("zalo: decode %s response (http %d)", method, resp.StatusCode)
	}
	if !env.OK {
		code := env.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		return &apiError{Code: code, Description: a.redact(env.Description)}
	}
	if out != nil && len(env.Result) > 0 && string(env.Result) != "null" {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("zalo: decode %s result", method)
		}
	}
	return nil
}

// flexID reads an id that Zalo may send as a string or as a number.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexID(v)
		return nil
	}
	*f = flexID(s)
	return nil
}

func (a *apiClient) GetMe(ctx context.Context) (Bot, error) {
	var res struct {
		ID          flexID `json:"id"`
		AccountName string `json:"account_name"`
		DisplayName string `json:"display_name"`
	}
	if err := a.call(ctx, "getMe", callTimeout, struct{}{}, &res); err != nil {
		return Bot{}, err
	}
	name := res.AccountName
	if name == "" {
		name = res.DisplayName
	}
	return Bot{ID: string(res.ID), Name: name}, nil
}

func (a *apiClient) SendMessage(ctx context.Context, chatID, text string) (string, error) {
	if n := utf8.RuneCountInString(text); n < 1 || n > MaxMessageChars {
		return "", ErrMessageLength
	}
	var res struct {
		MessageID flexID `json:"message_id"`
	}
	err := a.call(ctx, "sendMessage", callTimeout, map[string]any{"chat_id": chatID, "text": text}, &res)
	return string(res.MessageID), err
}

func (a *apiClient) GetUpdates(ctx context.Context, timeoutSecs int) (*Update, error) {
	var up Update
	err := a.call(ctx, "getUpdates", time.Duration(timeoutSecs)*time.Second+pollGrace, map[string]any{"timeout": timeoutSecs}, &up)
	if err != nil {
		return nil, err
	}
	if up.EventName == "" && up.Message == nil {
		return nil, nil
	}
	return &up, nil
}

// SetWebhook succeeds once Zalo has saved the URL. Zalo keeps the URL even when
// its own probe of it fails, so the probe's outcome is not an error here.
func (a *apiClient) SetWebhook(ctx context.Context, url, secret string) error {
	return a.call(ctx, "setWebhook", callTimeout, map[string]any{"url": url, "secret_token": secret}, nil)
}
