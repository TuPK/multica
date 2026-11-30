import type { User } from "../types";

export const DEFAULT_PLATFORM_CONSOLE_URL = "http://localhost:30001";

const PLATFORM_CONSOLE_DEV_PORT = "30001";
const IPV4_HOST_RE = /^\d{1,3}(?:\.\d{1,3}){3}$/;

export interface ResolvePlatformConsoleUrlOptions {
  configuredUrl?: string | null;
  appUrl?: string | null;
  currentOrigin?: string | null;
}

export function canAccessPlatformConsole(
  user: Pick<User, "is_platform_staff"> | null | undefined,
): boolean {
  return user?.is_platform_staff === true;
}

export function normalizePlatformConsoleOrigin(raw: string | null | undefined): string | null {
  if (typeof raw !== "string") return null;
  const trimmed = raw.trim();
  if (!trimmed) return null;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return null;
    }
    if (!parsed.host || parsed.username || parsed.password) {
      return null;
    }
    if ((parsed.pathname && parsed.pathname !== "/") || parsed.search || parsed.hash) {
      return null;
    }
    return `${parsed.protocol}//${parsed.host}`;
  } catch {
    return null;
  }
}

function getBrowserOrigin(): string | null {
  if (typeof window === "undefined" || typeof window.location?.origin !== "string") {
    return null;
  }
  return normalizePlatformConsoleOrigin(window.location.origin);
}

function isLoopbackHostname(hostname: string): boolean {
  const normalized = hostname.toLowerCase();
  return normalized === "localhost" || normalized === "127.0.0.1" || normalized === "[::1]";
}

function isLocalOrIpHostname(hostname: string): boolean {
  if (isLoopbackHostname(hostname)) {
    return true;
  }
  if (hostname.startsWith("[") && hostname.endsWith("]")) {
    return true;
  }
  return IPV4_HOST_RE.test(hostname);
}

function isLoopbackOrigin(origin: string): boolean {
  try {
    return isLoopbackHostname(new URL(origin).hostname);
  } catch {
    return false;
  }
}

function derivePlatformConsoleFromOrigin(origin: string): string | null {
  try {
    const parsed = new URL(origin);
    const hostname = parsed.hostname.toLowerCase();
    if (isLocalOrIpHostname(hostname)) {
      return `${parsed.protocol}//${parsed.hostname}:${PLATFORM_CONSOLE_DEV_PORT}`;
    }
    if (hostname.startsWith("app.") || hostname.startsWith("api.")) {
      return `${parsed.protocol}//platform.${parsed.hostname.slice(4)}`;
    }
    if (hostname.startsWith("platform.")) {
      return `${parsed.protocol}//${parsed.host}`;
    }
    return null;
  } catch {
    return null;
  }
}

/**
 * Resolves the platform console login URL using server-provided configuration
 * first, then deriving cleanly from the active web origin or app URL.
 */
export function resolvePlatformConsoleUrl(
  options: ResolvePlatformConsoleUrlOptions = {},
): string {
  const configured = normalizePlatformConsoleOrigin(options.configuredUrl);
  if (configured) {
    return configured;
  }

  const explicitOrigin = normalizePlatformConsoleOrigin(options.currentOrigin);
  const browserOrigin = getBrowserOrigin();
  const appOrigin = normalizePlatformConsoleOrigin(options.appUrl);

  const orderedCandidates = [
    explicitOrigin,
    browserOrigin && !isLoopbackOrigin(browserOrigin) ? browserOrigin : null,
    appOrigin && !isLoopbackOrigin(appOrigin) ? appOrigin : null,
    browserOrigin,
    appOrigin,
  ];

  for (const candidate of orderedCandidates) {
    if (!candidate) continue;
    const derived = derivePlatformConsoleFromOrigin(candidate);
    if (derived) return derived;
  }

  return DEFAULT_PLATFORM_CONSOLE_URL;
}
