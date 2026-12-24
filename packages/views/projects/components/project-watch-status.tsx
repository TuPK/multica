"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { api } from "@delegora/core/api";
import { useWorkspaceId } from "@delegora/core/hooks";
import { issueRouteRef, useWorkspacePaths } from "@delegora/core/paths";
import { projectKeys, projectWatchOptions } from "@delegora/core/projects/queries";
import type { ProjectWatch, ProjectWatchFinding } from "@delegora/core/projects/watch";
import { Button } from "@delegora/ui/components/ui/button";
import { useT, useTimeAgo } from "../../i18n";
import { ObjectSection } from "../../layout/object-page";
import { AppLink } from "../../navigation";

/** What keeps the project's open work from moving: one line, and the list of issues behind it. */
export function ProjectWatchStatus({ projectId }: { projectId: string }) {
  const { t } = useT("projects");
  const { data: watch } = useQuery(projectWatchOptions(useWorkspaceId(), projectId));

  if (!watch?.enabled) return null;
  const { findings } = watch;
  const stopped = watch.monitoring_stopped ? <p className="text-body text-warning">{t(($) => $.watch.stopped)}</p> : null;
  if (findings.length === 0) {
    if (stopped) return stopped;
    if (watch.state === "held" || watch.state === "finished") return null;
    return <p className="text-body text-muted-foreground">{t(($) => $.watch[lineOf(watch)])}</p>;
  }
  return (
    <div className="space-y-2">
      {stopped}
      <ObjectSection collapsible title={t(($) => $.watch[lineOf(watch)])} count={findings.length}>
        <ul className="divide-y rounded-lg border">
          {findings.map((finding) => (
            <WatchRow key={finding.id} projectId={projectId} finding={finding} />
          ))}
        </ul>
      </ObjectSection>
    </div>
  );
}

function lineOf({ state, findings }: ProjectWatch): "healthy" | "waiting_person" | "stalled" | "warnings" {
  if (state === "stalled" || findings.some((f) => f.group === "stalled")) return "stalled";
  if (findings.length === 0) return state === "waiting_person" ? state : "healthy";
  return findings.some((f) => f.group === "person") ? "waiting_person" : "warnings";
}

function WatchRow({ projectId, finding }: { projectId: string; finding: ProjectWatchFinding }) {
  const { t } = useT("projects");
  const timeAgo = useTimeAgo();
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const queryClient = useQueryClient();
  const rerun = useMutation({
    mutationFn: () => api.rerunIssue(finding.issue_id),
    onError: (error) => toast.error(error instanceof Error ? error.message : t(($) => $.watch.retry_failed)),
    onSettled: () => queryClient.invalidateQueries({ queryKey: projectKeys.watch(wsId, projectId) }),
  });
  const action =
    finding.kind === "long_deferral"
      ? t(($) => $.watch.run_now)
      : finding.kind.startsWith("run_failed")
        ? t(($) => $.watch.retry)
        : null;
  const facts = [
    t(($) => $.watch.kinds[finding.kind as "unknown"], { defaultValue: t(($) => $.watch.kinds.unknown) }),
    timeAgo(finding.since),
    finding.behind > 0 ? t(($) => $.watch.behind, { count: finding.behind }) : null,
    t(($) => $.watch[`next_${finding.next_step}`]),
  ].filter(Boolean);

  return (
    <li className="flex items-center gap-3 px-3 py-2">
      <div className="min-w-0 flex-1">
        <AppLink
          href={paths.issueDetail(issueRouteRef({ id: finding.issue_id, identifier: finding.identifier }))}
          className="flex min-w-0 gap-2 text-body hover:underline"
        >
          <span className="shrink-0 text-muted-foreground">{finding.identifier}</span>
          <span className="truncate">{finding.title}</span>
        </AppLink>
        <p className="text-caption text-muted-foreground">{facts.join(" · ")}</p>
      </div>
      {action ? (
        <Button variant="outline" size="sm" disabled={rerun.isPending} onClick={() => rerun.mutate()}>
          {action}
        </Button>
      ) : null}
    </li>
  );
}
