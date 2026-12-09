"use client";

import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Bot, Clock, File, FileCode, FileText, HardDrive, History, Package } from "@delegora/ui/icons";
import { ActorAvatar } from "@delegora/ui/components/common/actor-avatar";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import {
  hubFileContentOptions,
  PLUGIN_MANIFEST_FILENAME,
  SKILL_CONTENT_PATH,
} from "@delegora/core/hub";
import { parseFrontmatter } from "@delegora/core/skills/frontmatter";
import { pluginInstallationsOptions } from "@delegora/core/plugins";
import { agentListOptions, selectSkillAssignments } from "@delegora/core/workspace/queries";
import { resolvePublicFileUrl } from "@delegora/core/workspace/avatar-url";
import type { PluginPackage } from "@delegora/core/types";
import { CollectionPageState } from "../layout/collection-page";
import { RichContent } from "../rich-content";
import { useT, useTimeAgo } from "../i18n";
import { formatHubSize, prettyJson } from "./hub-files";
import { HubCard, HubSection, HubStatusPill } from "./hub-layout";

const PLUGIN_README_PATH = "README.md";

function formatDigest(digest: string): string {
  return digest.slice(0, 12);
}

/** SKILL.md as it reads, with the draft text when the Files tab has unsaved edits. */
export function SkillOverview({
  wsId,
  refId,
  draftContent,
}: {
  wsId: string;
  refId: string;
  /** Unsaved SKILL.md text from the Files tab, shown in place of the saved text. */
  draftContent: string | undefined;
}) {
  const { t } = useT("hub");
  const file = useQuery({
    ...hubFileContentOptions(wsId, "skill", refId, SKILL_CONTENT_PATH),
    enabled: wsId.length > 0 && refId.length > 0,
  });
  const text = draftContent ?? file.data?.content ?? "";

  if (file.isLoading && draftContent === undefined) {
    return (
      <HubCard className="p-5 sm:p-6">
        <div className="flex flex-col gap-2.5" aria-busy="true">
          <Skeleton className="h-5 w-1/3" />
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      </HubCard>
    );
  }
  const body = parseFrontmatter(text).body;
  if (body.trim() === "") {
    return (
      <HubCard tone="dashed">
        <CollectionPageState size="compact" icon={File} title={t(($) => $.overview.no_content)} />
      </HubCard>
    );
  }
  return (
    <HubCard className="p-5 sm:p-6">
      <div className="max-w-[72ch]">
        <RichContent content={body} density="document" phase="settled" />
      </div>
    </HubCard>
  );
}

function PluginTextFile({
  wsId,
  refId,
  versionId,
  path,
  asManifest,
}: {
  wsId: string;
  refId: string;
  versionId: string;
  path: string;
  asManifest: boolean;
}) {
  const file = useQuery({
    ...hubFileContentOptions(wsId, "plugin", refId, path, versionId),
    enabled: wsId.length > 0 && refId.length > 0 && versionId.length > 0,
  });
  if (file.isLoading) {
    return (
      <div className="p-5" aria-busy="true">
        <Skeleton className="h-20 w-full rounded-lg" />
      </div>
    );
  }
  const text = file.data?.content;
  if (text === undefined || text === null) return null;
  if (asManifest) {
    return (
      <pre className="overflow-x-auto whitespace-pre p-5 font-mono text-caption leading-relaxed text-foreground">
        {prettyJson(text) ?? text}
      </pre>
    );
  }
  return (
    <div className="max-w-[72ch] p-5 sm:p-6">
      <RichContent content={text} density="document" phase="settled" />
    </div>
  );
}

