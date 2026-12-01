"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useAuthStore } from "@delegora/core/auth";
import { paths } from "@delegora/core/paths";
import { DeviceApprovePage } from "@delegora/views/auth";

function DeviceRoute() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const user = useAuthStore((s) => s.user);
  const isLoading = useAuthStore((s) => s.isLoading);
  const code = searchParams.get("code") ?? "";

  // Approving needs a signed-in person. Send anyone else through login and
  // bring them back to this page with the code kept.
  useEffect(() => {
    if (!isLoading && !user) {
      const back = `/device${code ? `?code=${encodeURIComponent(code)}` : ""}`;
      router.replace(`${paths.login()}?next=${encodeURIComponent(back)}`);
    }
  }, [isLoading, user, router, code]);

  if (isLoading || !user) return null;
  return <DeviceApprovePage email={user.email} initialCode={code} />;
}

export default function DeviceRoutePage() {
  return (
    <Suspense fallback={null}>
      <DeviceRoute />
    </Suspense>
  );
}
