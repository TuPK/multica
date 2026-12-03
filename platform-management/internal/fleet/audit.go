package fleet

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
)

// AuditWriter writes audit entries on a pool, connection or transaction.
func AuditWriter(q db.DBTX) audit.Writer { return pgAudit{q: db.New(q)} }

type pgAudit struct{ q *db.Queries }

// InsertAuditEvent implements audit.Writer.
func (w pgAudit) InsertAuditEvent(ctx context.Context, e audit.Entry) error {
	ws, err := optionalUUID(e.WorkspaceID)
	if err != nil {
		return err
	}
	tenant, err := optionalUUID(e.TenantID)
	if err != nil {
		return err
	}
	detail := e.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return w.q.InsertAuditEvent(ctx, db.InsertAuditEventParams{
		WorkspaceID: ws, ActorType: e.ActorType, ActorID: pgtype.Text{String: e.ActorID, Valid: e.ActorID != ""},
		ActorLabel: e.ActorLabel, Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID,
		TargetLabel: e.TargetLabel, Detail: raw, Ip: e.IP, UserAgent: e.UserAgent, RequestID: e.RequestID, TenantID: tenant,
	})
}

func optionalUUID(s string) (pgtype.UUID, error) {
	if s == "" {
		return pgtype.UUID{}, nil
	}
	return parseUUID(s)
}
