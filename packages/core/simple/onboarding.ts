import { RESERVED_SLUGS } from "../paths/reserved-slugs";

function stripVietnameseDiacritics(input: string): string {
  return input
    .replace(/đ/g, "d")
    .replace(/Đ/g, "D")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "");
}

function toValidSlug(raw: string): string {
  const cleaned = stripVietnameseDiacritics(raw)
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return cleaned || "workspace";
}

/**
 * Derives a workspace name, non-reserved slug, and issue prefix from the
 * user's name for zero-friction simple-mode onboarding.
 */
export function simpleWorkspaceDraft(
  userName: string,
  attempt: number,
): { name: string; slug: string; issuePrefix: string } {
  const trimmed = userName.trim();
  const name = trimmed || "Workspace";
  const baseSlug = toValidSlug(trimmed);

  let slug = attempt > 0 ? `${baseSlug}-${attempt + 1}` : baseSlug;
  let guard = 0;
  while (RESERVED_SLUGS.has(slug)) {
    guard += 1;
    const suffix = attempt + guard;
    slug = suffix > 1 ? `${baseSlug}-ws-${suffix}` : `${baseSlug}-ws`;
  }

  const issuePrefix =
    slug.replace(/[^a-z0-9]/g, "").slice(0, 4).toUpperCase() || "WS";

  return { name, slug, issuePrefix };
}

/**
 * Whether onboarding may skip the workspace-name and machine steps for a
 * managed machine. Only a machine that is running or being prepared counts;
 * anything else keeps the connect step, which has a Skip button.
 */
export function managedMachineReadyForFastPath(ensured: {
  status: "running" | "preparing" | "unavailable" | "failed";
}): boolean {
  return ensured.status === "running" || ensured.status === "preparing";
}
