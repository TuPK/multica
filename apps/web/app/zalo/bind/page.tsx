"use client";

import { Suspense } from "react";
import { useSearchParams } from "next/navigation";
import { ZaloBindPage } from "@delegora/views/zalo";

// /zalo/bind?token=<raw> is the bot's "link your account" destination.
// Suspense wraps useSearchParams per Next.js 15's CSR-bailout rule.
function ZaloBindPageContent() {
  const searchParams = useSearchParams();
  const token = searchParams.get("token");
  return <ZaloBindPage token={token} />;
}

export default function Page() {
  return (
    <Suspense fallback={null}>
      <ZaloBindPageContent />
    </Suspense>
  );
}
