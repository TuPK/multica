"use client";

import { KnowledgePage } from "@delegora/views/knowledge";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page() {
  return (
    <ErrorBoundary>
      <KnowledgePage />
    </ErrorBoundary>
  );
}
