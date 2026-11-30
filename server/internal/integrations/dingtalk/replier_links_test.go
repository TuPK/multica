package dingtalk

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

func TestIssueMarkdownIdentifierUsesWorkspaceAndStableID(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	issueID, err := util.ParseUUID(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, base, slug, key string
		number                int32
		missingID             bool
		want                  string
	}{
		{name: "identifier", base: "https://delegora.example/", slug: "team-b", key: "ALHE-6", want: "[ALHE-6](https://delegora.example/team-b/issues/" + id + ")"},
		{name: "link label punctuation", base: "https://delegora.example", slug: "team-b", key: "A[B]*_`\\-6", want: "[A\\[B\\]\\*\\_\\`\\\\-6](https://delegora.example/team-b/issues/" + id + ")"},
		{name: "number uses UUID target", base: "https://delegora.example", slug: "team-b", number: 6, want: "[#6](https://delegora.example/team-b/issues/" + id + ")"},
		{name: "UUID display fallback", base: "https://delegora.example", slug: "team-b", want: "[11111111-2222-4333-8444-555555555555](https://delegora.example/team-b/issues/" + id + ")"},
		{name: "local app", base: "http://localhost:3000", slug: "team-b", key: "ALHE-6", want: "[ALHE-6](http://localhost:3000/team-b/issues/" + id + ")"},
		{name: "base path", base: " https://delegora.example/apps/delegora/ ", slug: "team-b", key: "ALHE-6", want: "[ALHE-6](https://delegora.example/apps/delegora/team-b/issues/" + id + ")"},
		{name: "parentheses in base path", base: "https://delegora.example/apps/(dev)", slug: "team-b", key: "ALHE-6", want: "[ALHE-6](https://delegora.example/apps/%28dev%29/team-b/issues/" + id + ")"},
		{name: "missing base", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "invalid base", base: "https://[", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "missing scheme", base: "delegora.example", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "unsupported scheme", base: "javascript:alert(1)", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "missing host", base: "https:///app", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "credentials", base: "https://user:secret@delegora.example", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "query", base: "https://delegora.example?token=private", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "fragment", base: "https://delegora.example#other", slug: "team-b", key: "ALHE-6", want: "ALHE-6"},
		{name: "missing workspace", base: "https://delegora.example", key: "ALHE-6", want: "ALHE-6"},
		{name: "missing issue ID", base: "https://delegora.example", slug: "team-b", key: "ALHE-6", missingID: true, want: "ALHE-6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := engine.Result{IssueID: issueID, IssueIdentifier: tc.key, IssueWorkspaceSlug: tc.slug, IssueNumber: tc.number}
			if tc.missingID {
				res.IssueID = pgtype.UUID{}
			}
			if got := issueMarkdownIdentifier(res, tc.base); got != tc.want {
				t.Fatalf("identifier = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReplierMissingIssueLinkConfigStillConfirms(t *testing.T) {
	for _, tc := range []struct{ name, appURL, slug string }{
		{"missing app URL", "", "team-b"},
		{"missing result workspace slug", "https://delegora.example", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDingtalkSendServer(t)
			config, err := json.Marshal(installConfig{AppID: "app", RobotCode: "robot", AppSecretEncrypted: base64.StdEncoding.EncodeToString([]byte("secret"))})
			if err != nil {
				t.Fatal(err)
			}
			inst := engine.ResolvedInstallation{Platform: db.ChannelInstallation{Config: config}}
			r := NewOutboundReplier(OutboundReplierConfig{Client: NewClient(nil, d.srv.URL), AppURL: tc.appURL})
			msg := channel.InboundMessage{Source: channel.Source{ChannelType: TypeDingTalk, ChatType: channel.ChatTypeGroup, ChatID: "conversation"}}
			r.Reply(context.Background(), inst, msg, engine.Result{Outcome: engine.OutcomeIngested, IssueID: pgtype.UUID{Valid: true}, IssueIdentifier: "ALHE-6", IssueTitle: "1+1=?", IssueWorkspaceSlug: tc.slug})
			if len(d.sendBodies) != 1 || d.lastPath != pathSendGroup {
				t.Fatalf("sends=%d path=%q", len(d.sendBodies), d.lastPath)
			}
			var got markdownParam
			if err := json.Unmarshal([]byte(d.lastBody["msgParam"].(string)), &got); err != nil {
				t.Fatal(err)
			}
			if got.Text != "✅ Created ALHE-6 — 1+1=?" {
				t.Fatalf("confirmation = %q", got.Text)
			}
		})
	}
}
