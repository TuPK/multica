export type SupportedLocale =
  | "en"
  | "zh-Hans"
  | "zh-Hant"
  | "ko"
  | "ja"
  | "fr"
  | "es"
  | "ru"
  | "pt-BR"
  | "vi";

export const SUPPORTED_LOCALES: SupportedLocale[] = [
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
];
export const DEFAULT_LOCALE: SupportedLocale = "vi";

export type LocaleResources = Record<string, Record<string, unknown>>;

export interface LocaleAdapter {
  getUserChoice(): string | null;
  getSystemPreferences(): string[];
  persist(locale: SupportedLocale): void;
}
