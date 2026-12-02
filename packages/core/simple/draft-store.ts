import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { registerDraftCleanup } from "../drafts/cleanup-registry";
import { defaultStorage } from "../platform/storage";
import {
  createWorkspaceAwareStorage,
  registerForWorkspaceRehydration,
} from "../platform/workspace-storage";
import type { StorageAdapter } from "../types/storage";

export const JOB_DRAFTS_STORAGE_KEY = "delegora_job_drafts";

export interface JobDraft {
  values: Record<string, string>;
  attachmentIds: string[];
}

export interface JobDraftStore {
  drafts: Record<string, JobDraft>;
  setDraft: (jobId: string, draft: JobDraft) => void;
  clearDraft: (jobId: string) => void;
}

function sanitizeDraft(raw: unknown): JobDraft | null {
  if (!raw || typeof raw !== "object") return null;
  const record = raw as { values?: unknown; attachmentIds?: unknown };
  const values: Record<string, string> = {};
  if (record.values && typeof record.values === "object") {
    for (const [key, val] of Object.entries(
      record.values as Record<string, unknown>,
    )) {
      if (typeof val === "string") values[key] = val;
    }
  }
  const attachmentIds = Array.isArray(record.attachmentIds)
    ? record.attachmentIds.filter((id): id is string => typeof id === "string")
    : [];
  return { values, attachmentIds };
}

function sanitizeDrafts(raw: unknown): Record<string, JobDraft> {
  if (!raw || typeof raw !== "object") return {};
  const next: Record<string, JobDraft> = {};
  for (const [jobId, entry] of Object.entries(raw as Record<string, unknown>)) {
    const clean = sanitizeDraft(entry);
    if (clean) next[jobId] = clean;
  }
  return next;
}

/**
 * Creates a workspace-scoped job draft store backed by `StorageAdapter`.
 * Persists only filled field `values` and `attachmentIds` per `jobId`.
 */
export function createJobDraftStore(adapter: StorageAdapter = defaultStorage) {
  return create<JobDraftStore>()(
    persist(
      (set) => ({
        drafts: {},
        setDraft: (jobId, draft) =>
          set((state) => ({
            drafts: {
              ...state.drafts,
              [jobId]: sanitizeDraft(draft) ?? { values: {}, attachmentIds: [] },
            },
          })),
        clearDraft: (jobId) =>
          set((state) => {
            if (!(jobId in state.drafts)) return state;
            const next = { ...state.drafts };
            delete next[jobId];
            return { drafts: next };
          }),
      }),
      {
        name: JOB_DRAFTS_STORAGE_KEY,
        storage: createJSONStorage(() => createWorkspaceAwareStorage(adapter)),
        partialize: (state) => ({ drafts: state.drafts }),
        merge: (persisted, current) => ({
          ...current,
          drafts: sanitizeDrafts(
            (persisted as { drafts?: unknown } | undefined)?.drafts,
          ),
        }),
      },
    ),
  );
}

export const useJobDraftStore = createJobDraftStore();

registerForWorkspaceRehydration(() => useJobDraftStore.persist.rehydrate());

registerDraftCleanup({
  storageKey: JOB_DRAFTS_STORAGE_KEY,
  workspaceScoped: true,
  resetInMemory: () => useJobDraftStore.setState({ drafts: {} }),
});
