"use client";

import { useQuery } from "@tanstack/react-query";
import { useWorkspacePaths } from "@delegora/core/paths";
import type { IssueRouteRef } from "@delegora/core/paths";
import { issueHandoverOptions, type Handover, type HandoverRule } from "@delegora/core/packs/fork";
import { AppLink } from "../navigation";
import { useT } from "../i18n";

export interface HandoverPanelProps {
  wsId: string;
  issueId: string;
}

/**
 * The handover sheet of a request, shown with the request. Renders nothing when the request has no sheet, so a request
 * without a flow or a sign-off shows no empty card.
 */
export function HandoverPanel({ wsId, issueId }: HandoverPanelProps) {
  const { t } = useT("issues");
  const { data: sheet } = useQuery(issueHandoverOptions(wsId, issueId));
  if (!sheet) return null;
  return (
    <section aria-labelledby="handover-heading" className="flex flex-col gap-3 rounded-lg border p-4">
      <div className="flex items-center justify-between gap-3">
        <h3 id="handover-heading" className="text-sm font-medium text-foreground">
          {t(($) => $.handover.title)}
        </h3>
        <HandoverLink sheet={sheet} issueId={issueId} label={t(($) => $.handover.open_full)} />
      </div>
      <HandoverBody sheet={sheet} />
    </section>
  );
}

/** The link that opens the printable sheet. It is built from the workspace route, so it needs a workspace slug. */
export function HandoverLink({ sheet, issueId, label }: { sheet: Handover; issueId: string; label: string }) {
  const wsPaths = useWorkspacePaths();
  const ref = (sheet.work.identifier || issueId) as IssueRouteRef;
  return (
    <AppLink href={`${wsPaths.issueDetail(ref)}/handover`} className="text-sm text-muted-foreground hover:text-foreground">
      {label}
    </AppLink>
  );
}

/** The parts of a sheet, in the order a reviewer reads them. Shared by the panel and the printable page. */
export function HandoverBody({ sheet }: { sheet: Handover }) {
  const { t } = useT("issues");
  const stateLabel = sheet.state === "completed" ? t(($) => $.handover.state_completed) : t(($) => $.handover.state_open);
  const resultLabel = (result: string) => {
    switch (result) {
      case "pass":
        return t(($) => $.handover.result_pass);
      case "fail":
        return t(($) => $.handover.result_fail);
      case "blocked":
        return t(($) => $.handover.result_blocked);
      default:
        return t(($) => $.handover.result_pending);
    }
  };

  return (
    <div className="flex flex-col gap-4 text-body">
      <p className="text-muted-foreground">{stateLabel}</p>

      {sheet.checks.length > 0 && (
        <div className="flex flex-col gap-2">
          <h4 className="text-sm font-medium text-foreground">{t(($) => $.handover.checks_heading)}</h4>
          <ul className="flex flex-col gap-2">
            {sheet.checks.map((check) => (
              <li key={`${check.step}/${check.task}`} className="flex items-start justify-between gap-3">
                <span className="min-w-0">
                  <span className="block truncate text-foreground">{check.title}</span>
                  {check.checker_name && (
                    <span className="block text-sm text-muted-foreground">
                      {t(($) => $.handover.checked_by, { name: check.checker_name })}
                    </span>
                  )}
                </span>
                <span className="shrink-0 text-sm text-foreground">{resultLabel(check.result)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {sheet.performers.length > 0 && (
        <div className="flex flex-col gap-1">
          <h4 className="text-sm font-medium text-foreground">{t(($) => $.handover.performers_heading)}</h4>
          <p className="text-foreground">
            {sheet.performers.map((p) => (p.name || p.type) + (p.model ? ` (${p.model})` : "")).join(", ")}
          </p>
        </div>
      )}

      {sheet.rules.length > 0 && (
        <div className="flex flex-col gap-2">
          <h4 className="text-sm font-medium text-foreground">{t(($) => $.handover.rules_heading)}</h4>
          <ul className="flex flex-col gap-3">
            {sheet.rules.map((rule) => (
              <RuleItem key={`${rule.regulation}/${rule.code}/${rule.cited_version}`} rule={rule} />
            ))}
          </ul>
        </div>
      )}

      {sheet.signoff && (
        <div className="flex flex-col gap-1">
          <h4 className="text-sm font-medium text-foreground">{t(($) => $.handover.signoff_heading)}</h4>
          <p className="text-foreground">
            {sheet.signoff.name
              ? t(($) => $.handover.signed_by, { name: sheet.signoff?.name })
              : t(($) => $.handover.signed_by_unnamed)}
          </p>
        </div>
      )}

      {sheet.truncated && <p className="text-sm text-muted-foreground">{t(($) => $.handover.truncated)}</p>}
    </div>
  );
}

function RuleItem({ rule }: { rule: HandoverRule }) {
  const { t } = useT("issues");
  const cited = rule.cited_version ? `${rule.code}@${rule.cited_version}` : rule.code;
  // Only the statuses that need a person's attention carry a sentence; a current rule needs none.
  const warning =
    rule.status === "changed"
      ? t(($) => $.handover.rule_changed)
      : rule.status === "withdrawn"
        ? t(($) => $.handover.rule_withdrawn)
        : rule.status === "unknown"
          ? t(($) => $.handover.rule_unknown)
          : null;
  return (
    <li className="flex flex-col gap-1">
      <span className="flex items-center justify-between gap-3">
        <span className="font-mono text-sm text-foreground">{cited}</span>
        <span className="text-sm text-muted-foreground">
          {rule.status === "current" ? t(($) => $.handover.rule_current) : null}
        </span>
      </span>
      {rule.text && <span className="text-sm text-muted-foreground">{rule.text}</span>}
      {warning && <span className="text-sm text-foreground">{warning}</span>}
    </li>
  );
}
