CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS work_step_task_uidx
    ON work_step (task_id);
