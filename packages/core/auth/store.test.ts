import { describe, expect, it, vi } from "vitest";
import type { ApiClient } from "../api/client";
import type { StorageAdapter, User } from "../types";
import { createAuthStore } from "./store";

const fakeUser: User = {
  id: "u1",
  name: "Alice",
  email: "alice@example.com",
  avatar_url: null,
} as User;

function makeStorage(initial: Record<string, string> = {}): StorageAdapter & {
  snapshot: () => Record<string, string>;
} {
  const data = { ...initial };
  return {
    getItem: (k) => data[k] ?? null,
    setItem: (k, v) => {
      data[k] = v;
    },
    removeItem: (k) => {
      delete data[k];
    },
    snapshot: () => ({ ...data }),
  };
}

function makeApi(): ApiClient {
  return {
    setToken: vi.fn(),
  } as unknown as ApiClient;
}

describe("authStore", () => {
  it("publishes a retry request instead of silently ignoring it", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const store = createAuthStore({ api, storage });

    store.setState({ isLoading: true, status: "recovering" });
    store.getState().retryAuthentication();

    expect(store.getState().status).toBe("authenticating");
    expect(store.getState().retryGeneration).toBe(1);
  });

  it("explicit logout still clears credentials and publishes unauthenticated state", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const onLogout = vi.fn();
    const store = createAuthStore({ api, storage, onLogout });

    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });
    store.getState().logout();

    expect(storage.snapshot().delegora_token).toBeUndefined();
    expect(api.setToken).toHaveBeenCalledWith(null);
    expect(onLogout).toHaveBeenCalledOnce();
    expect(store.getState().user).toBeNull();
    expect(store.getState().status).toBe("unauthenticated");
    expect(store.getState().expired).toBe(false);
  });

  it("ends the session when the server rejects the credential", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const onLogout = vi.fn();
    const store = createAuthStore({ api, storage, onLogout });

    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });
    store.getState().sessionExpired();

    expect(storage.snapshot().delegora_token).toBeUndefined();
    expect(api.setToken).toHaveBeenCalledWith(null);
    expect(onLogout).toHaveBeenCalledOnce();
    expect(store.getState().user).toBeNull();
    expect(store.getState().isLoading).toBe(false);
    expect(store.getState().status).toBe("unauthenticated");
    expect(store.getState().expired).toBe(true);
  });

  // Desktop's deep link writes the token, then verifies it. A rejected token
  // never leaves "unauthenticated", so an idempotence guard placed before the
  // credential teardown would return with the invalid token still in storage,
  // to be replayed at the next launch. The old 401 handler always removed it.
  it("drops a rejected token even when there was no session to end", async () => {
    const storage = makeStorage();
    const api = {
      setToken: vi.fn(),
      getMe: vi.fn().mockRejectedValue(new Error("unauthorized")),
    } as unknown as ApiClient;
    const store = createAuthStore({ api, storage });
    store.setState({ user: null, status: "unauthenticated", isLoading: false });

    await expect(
      store.getState().loginWithToken("stale-deep-link-token"),
    ).rejects.toThrow();
    // Stands in for the api client's 401 hook, which fires inside getMe.
    store.getState().sessionExpired();

    expect(storage.snapshot().delegora_token).toBeUndefined();
    expect(api.setToken).toHaveBeenLastCalledWith(null);
  });

  it("does not claim a session expired for a client that never had one", () => {
    const storage = makeStorage();
    const api = makeApi();
    const store = createAuthStore({ api, storage, cookieAuth: true });

    // Boot-time identity probe on a first visit: still "authenticating",
    // no stored credential.
    store.getState().sessionExpired();

    expect(store.getState().status).toBe("unauthenticated");
    expect(store.getState().expired).toBe(false);
  });

  it("flags expiry when a stored token is rejected at boot", () => {
    const storage = makeStorage({ delegora_token: "stale" });
    const api = makeApi();
    const store = createAuthStore({ api, storage });

    store.getState().sessionExpired();

    expect(store.getState().expired).toBe(true);
    expect(storage.snapshot().delegora_token).toBeUndefined();
  });

  // Cookie mode at boot has nothing stored client-side, yet a 403 from the
  // access allowlist is about a credential the server accepted, so the login
  // page must still say why, and the refused cookie is cleared.
  it("says the account is not allowed when the access allowlist ends a cookie session at boot", () => {
    const storage = makeStorage();
    const api = {
      setToken: vi.fn(),
      logout: vi.fn().mockResolvedValue(undefined),
    } as unknown as ApiClient;
    const store = createAuthStore({ api, storage, cookieAuth: true });

    store.getState().sessionExpired("access_not_allowed");

    expect(store.getState().status).toBe("unauthenticated");
    expect(store.getState().expired).toBe(true);
    expect(store.getState().accessNotAllowed).toBe(true);
    expect(api.logout).toHaveBeenCalledOnce();
  });

  it("does not flag an ordinary expiry as an access refusal", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const store = createAuthStore({ api, storage });
    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });

    store.getState().sessionExpired();

    expect(store.getState().expired).toBe(true);
    expect(store.getState().accessNotAllowed).toBe(false);
  });

  it("runs the expiry handler instead of the logout one when given both", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const onLogout = vi.fn();
    const onSessionExpired = vi.fn();
    const store = createAuthStore({ api, storage, onLogout, onSessionExpired });

    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });
    store.getState().sessionExpired();

    // Desktop's logout teardown stops the local daemon, which is the wrong
    // answer for a session the user did not choose to end (MUL-7028).
    expect(onSessionExpired).toHaveBeenCalledOnce();
    expect(onLogout).not.toHaveBeenCalled();
  });

  it("still runs the logout teardown for an explicit logout", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const onLogout = vi.fn();
    const onSessionExpired = vi.fn();
    const store = createAuthStore({ api, storage, onLogout, onSessionExpired });

    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });
    store.getState().logout();

    expect(onLogout).toHaveBeenCalledOnce();
    expect(onSessionExpired).not.toHaveBeenCalled();
  });

  it("treats a burst of parallel 401s as the one expiry it is", () => {
    const storage = makeStorage({ delegora_token: "t" });
    const api = makeApi();
    const onLogout = vi.fn();
    const store = createAuthStore({ api, storage, onLogout });

    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });
    store.getState().sessionExpired();
    store.getState().sessionExpired();
    store.getState().sessionExpired();

    expect(onLogout).toHaveBeenCalledOnce();
  });

  it("clears the expired notice once the user signs back in", async () => {
    const storage = makeStorage();
    const api = {
      setToken: vi.fn(),
      getMe: vi.fn().mockResolvedValue(fakeUser),
    } as unknown as ApiClient;
    const store = createAuthStore({ api, storage });

    store.setState({ user: fakeUser, status: "authenticated", isLoading: false });
    store.getState().sessionExpired();
    expect(store.getState().expired).toBe(true);

    await store.getState().loginWithToken("fresh-token");

    expect(store.getState().status).toBe("authenticated");
    expect(store.getState().expired).toBe(false);
  });
  describe("adoptSessionToken", () => {
    it("stores the new token and points the client at it in token mode", () => {
      const storage = makeStorage({ delegora_token: "old" });
      const api = makeApi();
      const store = createAuthStore({ api, storage });

      store.getState().adoptSessionToken("new");

      expect(storage.snapshot().delegora_token).toBe("new");
      expect(api.setToken).toHaveBeenCalledWith("new");
    });

    it("keeps no readable copy in cookie mode", () => {
      const storage = makeStorage();
      const api = makeApi();
      const store = createAuthStore({ api, storage, cookieAuth: true });

      store.getState().adoptSessionToken("new");

      expect(storage.snapshot()).toEqual({});
      expect(api.setToken).not.toHaveBeenCalled();
    });

    it("ignores an empty token, which is what an unreadable response yields", () => {
      const storage = makeStorage({ delegora_token: "old" });
      const api = makeApi();
      const store = createAuthStore({ api, storage });

      store.getState().adoptSessionToken("");

      expect(storage.snapshot().delegora_token).toBe("old");
      expect(api.setToken).not.toHaveBeenCalled();
    });
  });

  describe("two-step login", () => {
    const apiWith = (m: Record<string, unknown>) =>
      ({ setToken: vi.fn(), ...m }) as unknown as ApiClient;

    it("verifyCode with a challenge changes no state", async () => {
      const storage = makeStorage();
      const api = apiWith({
        attemptLoginCode: vi.fn().mockResolvedValue({ kind: "mfa", mfaToken: "m", expiresIn: 300 }),
      });
      const onLogin = vi.fn();
      const store = createAuthStore({ api, storage, onLogin });
      store.setState({ user: null, status: "unauthenticated", isLoading: false });

      await expect(store.getState().verifyCode("a@x.test", "123456", "login")).resolves.toEqual({
        kind: "mfa",
        mfaToken: "m",
        expiresIn: 300,
      });
      expect(store.getState().user).toBeNull();
      expect(store.getState().status).toBe("unauthenticated");
      expect(storage.snapshot().delegora_token).toBeUndefined();
      expect(api.setToken).not.toHaveBeenCalled();
      expect(onLogin).not.toHaveBeenCalled();
    });

    it("verifyCode with a session sets the user and the token in token mode", async () => {
      const storage = makeStorage();
      const api = apiWith({
        attemptLoginCode: vi.fn().mockResolvedValue({ kind: "session", token: "tok", user: fakeUser }),
      });
      const onLogin = vi.fn();
      const store = createAuthStore({ api, storage, onLogin });

      await expect(store.getState().verifyCode("a@x.test", "123456", "login")).resolves.toEqual({
        kind: "session",
        user: fakeUser,
      });
      expect(store.getState().user).toEqual(fakeUser);
      expect(store.getState().status).toBe("authenticated");
      expect(storage.snapshot().delegora_token).toBe("tok");
      expect(api.setToken).toHaveBeenCalledWith("tok");
      expect(onLogin).toHaveBeenCalledOnce();
    });

    it("verifyCode with a session stores no token in cookie mode", async () => {
      const storage = makeStorage();
      const api = apiWith({
        attemptLoginCode: vi.fn().mockResolvedValue({ kind: "session", token: "tok", user: fakeUser }),
      });
      const store = createAuthStore({ api, storage, cookieAuth: true });
      await store.getState().verifyCode("a@x.test", "123456", "login");
      expect(storage.snapshot().delegora_token).toBeUndefined();
      expect(api.setToken).not.toHaveBeenCalled();
      expect(store.getState().status).toBe("authenticated");
    });

    it("verifyMFA sets the user and token", async () => {
      const storage = makeStorage();
      const verifyMFALogin = vi.fn().mockResolvedValue({ token: "tok", user: fakeUser });
      const api = apiWith({ verifyMFALogin });
      const store = createAuthStore({ api, storage });

      await expect(store.getState().verifyMFA("m", "123456")).resolves.toEqual(fakeUser);
      expect(verifyMFALogin).toHaveBeenCalledWith("m", "123456");
      expect(store.getState().user).toEqual(fakeUser);
      expect(store.getState().status).toBe("authenticated");
      expect(storage.snapshot().delegora_token).toBe("tok");
      expect(api.setToken).toHaveBeenCalledWith("tok");
    });

    it("verifyMFA failure leaves the store untouched", async () => {
      const storage = makeStorage();
      const api = apiWith({ verifyMFALogin: vi.fn().mockRejectedValue(new Error("bad")) });
      const store = createAuthStore({ api, storage });
      store.setState({ user: null, status: "unauthenticated", isLoading: false });
      await expect(store.getState().verifyMFA("m", "1")).rejects.toThrow("bad");
      expect(store.getState().user).toBeNull();
      expect(store.getState().status).toBe("unauthenticated");
    });
  });
});
