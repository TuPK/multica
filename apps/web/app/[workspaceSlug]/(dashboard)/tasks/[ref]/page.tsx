"use client";

import { use } from "react";
import { TaskDetailPage } from "@delegora/views/simple";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page({
  params,
}: {
  params: Promise<{ ref: string }>;
}) {
  const { ref } = use(params);
  return (
    <ErrorBoundary resetKeys={[ref]}>
      <TaskDetailPage issueRef={ref} />
    </ErrorBoundary>
  );
}
