"use client";

import { Suspense } from "react";
import { DashboardLayout } from "@delegora/views/layout";
import { DelegoraIcon } from "@delegora/ui/components/common/delegora-icon";
import { SearchCommand } from "@delegora/views/search";
import { FloatingChat } from "@delegora/views/chat/floating-chat";
import { StarPrompt } from "@delegora/views/star-prompt";
import { WhatsNewDeck } from "@delegora/views/whats-new";
import { WebNotificationBridge } from "@/components/web-notification-bridge";
import { WorkspaceDocumentTitle } from "@/platform/workspace-document-title";

export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <>
      {/* useSearchParams requires a Suspense boundary in the app router. Sits
          outside DashboardLayout so the tab is named while the guard is still
          resolving the workspace. */}
      <Suspense fallback={null}>
        <WorkspaceDocumentTitle />
      </Suspense>
      <DashboardLayout
        loadingIndicator={<DelegoraIcon mode="think" size={40} />}
        extra={
          <>
            <SearchCommand />
            <WebNotificationBridge />
            <FloatingChat />
            <StarPrompt />
            <WhatsNewDeck />
          </>
        }
      >
        {children}
      </DashboardLayout>
    </>
  );
}
