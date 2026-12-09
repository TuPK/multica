"use client";

import { useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Clock, HardDrive, Package } from "@delegora/ui/icons";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@delegora/ui/components/ui/tabs";
import { cn } from "@delegora/ui/lib/utils";
import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import {
  hubKeys,
  useHubItem,
  useHubItemMeta,
  type HubItem,
  type HubItemKind,
} from "@delegora/core/hub";
import { pluginPackagesOptions } from "@delegora/core/plugins";
import {
  memberListOptions,
  skillDetailOptions,
  skillVersionsOptions,
} from "@delegora/core/workspace/queries";
import { useT, useTimeAgo } from "../i18n";
import { CollectionPageState } from "../layout/collection-page";
import { ObjectPage } from "../layout/object-page";
import { PAGE_GUTTER } from "../layout/page-header";
import { SkillVersionsTab } from "../skills/components/skill-versions-tab";
import { useCanEditSkill } from "../skills/hooks/use-can-edit-skill";
import { HubActivityList } from "./hub-activity-list";
import { HubDownloadBundleButton } from "./hub-export-actions";
import { formatHubSize } from "./hub-files";
import { HubItemFiles } from "./hub-item-files";
import { PluginOverview, PluginUsage, PluginVersions, SkillOverview, SkillUsage } from "./hub-item-sections";
import {
  HUB_CONTAINER,
  HUB_TAB_TRIGGER_CLASS,
  HubCard,
  HubKindBadge,
  HubKindIconTile,
  HubSourceBadge,
  HubTabBody,
} from "./hub-layout";
import { HubItemSourceTab } from "./hub-source-tab";
import { HubUpdateBanner } from "./hub-update-banner";
import { useHubFiles } from "./use-hub-files";
import { AttestationStatusBadge } from "../durable/open/attestation-badge";

const HUB_ITEM_LAYOUT_ID = "delegora_hub_item_layout";
const TABS = ["files", "overview", "versions", "usage", "source", "activity"] as const;
type HubItemTab = (typeof TABS)[number];

export function isHubItemKind(value: string): value is HubItemKind {
  return value === "skill" || value === "plugin" || value === "agent";
}

/**
 * One Hub item: a skill or a published plugin. The header keeps its place while
 * the body loads, and each tab reads only what it shows.
 */
export function HubItemPage({ kind, refId }: { kind: string; refId: string }) {
  const { t } = useT("hub");
  const wsId = useWorkspaceId();
  const itemKind = isHubItemKind(kind) ? kind : null;
  const { item, isLoading, isError } = useHubItem(wsId, itemKind ?? "skill", refId);

  if (itemKind === null) {
    return (
      <HubItemFrame leaf={null}>
        <HubTabBody>
          <HubCard tone="dashed">
            <CollectionPageState icon={Package} title={t(($) => $.item.not_found)} />
          </HubCard>
        </HubTabBody>
      </HubItemFrame>
    );
  }
  if (isLoading) {
    return (
      <HubItemFrame leaf={<Skeleton className="h-4 w-40" />}>
        <div className="flex min-h-full flex-col bg-page-canvas" aria-busy="true">
          <div className="border-b border-surface-border bg-background">
            <div className={cn(PAGE_GUTTER, HUB_CONTAINER, "flex flex-col gap-4 py-5")}>
              <div className="flex items-start gap-3.5">
                <Skeleton className="size-12 shrink-0 rounded-xl" />
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                  <Skeleton className="h-6 w-56 max-w-full" />
                  <Skeleton className="h-4 w-80 max-w-full" />
                </div>
              </div>
              <div className="flex flex-wrap gap-2">
                <Skeleton className="h-5 w-16 rounded-md" />
                <Skeleton className="h-5 w-24 rounded-md" />
                <Skeleton className="h-5 w-28 rounded-md" />
              </div>
            </div>
          </div>
          <HubTabBody>
            <Skeleton className="h-64 w-full rounded-xl" />
          </HubTabBody>
        </div>
      </HubItemFrame>
    );
  }
  if (isError) {
    return (
      <HubItemFrame leaf={null}>
        <HubTabBody>
          <HubCard tone="dashed">
            <CollectionPageState icon={Package} tone="destructive" title={t(($) => $.item.load_error)} />
          </HubCard>
        </HubTabBody>
      </HubItemFrame>
    );
  }
  if (!item) {
    return (
      <HubItemFrame leaf={null}>
        <HubTabBody>
          <HubCard tone="dashed">
            <CollectionPageState icon={Package} title={t(($) => $.item.not_found)} />
          </HubCard>
        </HubTabBody>
      </HubItemFrame>
    );
  }
  return <HubItemView item={item} wsId={wsId} />;
}

function HubItemFrame({ leaf, children }: { leaf: ReactNode; children: ReactNode }) {
  const { t } = useT("hub");
  const paths = useWorkspacePaths();
  return (
    <ObjectPage
      type="skill"
      layoutId={HUB_ITEM_LAYOUT_ID}
      segments={[{ href: paths.hub(), label: t(($) => $.title) }]}
      leaf={leaf ?? <span className="truncate text-muted-foreground">{t(($) => $.title)}</span>}
    >
      {children}
    </ObjectPage>
  );
}

