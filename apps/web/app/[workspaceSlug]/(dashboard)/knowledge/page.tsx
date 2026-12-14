"use client";

import { DocsWorkspacePage } from "@delegora/views/docs";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

// The knowledge base lives in the Tài liệu page now; this route opens its knowledge view.
export default function Page() {
  return (
    <ErrorBoundary>
      <DocsWorkspacePage defaultView="knowledge" />
    </ErrorBoundary>
  );
}
