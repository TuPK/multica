"use client";

import { usePathname } from "next/navigation";
import { DevToolbar } from "@delegora/views/dev-toolbar";
import { useNavigation } from "@delegora/views/navigation";

export function WebDevToolbar({ apiUrl }: { apiUrl: string }) {
  const pathname = usePathname();
  const navigation = useNavigation();
  return (
    <DevToolbar build="web" apiUrl={apiUrl} route={pathname} onNavigate={(path) => navigation.push(path)} />
  );
}
