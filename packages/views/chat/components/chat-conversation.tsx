"use client";

import type { ReactNode } from "react";

import { cn } from "@delegora/ui/lib/utils";
import { useReducedMotion } from "@delegora/core/appearance";
import type { ChatQuickActionsPendingState } from "@delegora/core/types";
import { useRegenerateChatQuickActions } from "@delegora/core/chat/mutations";
import { ChatMessageList, ChatMessageSkeleton, type ChatMessageEnterTransition } from "./chat-message-list";
import { ChatInput } from "./chat-input";
import { CollapsibleSlot } from "./collapsible-slot";
import { ChatQueue } from "./chat-queue";
import { ChatWakeupStrip, useChatWakeups } from "./chat-wakeups";
import { EmptyState } from "./chat-empty-state";
import { OfflineBanner } from "./offline-banner";
import { NoAgentBanner } from "./no-agent-banner";
import { ArchivedAgentBanner } from "./archived-agent-banner";
import { AgentAccessRevokedBanner } from "./agent-access-revoked-banner";
import { RuntimeRequiredBanner } from "./runtime-required-banner";
import { useChatAnnotations } from "./use-chat-annotations";
import { ChatAppRequests } from "../../common/app-requests";
import type { useChatController } from "./use-chat-controller";

export type ChatController = ReturnType<typeof useChatController>;

/**
 * The conversation body shared by the Chat tab and embedded surfaces: the
 * message list (or empty state) above a persistent banner, the queue and the
 * input. It only renders; the caller owns the controller and everything that
 * depends on where the conversation sits.
 */
