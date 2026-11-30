"use client";

import { CompanyPage } from "@delegora/views/company";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page() {
  return (
    <ErrorBoundary>
      <CompanyPage />
    </ErrorBoundary>
  );
}
