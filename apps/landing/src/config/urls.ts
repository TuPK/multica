export const DEFAULT_APP_URL = "http://localhost:30000";
export const DEFAULT_PLATFORM_URL = "http://localhost:30001";

export interface LandingUrlEnv {
  PUBLIC_APP_URL?: string | undefined;
  PUBLIC_PLATFORM_URL?: string | undefined;
}

export interface LandingUrls {
  appOrigin: string;
  platformOrigin: string;
  appLogin: string;
  appSignup: string;
  platformLogin: string;
}

export function normalizeBaseUrl(raw: string | undefined, fallback: string): string {
  const trimmed = typeof raw === "string" ? raw.trim() : "";
  if (!trimmed) {
    return fallback;
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return fallback;
    }
    return parsed.origin;
  } catch {
    return fallback;
  }
}

export function resolveLandingUrls(env: LandingUrlEnv): LandingUrls {
  const appOrigin = normalizeBaseUrl(env.PUBLIC_APP_URL, DEFAULT_APP_URL);
  const platformOrigin = normalizeBaseUrl(env.PUBLIC_PLATFORM_URL, DEFAULT_PLATFORM_URL);
  return {
    appOrigin,
    platformOrigin,
    appLogin: `${appOrigin}/login`,
    appSignup: `${appOrigin}/signup`,
    platformLogin: platformOrigin,
  };
}

export function getLandingUrls(): LandingUrls {
  const metaEnv =
    typeof import.meta !== "undefined"
      ? (import.meta as ImportMeta & { env?: LandingUrlEnv }).env
      : undefined;
  const procEnv = typeof process !== "undefined" ? process.env : undefined;
  return resolveLandingUrls({
    PUBLIC_APP_URL: metaEnv?.PUBLIC_APP_URL ?? procEnv?.PUBLIC_APP_URL,
    PUBLIC_PLATFORM_URL: metaEnv?.PUBLIC_PLATFORM_URL ?? procEnv?.PUBLIC_PLATFORM_URL,
  });
}
