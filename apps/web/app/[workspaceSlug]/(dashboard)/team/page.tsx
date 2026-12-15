"use client";

import { TeamPage } from "@delegora/views/simple";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page() {
  return (
    <ErrorBoundary>
      <TeamPage />
    </ErrorBoundary>
  );
}
