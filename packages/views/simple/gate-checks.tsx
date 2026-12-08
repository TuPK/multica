import { useQuery } from "@tanstack/react-query";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@delegora/ui/components/ui/card";
import { issueFlowOptions } from "@delegora/core/issue-workflows";
import { childIssuesOptions } from "@delegora/core/issues/queries";
import { summarizeGates, type GateCheckState } from "@delegora/core/simple";
import { issueHandoverOptions } from "@delegora/core/packs/fork";
import { useT } from "../i18n";
import { HandoverLink } from "../packs/handover-panel";

const CHECK_BADGE_VARIANT: Record<
  GateCheckState,
  "secondary" | "outline" | "default"
> = {
  passed: "secondary",
  reworking: "outline",
  missing_info: "default",
  checking: "outline",
  finished: "secondary",
};

export interface GateChecksProps {
  wsId: string;
  issueId: string;
}

/**
 * The checks a simple task has been through, under its result. Renders
 * nothing unless the task is managed by a flow with checks and both reads
 * have answered, so a task without checks shows no empty card.
 */
export function GateChecks({ wsId, issueId }: GateChecksProps) {
  const { t } = useT("simple");
  const flowQuery = useQuery({
    ...issueFlowOptions(wsId, issueId),
    enabled: Boolean(issueId),
  });
  const childrenQuery = useQuery({
    ...childIssuesOptions(wsId, issueId),
    enabled: Boolean(issueId),
  });
  const handoverQuery = useQuery({
    ...issueHandoverOptions(wsId, issueId),
    enabled: Boolean(issueId),
  });

  const flow = flowQuery.data;
  const children = childrenQuery.data;
  if (!flow?.managed || !children) return null;

  const titles = Object.fromEntries(children.map((child) => [child.id, child.title]));
  const summary = summarizeGates(flow.tasks, titles);
  if (summary.total === 0) return null;

  const stateLabel: Record<GateCheckState, string> = {
    passed: t(($) => $.task_detail.check_state_passed),
    reworking: t(($) => $.task_detail.check_state_reworking),
    missing_info: t(($) => $.task_detail.check_state_missing_info),
    checking: t(($) => $.task_detail.check_state_checking),
    finished: t(($) => $.task_detail.check_state_finished),
  };

  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>
          {t(($) => $.task_detail.checks_heading, {
            passed: summary.passed,
            total: summary.total,
          })}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <ul className="flex flex-col gap-2">
          {summary.checks.map((check) => (
            <li
              key={check.issueId}
              className="flex items-center justify-between gap-3 text-body"
            >
              <span className="min-w-0 truncate text-foreground">{check.title}</span>
              <Badge variant={CHECK_BADGE_VARIANT[check.state]} className="shrink-0">
                {stateLabel[check.state]}
              </Badge>
            </li>
          ))}
        </ul>
        {handoverQuery.data && (
          <div className="pt-3">
            <HandoverLink
              sheet={handoverQuery.data}
              issueId={issueId}
              label={t(($) => $.task_detail.handover_link)}
            />
          </div>
        )}
      </CardContent>
    </Card>
  );
}
