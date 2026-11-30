import {
  DEFAULT_LOCALE,
  matchLocale,
  SUPPORTED_LOCALES,
  type SupportedLocale,
} from "@delegora/core/i18n";

export const DELEGORA_LOCALE_HEADER = "x-delegora-locale";

export function isSupportedLocale(
  value: string | null,
): value is SupportedLocale {
  return (
    value !== null &&
    (SUPPORTED_LOCALES as readonly string[]).includes(value)
  );
}

export function resolveLocaleFromSignals({
  cookieLocale,
}: {
  cookieLocale?: string | null;
  acceptLanguage?: string | null;
}): SupportedLocale {
  if (cookieLocale) return matchLocale([cookieLocale]);
  return DEFAULT_LOCALE;
}
