/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import type { Squad } from "@delegora/core/types";
import { renderWithI18n } from "../../test/i18n";
import enCompany from "../../locales/en/company.json";
import { CompanySquadDetail } from "./company-squad-detail";

const push = vi.hoisted(() => vi.fn());

vi.mock("@delegora/core/company", () => ({ useSetCompanySeats: () => ({ mutateAsync: vi.fn() }) }));
vi.mock("@delegora/core/paths", () => ({ useWorkspacePaths: () => ({ newAgent: () => "/acme/agents/new" }) }));
vi.mock("../../navigation", () => ({ useNavigation: () => ({ push }) }));
vi.mock("../../squads/components/squad-detail-page", () => ({ SquadDetailView: () => null }));
vi.mock("./company-issue-list", () => ({ CompanyIssueList: () => null }));

afterEach(cleanup);

describe("CompanySquadDetail", () => {
  it("creates the new agent inside this squad", () => {
    renderWithI18n(
      <CompanySquadDetail
        wsId="ws-1"
        squad={{ id: "squad 1", name: "Alpha" } as Squad}
        floors={[]}
        squads={[]}
        departmentId="unseated"
        canSeat={false}
        onOpenAgent={vi.fn()}
        onOpenIssue={vi.fn()}
        onDeleted={vi.fn()}
        onMoved={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: enCompany.agent_add }));

    expect(push).toHaveBeenCalledExactlyOnceWith("/acme/agents/new?squad=squad%201");
  });
});
