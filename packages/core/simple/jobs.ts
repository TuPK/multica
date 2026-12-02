import { CATALOG_JOBS, type CatalogJob } from "../catalog/generated/jobs";
import { matchLocale } from "../i18n/pick-locale";
import { DEFAULT_LOCALE } from "../i18n/types";
import type { PilotProfession } from "./ui-mode";

export interface JobIssueContent {
  title: string;
  description: string;
}

/** Returns the job cards for a pilot profession, sorted by display order. */
export function jobsFor(profession: PilotProfession): CatalogJob[] {
  return CATALOG_JOBS.filter((job) => job.profession === profession).sort(
    (a, b) => a.order - b.order,
  );
}

function resolveJobLocaleText(job: CatalogJob, locale: string) {
  if (Object.hasOwn(job.text, locale)) return job.text[locale]!;
  const matched = matchLocale([locale]);
  if (Object.hasOwn(job.text, matched)) return job.text[matched]!;
  return job.text[DEFAULT_LOCALE] ?? job.text.en ?? Object.values(job.text)[0];
}

/**
 * Builds the issue title and description from a job card's localized templates.
 * Trims filled values, falls back to the locale's default for empty
 * `assumption` fields, and lists every valued `assumption` field under
 * "Giả định".
 */
export function buildJobIssue(
  job: CatalogJob,
  locale: string,
  values: Record<string, string>,
): JobIssueContent {
  const localeText = resolveJobLocaleText(job, locale);
  const resolved = new Map<string, string>();
  const assumptions: string[] = [];

  for (const field of job.fields) {
    const raw = Object.hasOwn(values, field.key) ? values[field.key] : "";
    const trimmed = typeof raw === "string" ? raw.trim() : "";
    const fieldText = localeText?.fields[field.key];
    const value =
      trimmed !== ""
        ? trimmed
        : field.assumption
          ? (fieldText?.default?.trim() ?? "")
          : "";
    resolved.set(field.key, value);

    if (field.assumption && value !== "") {
      const label = fieldText?.label ?? field.key;
      assumptions.push(`- ${label}: ${value}`);
    }
  }

  const fill = (template: string) =>
    template.replace(
      /\{\{([^}]+)\}\}/g,
      (_match, key: string) => resolved.get(key.trim()) ?? "",
    );

  const title = fill(localeText?.issueTitle ?? "");
  const baseBody = fill(localeText?.issueBody ?? "");
  const description =
    assumptions.length > 0
      ? `${baseBody}\n\n## Giả định\n${assumptions.join("\n")}`
      : baseBody;

  return { title, description };
}
