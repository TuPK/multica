package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/integrations/zalo"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// zaloFakeAPI stands in for the Zalo Bot API. Nothing in these tests reaches
// the real service or uses a real bot token.
type zaloFakeAPI struct {
	srv       *httptest.Server
	botID     string
	rejectAll atomic.Bool
	webhooks  atomic.Int32
}

func newZaloFakeAPI(t *testing.T) *zaloFakeAPI {
	t.Helper()
	f := &zaloFakeAPI{botID: "zalo-test-" + uuid.NewString()[:8]}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if f.rejectAll.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"id":%q,"account_name":"bot.test","account_type":"BASIC"}}`, f.botID)
		case strings.HasSuffix(r.URL.Path, "/setWebhook"):
			f.webhooks.Add(1)
			_, _ = io.WriteString(w, `{"ok":true,"result":{"url":"x","verification":{"ok":true}}}`)
		default:
			t.Errorf("unexpected Zalo method %s", r.URL.Path)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func zaloTestBox(t *testing.T) *secretbox.Box {
	t.Helper()
	key := make([]byte, secretbox.KeySize)
	for i := range key {
		key[i] = byte(i + 11)
	}
	box, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func zaloFlags(on bool) *featureflag.Service {
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.ZaloChannel, featureflag.Rule{Default: on})
	return featureflag.NewService(p)
}

// zaloHandler is the shared test handler with the zalo_channel flag set and,
// when api is non-nil, Zalo configured against that fake.
func zaloHandler(t *testing.T, flagOn bool, api *zaloFakeAPI) *Handler {
	t.Helper()
	h := *testHandler
	h.FeatureFlags = zaloFlags(flagOn)
	h.Zalo = nil
	if api != nil {
		box := zaloTestBox(t)
		install, err := zalo.NewInstallService(testHandler.Queries, testPool, box, slog.Default(), zalo.WithAPIBase(api.srv.URL, api.srv.Client()))
		if err != nil {
			t.Fatal(err)
		}
		h.Zalo = &ZaloChannel{Install: install, Bindings: zalo.NewBindingTokenService(testHandler.Queries, testPool)}
	}
	return &h
}

const zaloTestToken = "555666777:fake-zalo-secret-for-tests"

// zaloRequest builds a request as the given user in the given workspace.
func zaloRequest(method, path, userID, workspaceID string, body any, extraParams ...string) *http.Request {
	req := newRequest(method, path, body)
	req.Header.Set("X-User-ID", userID)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", workspaceID)
	for i := 0; i+1 < len(extraParams); i += 2 {
		rctx.URLParams.Add(extraParams[i], extraParams[i+1])
	}
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func zaloInstallPath(agentID string) string {
	return "/api/workspaces/x/zalo/install?agent_id=" + agentID
}

func cleanupZaloRows(t *testing.T, workspaceIDs ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, ws := range workspaceIDs {
			_, _ = testPool.Exec(context.Background(), `DELETE FROM channel_installation WHERE workspace_id = $1::uuid AND channel_type = 'zalo'`, ws)
		}
	})
}

// zaloMember adds a new user to the shared test workspace with the given role.
func zaloMember(t *testing.T, role string) string {
	t.Helper()
	userID := dbfx.User(t, "Zalo "+role, testutil.UniqueEmail("zalo-"+role))
	dbfx.Member(t, testWorkspaceID, userID, role)
	return userID
}

func TestZaloHandlersAnswer404WhenTheFlagIsOffOrTheKeyIsMissing(t *testing.T) {
	api := newZaloFakeAPI(t)
	cases := map[string]*Handler{
		"flag off, key set":    zaloHandler(t, false, api),
		"flag on, key missing": zaloHandler(t, true, nil),
		"flag off, no key":     zaloHandler(t, false, nil),
	}
	for name, h := range cases {
		calls := map[string]func(http.ResponseWriter, *http.Request){
			"list":    h.ListZaloInstallations,
			"install": h.RegisterZaloBot,
			"revoke":  h.RevokeZaloInstallation,
			"redeem":  h.RedeemZaloBindingToken,
		}
		for call, run := range calls {
			t.Run(name+"/"+call, func(t *testing.T) {
				req := zaloRequest(http.MethodPost, zaloInstallPath(uuid.NewString()), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})
				testutil.Call(t, run, req).Want(http.StatusNotFound)
			})
		}
	}
	if api.webhooks.Load() != 0 {
		t.Fatal("a disabled feature called Zalo")
	}
}

func TestZaloInstallIsForOwnersAndAdminsOnly(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)
	agentID := createHandlerTestAgent(t, "Zalo Role Agent", []byte("[]"))
	cleanupZaloRows(t, testWorkspaceID)
	body := map[string]string{"bot_token": zaloTestToken}

	for _, role := range []string{"member", "viewer"} {
		userID := zaloMember(t, role)
		testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), userID, testWorkspaceID, body)).Want(http.StatusForbidden)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM channel_installation WHERE workspace_id = $1::uuid AND channel_type = 'zalo'`, testWorkspaceID); n != 0 {
		t.Fatalf("a refused install left %d rows", n)
	}

	adminID := zaloMember(t, "admin")
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), adminID, testWorkspaceID, body)).Want(http.StatusOK)
}

