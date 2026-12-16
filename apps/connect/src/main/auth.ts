import type { CliRunner } from "./cli";

export interface DeviceCode {
  /** The page to open, with the code already filled in. */
  url: string;
  code: string;
  expiresIn: number;
}

export interface SignedIn {
  name: string;
  email: string;
}

/**
 * Signs this computer in to Delegora with a device code. The CLI prints a
 * device_code event first, then signed_in or error, one JSON object per line.
 * The app never sees the token; the CLI stores it.
 */
export async function signIn(
  run: CliRunner,
  onDeviceCode: (code: DeviceCode) => void,
  signal: AbortSignal,
): Promise<SignedIn> {
  let signedIn: SignedIn | null = null;
  let failure: string | null = null;

  const result = await run(["login", "--output", "json"], {
    signal,
    onLine: (line) => {
      const event = parseEvent(line);
      if (!event) return;
      if (event.event === "device_code" && typeof event.url === "string" && typeof event.code === "string") {
        onDeviceCode({
          url: event.url,
          code: event.code,
          expiresIn: typeof event.expires_in === "number" ? event.expires_in : 900,
        });
      } else if (event.event === "signed_in") {
        signedIn = {
          name: typeof event.name === "string" ? event.name : "",
          email: typeof event.email === "string" ? event.email : "",
        };
      } else if (event.event === "error") {
        failure = typeof event.message === "string" ? event.message : "sign-in failed";
      }
    },
  });

  if (signal.aborted) throw new Error("sign-in was cancelled");
  if (signedIn) return signedIn;
  throw new Error(failure ?? (result.stderr.trim() || `sign-in exited with ${result.code}`));
}

/** Removes this computer's Delegora sign-in. */
export async function signOut(run: CliRunner): Promise<boolean> {
  const result = await run(["auth", "logout"]);
  return result.code === 0;
}

function parseEvent(line: string): Record<string, unknown> | null {
  try {
    const value: unknown = JSON.parse(line);
    if (value && typeof value === "object" && "event" in value) {
      return value as Record<string, unknown>;
    }
  } catch {
    // Not an event line; the CLI may print other text.
  }
  return null;
}
