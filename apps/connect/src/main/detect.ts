import type { CliRunner } from "./cli";

/**
 * The provider ids of the AI tools the daemon finds on this computer, from
 * `delegora daemon probe-runtimes`. The same probe the daemon uses to register
 * runtimes, so the app and the server agree. Empty when the probe fails.
 */
export async function detectTools(run: CliRunner): Promise<string[]> {
  const result = await run(["daemon", "probe-runtimes"]);
  if (result.code !== 0) return [];
  try {
    const parsed: unknown = JSON.parse(result.stdout);
    if (!parsed || typeof parsed !== "object") return [];
    const summary = (parsed as { provider_summary?: unknown }).provider_summary;
    if (!summary || typeof summary !== "object") return [];
    return Object.keys(summary);
  } catch {
    return [];
  }
}
