"use client";

import { PipelinePage } from "@delegora/views/pipeline";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page() {
  return (
    <ErrorBoundary>
      <PipelinePage />
    </ErrorBoundary>
  );
}
