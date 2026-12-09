"use client";

import { useMemo } from "react";
import { AlertTriangle, File } from "@delegora/ui/icons";
import { Button } from "@delegora/ui/components/ui/button";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { parseFrontmatter } from "@delegora/core/skills/frontmatter";
import { cn } from "@delegora/ui/lib/utils";
import { RichContent } from "../rich-content";
import { useT } from "../i18n";
import { previewKind, prettyJson } from "./hub-files";

/** Preview renders the file; Source (or Edit, when writable) shows its text. */
export type HubViewMode = "preview" | "source";

/** Preview/Source toggle for files with a rendered form (markdown, JSON, SVG). */
export function HubViewModeToggle({
  mode,
  editable,
  onChange,
}: {
  mode: HubViewMode;
  editable: boolean;
  onChange: (mode: HubViewMode) => void;
}) {
  const { t } = useT("hub");
  return (
    <div
      role="group"
      aria-label={t(($) => $.files.mode.aria)}
      className="flex items-center gap-0.5 rounded-md border border-surface-border bg-muted/60 p-0.5"
    >
      {(["preview", "source"] as const).map((value) => (
        <button
          key={value}
          type="button"
          aria-pressed={mode === value}
          onClick={() => onChange(value)}
          className={cn(
            "h-6 rounded-xs px-2.5 text-caption font-medium outline-none transition-colors motion-reduce:transition-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring",
            mode === value
              ? "bg-surface font-medium text-foreground shadow-xs hover:bg-surface"
              : "text-muted-foreground hover:text-foreground",
          )}
        >
          {value === "preview"
            ? t(($) => $.files.mode.preview)
            : editable
              ? t(($) => $.files.mode.edit)
              : t(($) => $.files.mode.source)}
        </button>
      ))}
    </div>
  );
}

function Notice({ children }: { children: React.ReactNode }) {
  return (
    <div
      role="status"
      className="mx-4 mt-4 flex items-start gap-2.5 rounded-xl border border-warning/40 bg-warning/15 px-3.5 py-2.5 text-caption text-foreground"
    >
      <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true" />
      <span className="min-w-0 flex-1 break-words leading-relaxed">{children}</span>
    </div>
  );
}

/**
 * The selected file's body. Text is editable when `editable` is set; binary and
 * oversized files show a notice instead. The caller owns the mode so switching
 * files keeps the user's view.
 */
export function HubFileViewer({
  path,
  content,
  isBinary,
  isLoading,
  isError,
  mode,
  editable,
  onChange,
  onRetry,
}: {
  path: string;
  /** Text to show. Null when the file is binary or too large to load. */
  content: string | null;
  isBinary: boolean;
  isLoading: boolean;
  isError: boolean;
  mode: HubViewMode;
  editable: boolean;
  onChange: (value: string) => void;
  onRetry: () => void;
}) {
  const { t } = useT("hub");
  const kind = previewKind(path, isBinary);

  const pretty = useMemo(
    () => (kind === "json" && content !== null ? prettyJson(content) : null),
    [kind, content],
  );
  const { body, frontmatter } = useMemo(() => {
    if (kind !== "markdown" || content === null) return { body: "", frontmatter: null };
    const parsed = parseFrontmatter(content);
    return { body: parsed.body, frontmatter: parsed.frontmatter };
  }, [kind, content]);

  if (isLoading) {
    return (
      <div className="flex flex-col gap-2 p-6" aria-busy="true">
        <Skeleton className="h-4 w-2/3" />
        <Skeleton className="h-4 w-1/2" />
        <Skeleton className="h-4 w-3/5" />
      </div>
    );
  }

  if (isError) {
    return (
      <div className="flex flex-col items-start gap-3 p-6 text-caption">
        <p className="text-destructive">{t(($) => $.files.load_error)}</p>
        <Button type="button" variant="outline" size="sm" onClick={onRetry}>
          {t(($) => $.retry)}
        </Button>
      </div>
    );
  }

  if (isBinary || kind === "binary") {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 p-6 text-center text-muted-foreground">
        <File className="size-5 text-faint-foreground" aria-hidden="true" />
        <p className="max-w-sm text-caption">{t(($) => $.files.binary)}</p>
      </div>
    );
  }

  if (content === null) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 p-6 text-center text-muted-foreground">
        <File className="size-5 text-faint-foreground" aria-hidden="true" />
        <p className="max-w-sm text-caption">{t(($) => $.files.unavailable)}</p>
      </div>
    );
  }

  if (mode === "preview" && kind === "markdown") {
    return (
      <div
        role="region"
        tabIndex={0}
        aria-label={t(($) => $.files.editor_label, { path })}
        className="h-full overflow-y-auto focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
      >
        <div className="mx-auto max-w-[68ch] px-6 pb-12 pt-7 sm:px-8">
          {frontmatter && Object.keys(frontmatter).length > 0 && (
            <div className="mb-6 rounded-xl border border-surface-border bg-muted/30 p-3.5 text-caption">
              <div className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 font-mono">
                {Object.entries(frontmatter).map(([k, v]) => (
                  <div key={k} className="contents">
                    <span className="select-none text-muted-foreground">{k}:</span>
                    <span className="break-all text-foreground">{v}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
          <RichContent content={body} density="document" phase="settled" />
        </div>
      </div>
    );
  }

  if (mode === "preview" && kind === "svg") {
    return (
      <div
        role="region"
        tabIndex={0}
        aria-label={t(($) => $.files.editor_label, { path })}
        className="flex h-full items-center justify-center overflow-auto p-6 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
      >
        {/* An SVG loaded through <img> runs no scripts, so the text is safe to show here. */}
        <img
          src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(content)}`}
          alt={path}
          className="max-h-full max-w-full"
        />
      </div>
    );
  }

  if (mode === "preview" && kind === "json" && pretty !== null) {
    return (
      <pre
        role="region"
        tabIndex={0}
        aria-label={t(($) => $.files.editor_label, { path })}
        className="h-full overflow-auto whitespace-pre px-6 pb-12 pt-5 font-mono text-caption leading-relaxed focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring sm:px-8"
      >
        {pretty}
      </pre>
    );
  }

  return (
    <>
      {mode === "preview" && kind === "json" && (
        <Notice>{t(($) => $.files.invalid_json)}</Notice>
      )}
      <Textarea
        value={content}
        readOnly={!editable}
        onChange={(event) => onChange(event.target.value)}
        aria-label={t(($) => $.files.editor_label, { path })}
        spellCheck={false}
        className="h-full min-h-full resize-none rounded-none border-0 px-6 pb-12 pt-5 font-mono text-body leading-relaxed read-only:cursor-default focus-visible:ring-inset sm:px-8"
      />
    </>
  );
}