/** Plugin summary from the published package, then its manifest and README when the version has them. */
export function PluginOverview({
  wsId,
  refId,
  pkg,
  versionId,
  paths,
}: {
  wsId: string;
  refId: string;
  pkg: PluginPackage;
  versionId: string;
  paths: readonly string[];
}) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const latest = pkg.versions[0];
  const hasManifest = paths.includes(PLUGIN_MANIFEST_FILENAME);
  const hasReadme = paths.includes(PLUGIN_README_PATH);

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <HubCard className="p-5">
        <dl className="grid grid-cols-1 gap-y-3 text-label sm:grid-cols-[12rem_minmax(0,1fr)] sm:gap-x-6 sm:gap-y-2.5">
          <dt className="text-muted-foreground">{t(($) => $.overview.plugin_key)}</dt>
          <dd className="min-w-0 break-all font-mono text-caption text-foreground">{pkg.plugin_key}</dd>
          <dt className="text-muted-foreground">{t(($) => $.overview.latest)}</dt>
          <dd className="font-mono text-caption font-medium text-foreground">{latest?.version ?? "—"}</dd>
          {latest ? (
            <>
              <dt className="text-muted-foreground">{t(($) => $.overview.published)}</dt>
              <dd className="tabular-nums text-foreground">{timeAgo(latest.published_at)}</dd>
              <dt className="text-muted-foreground">{t(($) => $.item.checksum)}</dt>
              <dd className="min-w-0">
                <code
                  className="rounded-sm border border-surface-border bg-muted/40 px-1.5 py-0.5 font-mono text-caption text-foreground"
                  title={latest.digest}
                >
                  {formatDigest(latest.digest)}
                </code>
              </dd>
            </>
          ) : null}
          <dt className="text-muted-foreground">{t(($) => $.overview.versions)}</dt>
          <dd className="font-medium tabular-nums text-foreground">{pkg.versions.length}</dd>
        </dl>
      </HubCard>

      {hasManifest ? (
        <HubSection icon={FileCode} title={t(($) => $.overview.manifest)}>
          <HubCard className="overflow-hidden bg-muted/20">
            <PluginTextFile
              wsId={wsId}
              refId={refId}
              versionId={versionId}
              path={PLUGIN_MANIFEST_FILENAME}
              asManifest
            />
          </HubCard>
        </HubSection>
      ) : null}

      {hasReadme ? (
        <HubSection icon={FileText} title={t(($) => $.overview.readme)}>
          <HubCard className="overflow-hidden">
            <PluginTextFile
              wsId={wsId}
              refId={refId}
              versionId={versionId}
              path={PLUGIN_README_PATH}
              asManifest={false}
            />
          </HubCard>
        </HubSection>
      ) : (
        <HubCard tone="dashed">
          <CollectionPageState size="compact" icon={File} title={t(($) => $.overview.no_readme)} />
        </HubCard>
      )}
    </div>
  );
}

/** Published versions of a plugin, newest first. Versions never change once published. */
export function PluginVersions({ wsId, pkg }: { wsId: string; pkg: PluginPackage }) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const installs = useQuery(pluginInstallationsOptions(wsId));
  const installedVersionIds = new Set(
    (installs.data?.plugins ?? [])
      .filter((install) => install.plugin_key === pkg.plugin_key)
      .map((install) => install.package_version_id),
  );
  return (
    <HubSection icon={History} title={t(($) => $.tabs.versions)} count={pkg.versions.length}>
      {pkg.versions.length === 0 ? (
        <HubCard tone="dashed">
          <CollectionPageState size="compact" icon={History} title={t(($) => $.versions.none)} />
        </HubCard>
      ) : (
        <HubCard className="overflow-hidden">
          <div className="divide-y divide-surface-border">
            {pkg.versions.map((version) => (
              <div
                key={version.id}
                className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3.5 text-caption transition-colors motion-reduce:transition-none hover:bg-surface-hover/40"
              >
                <div className="flex min-w-0 flex-wrap items-center gap-2.5">
                  <span className="inline-flex items-center rounded-md border border-surface-border bg-muted/40 px-2 py-0.5 font-mono text-label font-semibold text-foreground">
                    {version.version}
                  </span>
                  {installedVersionIds.has(version.id) ? (
                    <HubStatusPill tone="success" dot>
                      {t(($) => $.versions.installed)}
                    </HubStatusPill>
                  ) : null}
                  <span className="inline-flex items-center gap-1 text-muted-foreground">
                    <Clock className="size-3.5 shrink-0 text-faint-foreground" aria-hidden="true" />
                    <span>{t(($) => $.versions.published, { time: timeAgo(version.published_at) })}</span>
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-3 text-muted-foreground">
                  <span className="inline-flex items-center gap-1 tabular-nums">
                    <HardDrive className="size-3.5 shrink-0 text-faint-foreground" aria-hidden="true" />
                    <span>{formatHubSize(version.size_bytes)}</span>
                  </span>
                  <code
                    className="rounded-sm border border-surface-border bg-muted/40 px-1.5 py-0.5 font-mono text-foreground"
                    title={version.digest}
                  >
                    {formatDigest(version.digest)}
                  </code>
                </div>
              </div>
            ))}
          </div>
        </HubCard>
      )}
    </HubSection>
  );
}

