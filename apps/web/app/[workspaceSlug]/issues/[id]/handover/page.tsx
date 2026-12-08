"use client";

import { use } from "react";
import { HandoverPage } from "@delegora/views/packs/handover-page";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

// `/{ws}/issues/{id}/handover`: the printable handover sheet of a request. It sits beside the issue page, outside the
// dashboard shell, so it renders without the side navigation.
export default function IssueHandoverPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = use(params);
  return (
    <ErrorBoundary resetKeys={[id]}>
      <HandoverPage issueRef={id} />
    </ErrorBoundary>
  );
}
