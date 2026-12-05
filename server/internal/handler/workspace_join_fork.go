package handler

// CreateMember takes nobody into a workspace that is marked for deletion or is
// already gone; a join that hits this answers with these.
const (
	workspaceDeletionPendingCode    = "workspace_deletion_pending"
	workspaceDeletionPendingMessage = "this workspace is being deleted"
)
