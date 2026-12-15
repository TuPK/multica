import { DocsHomePage } from "@delegora/views/docs";
import { DocRoute, DocHistoryRoute, DocFolderRoute } from "./pages/doc-pages";
import { useLayoutEffect } from "react";
import { createMemoryRouter, Outlet, useLocation, useParams } from "react-router-dom";
import type { RouteObject } from "react-router-dom";
import { IssueDetailPage } from "./pages/issue-detail-page";
import { IssueHandoverPage } from "./pages/issue-handover-page";
import { ProjectDetailPage } from "./pages/project-detail-page";
import { AutopilotDetailPage } from "./pages/autopilot-detail-page";
import { SkillDetailPage } from "./pages/skill-detail-page";
import { DesktopWorkflowDetailPage } from "./pages/workflow-designer-page";
import { DesktopFlowDraftEditorPage } from "./pages/flow-draft-editor-page";
import { AppDetailPage } from "./pages/app-detail-page";
import { AgentDetailPage } from "./pages/agent-detail-page";
import { AiBuilderSessionPage } from "./pages/ai-builder-session-page";
import { MemberDetailPage } from "./pages/member-detail-page";
import {
  RuntimeDetailPage,
  RuntimeSettingsPage,
} from "./pages/runtime-detail-page";
import { AttachmentPreviewRoute } from "./pages/attachment-preview-page";
import { IssuesPage } from "@delegora/views/issues/components";
import { ProjectsPage } from "@delegora/views/projects/components";
import { DashboardPage } from "@delegora/views/dashboard";
import { AutopilotsPage } from "@delegora/views/autopilots/components";
import { MyIssuesPage } from "@delegora/views/my-issues";
import { HomePage, TaskDetailPage, TasksPage, TeamDetailPage, TeamPage } from "@delegora/views/simple";
import { CompanyPage } from "@delegora/views/company";
import { KnowledgePage } from "@delegora/views/knowledge";
import { PipelinePage } from "@delegora/views/pipeline";
import { GovernancePage } from "@delegora/views/governance";
import { SkillsPage } from "@delegora/views/skills";
import { WorkflowManagePage, WorkflowDesignerPage } from "@delegora/views/workflow";
import { HubItemPage, HubPage } from "@delegora/views/hub";
import { AppsPage } from "@delegora/views/apps";
import { DesktopRuntimesPage } from "./components/desktop-runtimes-page";
import { DesktopAgentsPage } from "./components/desktop-agents-page";
import { ManualCreateAgentPage } from "@delegora/views/agents";
import { DesktopChooseRuntimePage } from "./components/desktop-choose-runtime-page";
import { AgentCreatedPage } from "./pages/agent-created-page";
import { SquadsPage, SquadDetailPage as SquadDetailPageView } from "@delegora/views/squads/components";
import { AllViewsPage } from "@delegora/views/issue-views";
import { InboxPage } from "@delegora/views/inbox";
import { ChatPage } from "@delegora/views/chat";
import { SettingsPage } from "@delegora/views/settings";
import { useT } from "@delegora/views/i18n";
import { Download, Server } from "@delegora/ui/icons";
import { DaemonSettingsTab } from "./components/daemon-settings-tab";
import { UpdatesSettingsTab } from "./components/updates-settings-tab";
import { WorkspaceRouteLayout } from "./components/workspace-route-layout";
import { DesktopRouteErrorPage } from "./components/route-error-page";
import { IssueViewUrlSync } from "./platform/issue-view-tabs";
import { useRenderedRouteStore } from "./stores/rendered-route-store";

const WORKSPACE_VIEW_SCOPE = { scope_type: "workspace" } as const;
const MY_VIEW_SCOPE = { scope_type: "my" } as const;

function HubItemRoute() {
  const { kind = "", id = "" } = useParams();
  return <HubItemPage kind={kind} refId={id} />;
}

function TeamDetailRoute() {
  const { id = "" } = useParams<{ id: string }>();
  if (!id) return null;
  return <TeamDetailPage squadId={id} />;
}

function TaskDetailRoute() {
  const { ref = "" } = useParams<{ ref: string }>();
  if (!ref) return null;
  return <TaskDetailPage issueRef={ref} />;
}

/**
 * Wraps `SettingsPage` so the desktop-only extra tabs can pull their labels
 * from i18n. The route element has to be a component (not a literal JSX
 * value) for `useT` to run.
 */
function DesktopSettingsRoute() {
  const { t } = useT("settings");
  return (
    <SettingsPage
      extraDeviceTabs={[
        {
          value: "daemon",
          label: t(($) => $.desktop.daemon.title),
          icon: Server,
          content: <DaemonSettingsTab />,
        },
        {
          value: "updates",
          label: t(($) => $.desktop.tabs.updates),
          icon: Download,
          content: <UpdatesSettingsTab />,
        },
      ]}
    />
  );
}

/**
 * Publishes the committed pathname. A layout effect, so the shell's update
 * lands in the same frame as the page it describes.
 */
function RenderedPathnameSync() {
  const { pathname } = useLocation();
  const setPathname = useRenderedRouteStore((s) => s.setPathname);
  useLayoutEffect(() => {
    setPathname(pathname);
  }, [pathname, setPathname]);
  return null;
}

function PageShell() {
  return (
    <>
      <RenderedPathnameSync />
      <Outlet />
    </>
  );
}

