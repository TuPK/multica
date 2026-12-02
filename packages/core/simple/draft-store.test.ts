// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { setCurrentWorkspace } from "../platform/workspace-storage";
import type { StorageAdapter } from "../types/storage";
import { createJobDraftStore, useJobDraftStore } from "./draft-store";

const flush = () => new Promise((resolve) => queueMicrotask(() => resolve(null)));

function memoryAdapter(): StorageAdapter & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return {
    data,
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => {
      data.set(k, v);
    },
    removeItem: (k) => {
      data.delete(k);
    },
    keys: () => [...data.keys()],
  };
}

describe("useJobDraftStore", () => {
  beforeEach(() => {
    localStorage.clear();
    setCurrentWorkspace("ws-a", "ws-1");
    useJobDraftStore.setState({ drafts: {} });
  });

  afterEach(() => {
    setCurrentWorkspace(null, null);
    localStorage.clear();
  });

  it("stores and clears values and attachmentIds per jobId", () => {
    useJobDraftStore.getState().setDraft("teacher_test", {
      values: { subject: "Toán", grade: "6" },
      attachmentIds: ["att-1"],
    });

    expect(useJobDraftStore.getState().drafts.teacher_test).toEqual({
      values: { subject: "Toán", grade: "6" },
      attachmentIds: ["att-1"],
    });

    useJobDraftStore.getState().clearDraft("teacher_test");
    expect(useJobDraftStore.getState().drafts.teacher_test).toBeUndefined();
  });

  it("persists through StorageAdapter scoped by workspace", async () => {
    const adapter = memoryAdapter();
    const store = createJobDraftStore(adapter);

    setCurrentWorkspace("slug-one", "ws-1");
    await flush();
    store.getState().setDraft("teacher_test", {
      values: { subject: "Toán" },
      attachmentIds: ["att-1"],
    });

    expect(adapter.data.has("delegora_job_drafts:slug-one")).toBe(true);
    const raw = JSON.parse(adapter.data.get("delegora_job_drafts:slug-one")!);
    expect(raw.state.drafts).toEqual({
      teacher_test: {
        values: { subject: "Toán" },
        attachmentIds: ["att-1"],
      },
    });

    setCurrentWorkspace("slug-two", "ws-2");
    await store.persist.rehydrate();
    expect(store.getState().drafts).toEqual({});

    store.getState().setDraft("broker_loan", {
      values: { price: "3 tỷ" },
      attachmentIds: [],
    });

    setCurrentWorkspace("slug-one", "ws-1");
    await store.persist.rehydrate();
    expect(store.getState().drafts.teacher_test).toEqual({
      values: { subject: "Toán" },
      attachmentIds: ["att-1"],
    });
    expect(store.getState().drafts.broker_loan).toBeUndefined();
  });
});
