"use client";

import { use } from "react";
import { TeamDetailPage } from "@delegora/views/simple";
import { ErrorBoundary } from "@delegora/ui/components/common/error-boundary";

export default function Page({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = use(params);
  return (
    <ErrorBoundary resetKeys={[id]}>
      <TeamDetailPage squadId={id} />
    </ErrorBoundary>
  );
}
