import { ApiError, errorCode } from "../api/client";

/**
 * True when the server refused a request because the account's trial ended with
 * no paid plan (403 trial_expired). The account is still signed in, so the client
 * neither ends the session nor retries: the popup asks for a plan instead.
 */
export function isTrialExpiredError(error: unknown): boolean {
  return error instanceof ApiError && error.status === 403 && errorCode(error) === "trial_expired";
}
