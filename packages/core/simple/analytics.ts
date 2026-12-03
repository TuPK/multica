import { captureEvent } from "../analytics";
import type { PilotProfession } from "./ui-mode";

/**
 * Emits `simple_profession_selected` with only the chosen pilot profession
 * slug. Never includes user identifiers or free-text input.
 */
export function trackSimpleProfessionSelected(profession: PilotProfession): void {
  captureEvent("simple_profession_selected", { profession });
}

/**
 * Emits `simple_job_started` with only the catalog `job_id` when the user
 * submits a job form. Never includes form field values or attachments.
 */
export function trackSimpleJobStarted(jobId: string): void {
  captureEvent("simple_job_started", { job_id: jobId });
}

/**
 * Emits `simple_team_install_finished` with `{ job_id, ok }` when squad
 * installation in `startJob` finishes or fails.
 */
export function trackSimpleTeamInstallFinished(jobId: string, ok: boolean): void {
  captureEvent("simple_team_install_finished", { job_id: jobId, ok });
}

/**
 * Emits `simple_task_marked_done` when the user marks a simple task done.
 */
export function trackSimpleTaskMarkedDone(): void {
  captureEvent("simple_task_marked_done");
}
