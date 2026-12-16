import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { parseWithFallback } from "../api/schema";

// The download server publishes the Delegora Connect release next to its installers
// (scripts/release/sync-app-downloads.sh writes release.json into downloads/app).
export const CONNECT_DOWNLOADS_URL = "https://delegora.io.vn/downloads/app";
const RELEASE_URL = `${CONNECT_DOWNLOADS_URL}/release.json`;
const RELEASE_STALE_MS = 10 * 60 * 1000;

// Strings rather than enums: an unknown platform in a newer release is ignored, not a parse failure.
const releaseSchema = z.object({
  version: z.string(),
  platforms: z.array(
    z.object({
      os: z.string(),
      arch: z.string(),
      signed: z.boolean().optional(),
      primary: z.string().nullable(),
    }),
  ),
});

export type ConnectRelease = z.infer<typeof releaseSchema>;

export type ConnectOs = "mac" | "win" | "linux";
export type ConnectArch = "arm64" | "x64";

export interface ConnectDownload {
  os: ConnectOs;
  arch: ConnectArch;
  url: string;
  /** False on macOS and Windows means the system will warn before the app opens. */
  signed: boolean;
}

export function parseConnectRelease(value: unknown): ConnectRelease | null {
  return parseWithFallback<ConnectRelease | null>(value, releaseSchema, null, {
    endpoint: "connect release",
  });
}

/**
 * The installer to offer for one platform, or null when the release does not list one.
 * A null means the page hides the download button and shows the command-line steps.
 */
export function pickConnectDownload(
  release: ConnectRelease | null,
  os: ConnectOs,
  arch: ConnectArch,
): ConnectDownload | null {
  if (!release) return null;
  const platform = release.platforms.find((p) => p.os === os && p.arch === arch);
  const file = platform?.primary;
  // The name is appended to a URL, so it must be a bare file name.
  if (!file || file.includes("/") || file.includes("\\") || file.includes("..")) return null;
  return {
    os,
    arch,
    url: `${CONNECT_DOWNLOADS_URL}/${file}`,
    signed: platform?.signed === true,
  };
}

/**
 * The installer platform for a browser's user agent. Phones and tablets get null. Apple
 * silicon is the default Mac build; Windows on ARM runs the x64 installer through emulation.
 */
export function detectConnectTarget(
  userAgent: string,
): { os: ConnectOs; arch: ConnectArch } | null {
  if (/Android|iPhone|iPad|iPod/.test(userAgent)) return null;
  if (/Windows/.test(userAgent)) return { os: "win", arch: "x64" };
  if (/Macintosh|Mac OS X/.test(userAgent)) return { os: "mac", arch: "arm64" };
  if (/Linux|X11/.test(userAgent)) return { os: "linux", arch: "x64" };
  return null;
}

export async function fetchConnectRelease(): Promise<ConnectRelease | null> {
  try {
    const resp = await fetch(RELEASE_URL, { headers: { Accept: "application/json" } });
    if (!resp.ok) return null;
    return parseConnectRelease(await resp.json());
  } catch {
    return null;
  }
}

export const connectReleaseKeys = {
  latest: () => ["connect-release", "latest"] as const,
};

/**
 * The installer for the visitor's computer, or null while the release is loading, when it
 * cannot be read, or on a device without an installer.
 */
export function useConnectDownload(): ConnectDownload | null {
  const { data } = useQuery({
    queryKey: connectReleaseKeys.latest(),
    queryFn: fetchConnectRelease,
    staleTime: RELEASE_STALE_MS,
    retry: false,
  });
  return useMemo(() => {
    if (typeof navigator === "undefined") return null;
    const target = detectConnectTarget(navigator.userAgent);
    if (!target) return null;
    return pickConnectDownload(data ?? null, target.os, target.arch);
  }, [data]);
}
