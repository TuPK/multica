/** The languages the app is translated into. Same set as the web app. */
export const SUPPORTED_LOCALES = [
  "en",
  "zh-Hans",
  "zh-Hant",
  "ko",
  "ja",
  "fr",
  "es",
  "ru",
  "vi",
  "pt-BR",
] as const;

export type Locale = (typeof SUPPORTED_LOCALES)[number];

/** Used when the system language is not one of the supported ones. Matches the web app. */
export const DEFAULT_LOCALE: Locale = "vi";

/** Maps the system language (for example "vi-VN" or "zh-TW") to a supported locale. */
export function pickLocale(systemLocale: string): Locale {
  const tag = systemLocale.trim().replace("_", "-");
  const lower = tag.toLowerCase();
  if (lower === "zh-tw" || lower === "zh-hk" || lower === "zh-mo" || lower.startsWith("zh-hant")) {
    return "zh-Hant";
  }
  if (lower.startsWith("zh")) return "zh-Hans";
  if (lower.startsWith("pt")) return "pt-BR";
  const language = lower.split("-")[0];
  const match = SUPPORTED_LOCALES.find((locale) => locale.toLowerCase() === language);
  return match ?? DEFAULT_LOCALE;
}

/** Replaces each {name} in `template` with its value. */
export function format(template: string, values: Record<string, string | number> = {}): string {
  return template.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? `{${key}}`));
}