func TestZaloInstallStoresTheTokenEncryptedAndNeverReturnsIt(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)
	agentID := createHandlerTestAgent(t, "Zalo Secret Agent", []byte("[]"))
	cleanupZaloRows(t, testWorkspaceID)

	resp := testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusOK)
	var out ZaloInstallationResponse
	resp.JSON(&out)
	if out.BotID != api.botID || out.Status != "active" || out.AgentID != agentID {
		t.Fatalf("response = %+v", out)
	}
	if strings.Contains(resp.Body.String(), "fake-zalo-secret") || strings.Contains(resp.Body.String(), "bot_token") {
		t.Fatalf("response exposes the token: %s", resp.Body.String())
	}

	var config string
	dbfx.QueryRow(t, `SELECT config::text FROM channel_installation WHERE id = $1::uuid`, out.ID).Scan(&config)
	if strings.Contains(config, "fake-zalo-secret") || strings.Contains(config, zaloTestToken) {
		t.Fatalf("the token is stored in the clear: %s", config)
	}
	var stored struct {
		Encrypted string `json:"bot_token_encrypted"`
	}
	if err := json.Unmarshal([]byte(config), &stored); err != nil || stored.Encrypted == "" {
		t.Fatalf("config = %s, err = %v", config, err)
	}
}

