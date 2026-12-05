// @vitest-environment node
import { beforeEach, describe, expect, it } from "vitest";
import { decisionPopupWanted, useDecisionPopupStore } from "./decision-popup";

beforeEach(() => {
  useDecisionPopupStore.setState({ dismissedIds: [] });
});

describe("decisionPopupWanted", () => {
  it("is wanted when a waiting decision has not been closed", () => {
    expect(decisionPopupWanted(["a"], [])).toBe(true);
  });

  it("is not wanted when every waiting decision was closed", () => {
    expect(decisionPopupWanted(["a", "b"], ["a", "b"])).toBe(false);
  });

  it("is not wanted when nothing waits", () => {
    expect(decisionPopupWanted([], [])).toBe(false);
  });

  it("is wanted again when a decision arrives after the popup was closed", () => {
    useDecisionPopupStore.getState().dismissAll(["a"]);
    const { dismissedIds } = useDecisionPopupStore.getState();
    expect(decisionPopupWanted(["a"], dismissedIds)).toBe(false);
    expect(decisionPopupWanted(["a", "b"], dismissedIds)).toBe(true);
  });

  it("stays closed when a closed decision is decided and the rest still wait", () => {
    useDecisionPopupStore.getState().dismissAll(["a", "b"]);
    const { dismissedIds } = useDecisionPopupStore.getState();
    expect(decisionPopupWanted(["b"], dismissedIds)).toBe(false);
  });
});
