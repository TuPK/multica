-- Refuses a task for a managed agent that is paused, or that is still free after
-- its workspace used its monthly free tasks. A trigger
-- rather than a check in each enqueue path: tasks are inserted from about twenty
-- call sites (issues, mentions, chat, wakeups, retries, autopilot), and a missed
-- path would let a paused agent run. The month is the UTC calendar month of the
-- new task, and metered_from ends the free period, as in
-- internal/managedagent.IsFree and MonthWindow. Refusals raise the codes
-- managed_agent_paused and managed_agent_free_task_cap_reached.
-- The count is not locked: two concurrent inserts can both pass at the last free
-- task and exceed the cap by the number of inserts that raced.
CREATE OR REPLACE FUNCTION managed_agent_enqueue_gate() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    ma RECORD;
    month_start TIMESTAMPTZ;
    used BIGINT;
BEGIN
    SELECT workspace_id, billing_mode, status, free_task_cap, metered_from
      INTO ma
      FROM managed_agent
     WHERE agent_id = NEW.agent_id;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;
    IF ma.status = 'paused' THEN
        RAISE EXCEPTION '%', 'managed_agent_paused' USING ERRCODE = 'P0001';
    END IF;
    IF ma.billing_mode = 'free' OR (ma.metered_from IS NOT NULL AND NEW.created_at < ma.metered_from) THEN
        month_start := date_trunc('month', NEW.created_at AT TIME ZONE 'UTC') AT TIME ZONE 'UTC';
        SELECT COUNT(*) INTO used
          FROM agent_task_queue atq
          JOIN managed_agent m ON m.agent_id = atq.agent_id
         WHERE m.workspace_id = ma.workspace_id
           AND atq.created_at >= month_start
           AND atq.created_at < month_start + INTERVAL '1 month'
           AND (m.metered_from IS NULL OR atq.created_at < m.metered_from);
        IF used >= ma.free_task_cap THEN
            RAISE EXCEPTION '%', 'managed_agent_free_task_cap_reached' USING ERRCODE = 'P0001';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_managed_agent_enqueue_gate ON agent_task_queue;
CREATE TRIGGER trg_managed_agent_enqueue_gate
BEFORE INSERT ON agent_task_queue
FOR EACH ROW
EXECUTE FUNCTION managed_agent_enqueue_gate();
