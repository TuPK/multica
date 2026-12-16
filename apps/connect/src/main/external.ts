/**
 * The only address the app opens in the browser: an https address. Anything
 * else (file:, custom schemes, http) is refused. Returns the normalized
 * address, or null when it must not be opened.
 */
export function safeExternalUrl(input: unknown): string | null {
  if (typeof input !== "string") return null;
  try {
    const url = new URL(input);
    return url.protocol === "https:" ? url.toString() : null;
  } catch {
    return null;
  }
}