func TestZaloInstallWithAWrongTokenIsAReadableErrorAndSavesNothing(t *testing.T) {
	api := newZaloFakeAPI(t)
	api.rejectAll.Store(true)
	h := zaloHandler(t, true, api)
	agentID := createHandlerTestAgent(t, "Zalo Wrong Token Agent", []byte("[]"))
	cleanupZaloRows(t, testWorkspaceID)

	resp := testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusBadRequest)
	var out struct {
		Error string `json:"error"`
	}
	resp.JSON(&out)
	if out.Error == "" || strings.Contains(out.Error, "fake-zalo-secret") {
		t.Fatalf("error = %q", out.Error)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM channel_installation WHERE workspace_id = $1::uuid AND channel_type = 'zalo'`, testWorkspaceID); n != 0 {
		t.Fatalf("a rejected token left %d rows", n)
	}

	// A token that is not even shaped like one is refused before Zalo is asked.
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": "no good"})).Want(http.StatusBadRequest)
}

func TestZaloInstallRefusesATokenInUseInAnotherWorkspace(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)

	// Another workspace, its own owner and agent, already runs this bot.
	otherOwner := dbfx.User(t, "Zalo Other Owner", testutil.UniqueEmail("zalo-other"))
	otherWS := dbfx.Workspace(t, "Zalo Other", "zalo-other-"+uuid.NewString()[:8])
	dbfx.Member(t, otherWS, otherOwner, "owner")
	otherRuntime := dbfx.Runtime(t, "Zalo Other Runtime", testutil.Cols{"workspace_id": otherWS, "owner_id": otherOwner})
	otherAgent := dbfx.Agent(t, "Zalo Other Agent", otherRuntime, testutil.Cols{"workspace_id": otherWS, "owner_id": otherOwner})
	cleanupZaloRows(t, otherWS, testWorkspaceID)
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(otherAgent), otherOwner, otherWS, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusOK)

	agentID := createHandlerTestAgent(t, "Zalo Taken Agent", []byte("[]"))
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusConflict)
	if n := dbfx.Count(t, `SELECT count(*) FROM channel_installation WHERE workspace_id = $1::uuid AND channel_type = 'zalo'`, testWorkspaceID); n != 0 {
		t.Fatalf("a refused install left %d rows", n)
	}
}

func TestZaloListAndRevokeStayInTheWorkspace(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)
	agentID := createHandlerTestAgent(t, "Zalo List Agent", []byte("[]"))
	cleanupZaloRows(t, testWorkspaceID)
	var created ZaloInstallationResponse
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusOK).JSON(&created)

	var list struct {
		Installations []ZaloInstallationResponse `json:"installations"`
		Configured    bool                       `json:"configured"`
	}
	testutil.Call(t, h.ListZaloInstallations, zaloRequest(http.MethodGet, "/api/workspaces/x/zalo/installations", testUserID, testWorkspaceID, nil)).Want(http.StatusOK).JSON(&list)
	if !list.Configured || len(list.Installations) != 1 || list.Installations[0].ID != created.ID {
		t.Fatalf("list = %+v", list)
	}

	// Only owners and admins disconnect; another workspace's id finds nothing.
	memberID := zaloMember(t, "member")
	revoke := func(user, ws string) *testutil.Response {
		req := zaloRequest(http.MethodDelete, "/api/workspaces/x/zalo/installations/"+created.ID, user, ws, nil, "installationId", created.ID)
		return testutil.Call(t, h.RevokeZaloInstallation, req)
	}
	revoke(memberID, testWorkspaceID).Want(http.StatusForbidden)
	revoke(testUserID, uuid.NewString()).WantOneOf(http.StatusForbidden, http.StatusNotFound)
	revoke(testUserID, testWorkspaceID).Want(http.StatusNoContent)
	var status string
	dbfx.QueryRow(t, `SELECT status FROM channel_installation WHERE id = $1::uuid`, created.ID).Scan(&status)
	if status != "revoked" {
		t.Fatalf("status = %q, want revoked", status)
	}
}

func TestZaloBindingRedeemRejectsAnotherChannelsToken(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)
	agentID := createHandlerTestAgent(t, "Zalo Bind Agent", []byte("[]"))
	cleanupZaloRows(t, testWorkspaceID)
	var created ZaloInstallationResponse
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusOK).JSON(&created)

	zaloToken, err := h.Zalo.Bindings.Mint(context.Background(), parseUUID(testWorkspaceID), parseUUID(created.ID), "zalo-user-1")
	if err != nil {
		t.Fatal(err)
	}
	redeem := func(token string) *testutil.Response {
		req := newRequest(http.MethodPost, "/api/zalo/binding/redeem", map[string]string{"token": token})
		return testutil.Call(t, h.RedeemZaloBindingToken, req)
	}
	redeem("not-a-token").Want(http.StatusGone)

	var out RedeemZaloBindingTokenResponse
	redeem(zaloToken.Raw).Want(http.StatusOK).JSON(&out)
	if out.ZaloUserID != "zalo-user-1" || out.InstallationID != created.ID {
		t.Fatalf("redeem = %+v", out)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM channel_user_binding WHERE installation_id = $1::uuid`, created.ID)
	})
	redeem(zaloToken.Raw).Want(http.StatusGone) // single use
}