/**
 * Route definitions shared by all tabs.
 *
 * Every tab path is workspace-scoped: `/{slug}/{route}/...`. Pre-workspace
 * flows (create workspace, accept invite) are NOT routes — they render as a
 * window-level overlay via `WindowOverlay`, dispatched by the navigation
 * adapter's transition-path interception. The `activeWorkspaceSlug` in the
 * tab store decides which workspace's tabs are visible in the TabBar;
 * workspace-less state (zero-workspace user) shows the overlay instead.
 *
 * The root index route stays as a harmless safety net. With per-workspace
 * tabs, nothing should construct a tab at `/` — but if one ever slips
 * through (malformed persisted state that dodges the migration, direct
 * router.navigate from unforeseen code), the index falls back to null
 * rather than 404; App.tsx's bootstrap repoints activeWorkspaceSlug on the
 * next render pass.
 *
 * Routes carry no titles. Tab and window titles are resolved from the URL by
 * `parseTabSubject` (@delegora/core/paths), so a new route segment needs a case
 * there or it renders as "Unknown page" (routes.test.ts enforces this).
 */
export const appRoutes: RouteObject[] = [
  {
    element: <PageShell />,
    errorElement: <DesktopRouteErrorPage />,
    children: [
      { index: true, element: null },
      {
        path: ":workspaceSlug",
        element: <WorkspaceRouteLayout />,
        children: [
          // A bare `/{slug}` URL is normalized to `/{slug}/issues` by
          // sanitizeTabPath before it ever becomes a session, so the index
          // route is unreachable in practice; null keeps it a harmless
          // safety net instead of an in-router <Navigate> (MUL-4741
          // invariant 1: the router never self-navigates).
          { index: true, element: null },
          {
            path: "issues",
            element: (
              <IssueViewUrlSync scope={WORKSPACE_VIEW_SCOPE}>
                <IssuesPage />
              </IssueViewUrlSync>
            ),
          },
          { path: "issues/:id", element: <IssueDetailPage /> },
          { path: "issues/:id/handover", element: <IssueHandoverPage /> },
          {
            path: "company",
            element: <CompanyPage />,
          },
          {
            // The issue, opened on the newest version of one deliverable.
            path: "issues/:id/deliverables/:name",
            element: <IssueDetailPage />,
          },
          { path: "projects", element: <ProjectsPage /> },
          { path: "projects/:id", element: <ProjectDetailPage /> },
          { path: "autopilots", element: <AutopilotsPage /> },
          { path: "autopilots/:id", element: <AutopilotDetailPage /> },
          {
            path: "my-issues",
            element: (
              <IssueViewUrlSync scope={MY_VIEW_SCOPE}>
                <MyIssuesPage />
              </IssueViewUrlSync>
            ),
          },
          { path: "home", element: <HomePage /> },
          { path: "tasks", element: <TasksPage /> },
          { path: "team", element: <TeamPage /> },
          { path: "team/:id", element: <TeamDetailRoute /> },
          { path: "tasks/:ref", element: <TaskDetailRoute /> },
          { path: "runtimes", element: <DesktopRuntimesPage /> },
          { path: "runtimes/:id", element: <RuntimeDetailPage /> },
          {
            path: "runtimes/:id/runtime/:runtimeId",
            element: <RuntimeSettingsPage />,
          },
          { path: "knowledge", element: <KnowledgePage /> },
          { path: "pipeline", element: <PipelinePage /> },
          { path: "governance", element: <GovernancePage /> },
          { path: "hub", element: <HubPage /> },
          { path: "hub/:kind/:id", element: <HubItemRoute /> },
          { path: "workflow", element: <WorkflowManagePage /> },
          { path: "workflow/new", element: <WorkflowDesignerPage isNew /> },
          { path: "workflow/:id", element: <DesktopWorkflowDetailPage /> },
          { path: "squads/:id/workflows/:draftId", element: <DesktopFlowDraftEditorPage /> },
          { path: "docs", element: <DocsHomePage /> },
          { path: "docs/folders/:id", element: <DocFolderRoute /> },
          { path: "docs/:id", element: <DocRoute /> },
          { path: "docs/:id/history", element: <DocHistoryRoute /> },
          { path: "skills", element: <SkillsPage /> },
          { path: "skills/:id", element: <SkillDetailPage /> },
          { path: "apps", element: <AppsPage /> },
          { path: "apps/:slug", element: <AppDetailPage /> },
          { path: "agents", element: <DesktopAgentsPage /> },
          { path: "agents/new", element: <DesktopChooseRuntimePage /> },
          { path: "agents/new/done/:agentId", element: <AgentCreatedPage /> },
          { path: "agents/new/manual", element: <ManualCreateAgentPage /> },
          { path: "agents/new/ai/:sessionId", element: <AiBuilderSessionPage /> },
          { path: "agents/:id", element: <AgentDetailPage /> },
          { path: "members/:id", element: <MemberDetailPage /> },
          { path: "squads", element: <SquadsPage /> },
          { path: "views", element: <AllViewsPage /> },
          { path: "squads/:id", element: <SquadDetailPageView /> },
          { path: "inbox", element: <InboxPage /> },
          { path: "chat", element: <ChatPage /> },
          { path: "attachments/:id/preview", element: <AttachmentPreviewRoute /> },
          { path: "usage", element: <DashboardPage /> },
          { path: "settings", element: <DesktopSettingsRoute /> },
        ],
      },
    ],
  },
];

/**
 * Create THE app router (MUL-4741 single-router session architecture).
 * There is exactly one instance, owned by the tab Coordinator; it projects
 * the active tab session's URL and is never navigated by anything else.
 */
export function createAppRouter() {
  return createMemoryRouter(appRoutes, {
    initialEntries: ["/"],
  });
}
