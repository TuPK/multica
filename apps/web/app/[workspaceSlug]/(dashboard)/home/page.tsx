"use client";

import { HomePage } from "@delegora/views/simple";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page() {
  return (
    <ErrorBoundary>
      <HomePage />
    </ErrorBoundary>
  );
}
