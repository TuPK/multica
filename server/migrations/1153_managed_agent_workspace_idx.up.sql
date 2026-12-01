-- Lists the managed agents of a workspace, for the member view and the console.
CREATE INDEX CONCURRENTLY IF NOT EXISTS managed_agent_workspace_idx
    ON managed_agent (workspace_id);