export function ChatConversation({
  controller: c,
  header,
  quickActionsPending,
  onProjectChange,
  enterTransition = null,
}: {
  controller: ChatController;
  /** Rendered above the messages, e.g. the open session's header. */
  header?: ReactNode;
  quickActionsPending: ChatQuickActionsPendingState | null;
  onProjectChange: (projectId: string | null) => void;
  /** Direction of the session switch that brought this conversation in. */
  enterTransition?: ChatMessageEnterTransition | null;
}) {
  const reduceMotion = useReducedMotion();
  const wakeups = useChatWakeups(c.activeSessionId);
  const regenerateQuickActions = useRegenerateChatQuickActions();
  const annotations = useChatAnnotations({
    sessionId: c.activeSessionId,
    agentName: c.activeAgent?.name,
    enabled: !c.isSessionArchived && !c.isAgentArchived && !c.isAgentAccessRevoked && c.isAgentRuntimeBound && !c.noAgent,
  });
  const queuedTasks = c.pendingTask?.queued_tasks ?? [];
  const statusBanner = c.isAgentAccessRevoked ? (
    <AgentAccessRevokedBanner agentName={c.activeAgent?.name} />
  ) : c.noAgent ? (
    <NoAgentBanner />
  ) : c.isAgentArchived ? (
    <ArchivedAgentBanner agentName={c.activeAgent?.name} />
  ) : !c.isAgentRuntimeBound && c.activeAgent ? (
    <RuntimeRequiredBanner agentId={c.activeAgent.id} agentName={c.activeAgent.name} />
  ) : c.availability === "offline" || c.availability === "unstable" ? (
    <OfflineBanner agentName={c.activeAgent?.name} availability={c.availability} />
  ) : null;
  const hasActiveWakeup = !!c.activeSessionId && wakeups.some((w) => w.status === "active");
  const emptyEnterClass =
    enterTransition && !reduceMotion
      ? enterTransition === "next"
        ? "animate-chat-enter-next"
        : enterTransition === "prev"
          ? "animate-chat-enter-prev"
          : "animate-chat-enter-fade"
      : undefined;
  return (
    <div className="flex flex-1 flex-col min-h-0 @container">
      {header}
      {c.showSkeleton ? (
        <ChatMessageSkeleton />
      ) : c.hasMessages ? (
        <ChatMessageList
          key={c.activeSessionId}
          revealKey={c.activeSessionId}
          enterTransition={enterTransition}
          messages={c.messages}
          pendingTask={c.pendingTask}
          availability={c.availability}
          firstItemIndex={c.firstItemIndex}
          hasOlderMessages={c.hasOlderMessages}
          isFetchingOlderMessages={c.isFetchingOlderMessages}
          onLoadOlderMessages={() => void c.fetchOlderMessages()}
          onQuickAction={(action) => c.handleSend(action.prompt)}
          onEditQuickAction={(action) => c.insertIntoDraft(action.prompt)}
          quickActionsDisabled={
            !!c.pendingTaskId ||
            c.isSessionArchived ||
            c.isAgentArchived ||
            c.isAgentAccessRevoked ||
            !c.isAgentRuntimeBound ||
            c.noAgent
          }
          onRegenerateQuickActions={(message) =>
            c.activeSessionId
              ? regenerateQuickActions.mutateAsync({
                  sessionId: c.activeSessionId,
                  messageId: message.id,
                })
              : undefined
          }
          quickActionsPendingMessageId={quickActionsPending?.message_id ?? null}
          annotations={annotations}
          wakeups={wakeups}
        />
      ) : (
        <div
          key={c.activeSessionId ?? "new"}
          className={cn("flex min-h-0 flex-1 flex-col overflow-hidden", emptyEnterClass)}
        >
          <EmptyState
            agent={c.activeAgent}
            hasSessions={c.sessions.length > 0}
            onPickPrompt={c.sendConversationStarter}
          />
        </div>
      )}

      <CollapsibleSlot slotKey="chat-status-banner" visible={statusBanner !== null}>
        {statusBanner}
      </CollapsibleSlot>

      <div className="px-4">
        <ChatAppRequests sessionId={c.activeSessionId} />
      </div>

      <CollapsibleSlot slotKey="chat-wakeup-slot" visible={hasActiveWakeup}>
        <ChatWakeupStrip sessionId={c.activeSessionId} wakeups={wakeups} />
      </CollapsibleSlot>

      <ChatQueue
        tasks={queuedTasks}
        wakeups={wakeups}
        headStatus={c.pendingTask?.status}
        onSendNow={c.handleSendQueuedTaskNow}
        sendNowDisabled={c.isAgentAccessRevoked}
        onEdit={c.handleEditQueuedTask}
        onRemove={c.handleRemoveQueuedTask}
        onClear={c.handleClearQueuedTasks}
      />

      <ChatInput
        onSend={c.handleSend}
        restoreDraftRequest={c.restoreDraftRequest}
        conversationStarterRequest={c.conversationStarterRequest}
        onConversationStarterApplied={c.handleConversationStarterApplied}
        draftInsertRequest={c.draftInsertRequest}
        onDraftInsertApplied={c.handleDraftInsertApplied}
        onRestoreDraftApplied={c.handleRestoreDraftApplied}
        uploadEnabled={c.uploadEnabled && !c.isAgentAccessRevoked}
        onStop={c.handleStop}
        isRunning={!!c.pendingTaskId}
        allowSubmitWhileRunning={c.pendingTask?.supports_queue === true}
        canSteerWhileRunning={c.pendingTask?.can_supplement}
        disabled={
          c.isSessionArchived ||
          c.isAgentArchived ||
          c.isAgentAccessRevoked ||
          !c.isAgentRuntimeBound
        }
        noAgent={c.noAgent}
        agentArchived={c.isAgentArchived}
        agentAccessRevoked={c.isAgentAccessRevoked}
        agentRuntimeRequired={!c.isAgentRuntimeBound}
        agentName={c.activeAgent?.name}
        projects={c.projects}
        projectId={c.activeProjectId}
        projectContextUnsupported={c.projectContextUnsupported}
        onProjectChange={onProjectChange}
        isProjectUpdating={c.isProjectUpdating}
        focusRequest={c.focusInputRequest}
        annotations={annotations}
      />
    </div>
  );
}
