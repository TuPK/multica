package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

func TestLoadRunReadsTheGrantFromTheAPI(t *testing.T) {
	grant := strings.Replace(sdlcaudit.GrantTemplate, "2027", "2999", 1)
	comments := map[string][]map[string]any{
		"DS-1": {{"id": "c1", "author_type": "agent", "content": grant, "created_at": "2026-01-01T00:00:00Z"}},
		"DS-2": {{"id": "c2", "author_type": "member", "author_id": "m", "content": grant, "created_at": "2026-01-02T00:00:00Z"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, ok := comments[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/issues/"), "/comments")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(list)
	}))
	defer srv.Close()
	t.Setenv("DELEGORA_SERVER_URL", srv.URL)
	t.Setenv("DELEGORA_TOKEN", "test")
	t.Setenv("DELEGORA_WORKSPACE_ID", "w")
	t.Chdir(t.TempDir())
	must(t, os.WriteFile(filepath.Join(".", "grant.txt"), []byte(grant), 0o644))
	ask := func(authorization, request string) (*sdlcaudit.LoadGrant, string) {
		cmd := &cobra.Command{}
		cmd.Flags().String("issue", request, "")
		cmd.SetContext(t.Context())
		return auditLoadGrant(cmd, authorization)
	}
	if g, why := ask("DS-1", "DS-2"); g == nil || g.CommentID != "c2" || g.AuthorID != "m" {
		t.Errorf("%+v %s", g, why)
	}
	for _, c := range [][2]string{{"DS-1", ""}, {"", ""}, {"DS-404", "DS-2"}} {
		if g, why := ask(c[0], c[1]); g != nil || why == "" {
			t.Errorf("%v: %+v %q", c, g, why)
		}
	}
}
