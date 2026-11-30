"use client";

import { GovernancePage } from "@delegora/views/governance";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page() {
  return (
    <ErrorBoundary>
      <GovernancePage />
    </ErrorBoundary>
  );
}
