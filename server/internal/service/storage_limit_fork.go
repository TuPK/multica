package service

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/planlimit"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// LockStorageQuota is the authoritative check of the storage_bytes gate.
// StorageQuota.Admit takes no lock, so it only spares a request that cannot fit
// the work of storing; this one runs, under the quota's advisory lock, in the
// transaction that inserts the attachment rows. q must be bound to it.
func LockStorageQuota(ctx context.Context, q *db.Queries, quota planlimit.Policy, workspaceID pgtype.UUID, bytes int64) error {
	err := quota.Admit(ctx, q, workspaceID, bytes, planlimit.SumAttachmentBytes(q, workspaceID))
	var reached *planlimit.ReachedError
	if errors.As(err, &reached) {
		return &StorageLimitReachedError{Used: reached.Used, Limit: reached.Limit}
	}
	return err
}

// admitSourceContextStorage takes a capture's copied attachments into the
// quota on the transaction that persists them.
func admitSourceContextStorage(ctx context.Context, q *db.Queries, capture SourceContextCapture) error {
	if len(capture.Clones) == 0 {
		return nil
	}
	return LockStorageQuota(ctx, q, capture.StorageQuota, capture.WorkspaceID, SourceContextCloneBytes(capture.Clones))
}