function HubItemView({ item, wsId }: { item: HubItem; wsId: string }) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const qc = useQueryClient();
  const paths = useWorkspacePaths();
  const userId = useAuthStore((s) => s.user?.id ?? null);
  const [tab, setTab] = useState<HubItemTab>("files");

  const kind = item.kind;
  const refId = item.refId;
  const isSkill = kind === "skill";
  const isPlugin = kind === "plugin";

  const skill = useQuery({ ...skillDetailOptions(wsId, refId), enabled: isSkill });
  const skillVersions = useQuery({ ...skillVersionsOptions(wsId, refId), enabled: isSkill });
  const members = useQuery(memberListOptions(wsId));
  // The plugin package list sits behind a feature flag; its failure must not hide the item's shell.
  const packages = useQuery({ ...pluginPackagesOptions(wsId), enabled: isPlugin, retry: false });

  const pkg = packages.data?.packages.find((candidate) => candidate.id === refId);
  const newest = pkg?.versions[0];
  const myRole = members.data?.find((member) => member.user_id === userId)?.role ?? null;
  const canEditSkill = useCanEditSkill(skill.data, wsId);
  // Publishing a plugin version is an admin decision: owners and admins only.
  const canEditPlugin = myRole === "admin" || myRole === "owner";
  const canEdit = isSkill ? canEditSkill : isPlugin ? canEditPlugin : false;
  const itemMeta = useHubItemMeta(wsId, kind, refId);
  const attestation = item.attestation ?? itemMeta.meta?.attestation;

  const files = useHubFiles({
    wsId,
    kind,
    refId,
    versionId: newest?.id,
    ready: isSkill || (isPlugin && newest !== undefined),
    canEdit,
  });

  const version = isSkill ? skillVersions.data?.[0]?.version : isPlugin ? newest?.version : item.version ?? undefined;
  const reservedPath = isSkill ? "SKILL.md" : "delegora.plugin.json";
  const publishedVersions = pkg?.versions.map((candidate) => candidate.version) ?? [];
  const description = item.description.trim();

  const header = (
    <div className="shrink-0 bg-background">
      <div className={cn(PAGE_GUTTER, HUB_CONTAINER, "flex flex-col gap-4 pt-5 pb-4")}>
        <div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 flex-1 items-start gap-3.5">
            <HubKindIconTile kind={kind} size="lg" className="mt-0.5" />
            <div className="flex min-w-0 flex-1 flex-col gap-1.5">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <h1 className="min-w-0 break-words text-title-lg font-semibold tracking-tight text-foreground">
                  {item.name}
                </h1>
                <HubKindBadge kind={kind} />
                {attestation ? (
                  <AttestationStatusBadge
                    status={attestation.verified ? "verified" : "unverified"}
                    issuer={attestation.issuer_host}
                  />
                ) : null}
              </div>
              {description ? (
                <p className="min-w-0 break-words text-body leading-relaxed text-muted-foreground">
                  {description}
                </p>
              ) : null}
            </div>
          </div>

          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <HubDownloadBundleButton wsId={wsId} kind={kind} refId={refId} />
          </div>
        </div>

        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 text-caption text-muted-foreground">
          {version ? (
            <span className="inline-flex items-center rounded-md border border-surface-border bg-muted/40 px-2 py-0.5 font-mono font-medium text-foreground">
              {t(($) => $.item.version, { version })}
            </span>
          ) : null}
          <HubSourceBadge source={item.source} sourceUrl={item.sourceUrl} />
          {files.totalBytes !== null ? (
            <span className="inline-flex items-center gap-1.5 tabular-nums">
              <HardDrive className="size-3.5 shrink-0 text-faint-foreground" aria-hidden="true" />
              <span>{formatHubSize(files.totalBytes)}</span>
            </span>
          ) : null}
          {newest ? (
            <span className="inline-flex min-w-0 items-center gap-1.5">
              <span>{t(($) => $.item.checksum)}</span>
              <code
                className="rounded-sm border border-surface-border bg-muted/40 px-1.5 py-0.5 font-mono text-foreground"
                title={newest.digest}
              >
                {newest.digest.slice(0, 12)}
              </code>
            </span>
          ) : null}
          <span className="inline-flex items-center gap-1.5 tabular-nums">
            <Clock className="size-3.5 shrink-0 text-faint-foreground" aria-hidden="true" />
            <span>{t(($) => $.item.updated, { time: timeAgo(item.updatedAt) })}</span>
          </span>
        </div>

        <div className="empty:hidden">
          <HubUpdateBanner
            wsId={wsId}
            kind={kind}
            refId={refId}
            name={item.name}
            meta={itemMeta.meta}
            canEdit={canEdit}
          />
        </div>
      </div>
    </div>
  );

  const body = (
    <Tabs
      value={tab}
      onValueChange={(next) => setTab(next as HubItemTab)}
      className="flex min-h-0 flex-1 flex-col gap-0"
    >
      <div className="shrink-0 border-b border-surface-border bg-background">
        <div className={cn(PAGE_GUTTER, HUB_CONTAINER, "overflow-x-auto scrollbar-slim")}>
          <TabsList
            variant="line"
            className="group-data-horizontal/tabs:h-10 w-max min-w-full justify-start gap-1 rounded-none p-0"
          >
            <TabsTrigger value="files" className={HUB_TAB_TRIGGER_CLASS}>
              <span>{t(($) => $.tabs.files)}</span>
              {files.isDirty ? (
                <span
                  className="inline-block size-1.5 shrink-0 rounded-full bg-brand"
                  aria-hidden="true"
                />
              ) : null}
            </TabsTrigger>
            <TabsTrigger value="overview" className={HUB_TAB_TRIGGER_CLASS}>
              {t(($) => $.tabs.overview)}
            </TabsTrigger>
            <TabsTrigger value="versions" className={HUB_TAB_TRIGGER_CLASS}>
              {t(($) => $.tabs.versions)}
            </TabsTrigger>
            <TabsTrigger value="usage" className={HUB_TAB_TRIGGER_CLASS}>
              {t(($) => $.tabs.usage)}
            </TabsTrigger>
            <TabsTrigger value="source" className={HUB_TAB_TRIGGER_CLASS}>
              {t(($) => $.source_tab.title)}
            </TabsTrigger>
            <TabsTrigger value="activity" className={HUB_TAB_TRIGGER_CLASS}>
              {t(($) => $.activity.tab)}
            </TabsTrigger>
          </TabsList>
        </div>
      </div>

      <TabsContent value="files" className="flex min-h-full flex-col md:h-full md:min-h-0">
        <div
          className={cn(
            PAGE_GUTTER,
            HUB_CONTAINER,
            "flex min-h-full flex-1 flex-col py-5 pb-[calc(2rem+var(--chat-launcher-clearance))] md:h-full md:min-h-0",
          )}
        >
          <HubCard className="flex min-h-[32rem] flex-1 flex-col overflow-hidden md:h-full md:min-h-0">
            <HubItemFiles
              kind={kind}
              canEdit={canEdit}
              files={files}
              reservedPath={reservedPath}
              currentVersion={newest?.version ?? null}
              publishedVersions={publishedVersions}
            />
          </HubCard>
        </div>
      </TabsContent>

      <TabsContent value="overview">
        <HubTabBody>
          {isSkill ? (
            <SkillOverview wsId={wsId} refId={refId} draftContent={files.draftFor("SKILL.md")?.content} />
          ) : pkg && newest ? (
            <PluginOverview wsId={wsId} refId={refId} pkg={pkg} versionId={newest.id} paths={files.paths} />
          ) : (
            <Skeleton className="h-32 w-full rounded-xl" />
          )}
        </HubTabBody>
      </TabsContent>

      <TabsContent value="versions">
        <HubTabBody>
          {isSkill ? (
            skill.data ? (
              <SkillVersionsTab
                skill={skill.data}
                wsId={wsId}
                canEdit={canEdit}
                hasUnsavedChanges={files.isDirty}
                members={members.data ?? []}
                onRestored={() => {
                  // A restore rewrites the files, so the Files tab must read them again.
                  void qc.invalidateQueries({ queryKey: hubKeys.files(wsId, kind, refId) });
                }}
              />
            ) : (
              <Skeleton className="h-32 w-full rounded-xl" />
            )
          ) : pkg ? (
            <PluginVersions wsId={wsId} pkg={pkg} />
          ) : (
            <Skeleton className="h-32 w-full rounded-xl" />
          )}
        </HubTabBody>
      </TabsContent>

      <TabsContent value="source">
        <HubTabBody>
          <HubItemSourceTab
            wsId={wsId}
            item={item}
            meta={itemMeta.meta}
            metaLoading={itemMeta.isLoading}
            canEdit={canEdit}
          />
        </HubTabBody>
      </TabsContent>

      <TabsContent value="activity">
        <HubTabBody>
          <HubActivityList wsId={wsId} filter={{ kind, refId }} />
        </HubTabBody>
      </TabsContent>

      <TabsContent value="usage">
        <HubTabBody>
          {isSkill ? (
            <SkillUsage wsId={wsId} refId={refId} />
          ) : pkg ? (
            <PluginUsage wsId={wsId} pluginKey={pkg.plugin_key} />
          ) : (
            <Skeleton className="h-32 w-full rounded-xl" />
          )}
        </HubTabBody>
      </TabsContent>
    </Tabs>
  );

  return (
    <ObjectPage
      type="skill"
      layoutId={HUB_ITEM_LAYOUT_ID}
      segments={[{ href: paths.hub(), label: t(($) => $.title) }]}
      leaf={<span className="min-w-0 truncate text-foreground">{item.name}</span>}
    >
      <div className="flex min-h-full flex-col bg-page-canvas md:h-full">
        {header}
        {body}
      </div>
    </ObjectPage>
  );
}
