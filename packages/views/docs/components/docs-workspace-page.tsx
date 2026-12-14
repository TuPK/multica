"use client";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@delegora/ui/components/ui/tabs";
import { useNavigation } from "../../navigation";
import { useT } from "../../i18n";
import { KnowledgePage } from "../../knowledge/knowledge-page";
import { DocsHomePage } from "./docs-home-page";

export type DocsWorkspaceView = "docs" | "knowledge";

/**
 * The Tài liệu page. It holds the workspace's documents and, beside them, the knowledge base
 * (Kiến thức) that agents search. The view is the URL's `view` query, so a link can open either
 * one; the knowledge base is the view `/knowledge` opens, for links made before it moved here.
 */
export function DocsWorkspacePage({ defaultView = "docs" }: { defaultView?: DocsWorkspaceView }) {
  const { t: tDocs } = useT("docs");
  const { t: tKnowledge } = useT("knowledge");
  const { pathname, searchParams, replace } = useNavigation();
  const requested = searchParams.get("view");
  const view: DocsWorkspaceView = requested === "knowledge" || requested === "docs" ? requested : defaultView;

  const selectView = (next: string) => {
    const params = new URLSearchParams(searchParams);
    params.set("view", next);
    replace(`${pathname}?${params.toString()}`);
  };

  return (
    <Tabs value={view} onValueChange={(value) => selectView(String(value))} className="flex min-h-0 flex-1 flex-col gap-0">
      <div className="shrink-0 border-b border-surface-border bg-background px-[var(--page-padding-x,1rem)]">
        <TabsList variant="line" className="h-10 justify-start gap-1 rounded-none p-0">
          <TabsTrigger value="docs">{tDocs(($) => $.kb)}</TabsTrigger>
          <TabsTrigger value="knowledge">{tKnowledge(($) => $.title)}</TabsTrigger>
        </TabsList>
      </div>
      <TabsContent value="docs" className="flex min-h-0 flex-1 flex-col">
        <DocsHomePage />
      </TabsContent>
      <TabsContent value="knowledge" className="flex min-h-0 flex-1 flex-col">
        <KnowledgePage />
      </TabsContent>
    </Tabs>
  );
}