/** Agents that have this skill assigned. Read from the agent list, which already carries each agent's skills. */
export function SkillUsage({ wsId, refId }: { wsId: string; refId: string }) {
  const { t } = useT("hub");
  const agents = useQuery(agentListOptions(wsId));
  const assigned = useMemo(
    () => selectSkillAssignments(agents.data).get(refId) ?? [],
    [agents.data, refId],
  );
  return (
    <HubSection icon={Bot} title={t(($) => $.usage.agents_title)} count={assigned.length}>
      {assigned.length === 0 ? (
        <HubCard tone="dashed">
          <CollectionPageState size="compact" icon={Bot} title={t(($) => $.usage.agents_empty)} />
        </HubCard>
      ) : (
        <HubCard className="overflow-hidden">
          <div className="divide-y divide-surface-border">
            {assigned.map((agent) => (
              <div
                key={agent.id}
                className="flex min-w-0 items-start gap-3 px-4 py-3.5 transition-colors motion-reduce:transition-none hover:bg-surface-hover/40"
              >
                <ActorAvatar
                  name={agent.name}
                  initials={agent.name.slice(0, 2).toUpperCase()}
                  avatarUrl={resolvePublicFileUrl(agent.avatar_url)}
                  isAgent
                  size="md"
                />
                <div className="min-w-0 flex-1">
                  <div className="break-words text-body font-medium text-foreground">{agent.name}</div>
                  {agent.description ? (
                    <p className="mt-0.5 break-words text-label leading-relaxed text-muted-foreground">
                      {agent.description}
                    </p>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        </HubCard>
      )}
    </HubSection>
  );
}

/** Where a plugin is installed in this workspace. Installation state only; plugins have no per-agent usage. */
export function PluginUsage({ wsId, pluginKey }: { wsId: string; pluginKey: string }) {
  const { t } = useT("hub");
  const installs = useQuery(pluginInstallationsOptions(wsId));
  const rows = (installs.data?.plugins ?? []).filter((install) => install.plugin_key === pluginKey);
  return (
    <HubSection icon={Package} title={t(($) => $.usage.installs_title)} count={rows.length}>
      {rows.length === 0 ? (
        <HubCard tone="dashed">
          <CollectionPageState size="compact" icon={Package} title={t(($) => $.usage.installs_empty)} />
        </HubCard>
      ) : (
        <HubCard className="overflow-hidden">
          <div className="divide-y divide-surface-border">
            {rows.map((install) => (
              <div
                key={install.id}
                className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3.5 text-caption transition-colors motion-reduce:transition-none hover:bg-surface-hover/40"
              >
                <span className="min-w-0 flex-1 break-words text-body font-medium text-foreground">
                  {install.name}
                </span>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="rounded-md border border-surface-border bg-muted/40 px-2 py-0.5 font-mono text-caption text-muted-foreground">
                    {t(($) => $.usage.install_version, { version: install.version })}
                  </span>
                  <HubStatusPill tone={install.enabled ? "success" : "neutral"} dot>
                    {install.enabled ? t(($) => $.usage.enabled) : t(($) => $.usage.disabled)}
                  </HubStatusPill>
                </div>
              </div>
            ))}
          </div>
        </HubCard>
      )}
    </HubSection>
  );
}
