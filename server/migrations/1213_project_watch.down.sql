DELETE FROM issue_wakeup_receipt WHERE wakeup_id IN (SELECT id FROM issue_wakeup WHERE system_rule = 'project_watch');
DELETE FROM issue_wakeup WHERE system_rule = 'project_watch';
ALTER TABLE issue_wakeup DROP CONSTRAINT IF EXISTS issue_wakeup_system_rule_check;
ALTER TABLE issue_wakeup ADD CONSTRAINT issue_wakeup_system_rule_check
    CHECK (system_rule IN ('child_done', 'blockers_done'));
DROP TABLE IF EXISTS project_watch_finding;
DROP TABLE IF EXISTS project_watch;
