"use client";

import { useState } from "react";
import type { FlowDoc, FlowDocVar } from "@delegora/core/types";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Plus, Trash2 } from "@delegora/ui/icons";
import { useT } from "../../i18n";

export interface VarsPanelProps {
  doc: FlowDoc;
  onChangeVars: (vars: FlowDocVar[]) => void;
  varLimit?: number;
}

export function VarsPanel({
  doc,
  onChangeVars,
  varLimit = 16,
}: VarsPanelProps) {
  const { t } = useT("squads");
  const [newKey, setNewKey] = useState("");
  const [newType, setNewType] = useState<FlowDocVar["type"]>("string");
  const [newDefault, setNewDefault] = useState("");

  const atLimit = (doc.vars?.length ?? 0) >= varLimit;

  const handleAddVar = () => {
    if (atLimit) return;
    const key = newKey.trim().toLowerCase().replace(/[^a-z0-9_]/g, "_");
    if (!key || doc.vars?.some((v) => v.key === key)) return;

    let defVal: unknown = newDefault;
    if (newType === "int") defVal = Number(newDefault) || 0;
    else if (newType === "bool") defVal = newDefault === "true";
    else if (newType === "list_string") defVal = newDefault ? newDefault.split(",").map((s) => s.trim()) : [];

    const newVar: FlowDocVar = {
      key,
      type: newType,
      default: defVal,
      set_by: ["lead", "managers"],
      set_at: ["*"],
    };

    onChangeVars([...(doc.vars ?? []), newVar]);
    setNewKey("");
    setNewDefault("");
  };

  // The types the server lists; one this build does not know is shown as it is sent.
  const typeLabel = (type: string) => {
    switch (type) {
      case "string":
        return t(($) => $.flow_designer.vars.type.string);
      case "int":
        return t(($) => $.flow_designer.vars.type.int);
      case "bool":
        return t(($) => $.flow_designer.vars.type.bool);
      case "enum":
        return t(($) => $.flow_designer.vars.type.enum);
      case "list_string":
        return t(($) => $.flow_designer.vars.type.list_string);
      default:
        return type;
    }
  };

  // The roles of the document that can set a variable through a task (the built-in lead, managers and requester stay as they are).
  const declaredRoles = doc.roles ?? [];
  const handleToggleSetBy = (v: FlowDocVar, roleKey: string) => {
    const current = v.set_by ?? [];
    const next = current.includes(roleKey) ? current.filter((k) => k !== roleKey) : [...current, roleKey];
    onChangeVars((doc.vars ?? []).map((x) => (x.key === v.key ? { ...x, set_by: next } : x)));
  };

  const handleDeleteVar = (key: string) => {
    onChangeVars((doc.vars ?? []).filter((v) => v.key !== key));
  };

  return (
    <div className="space-y-4 p-4 text-foreground">
      <div className="flex items-center justify-between">
        <h3 className="text-body font-semibold">{t(($) => $.flow_designer.vars.title)}</h3>
        <span className="text-caption text-muted-foreground tabular-nums">
          {doc.vars?.length ?? 0} / {varLimit}
        </span>
      </div>

      <div className="rounded-lg border border-border overflow-hidden">
        <table className="w-full text-caption border-collapse">
          <thead>
            <tr className="border-b border-border bg-muted/50 text-left text-muted-foreground">
              <th className="p-2 font-medium">{t(($) => $.flow_designer.common.key)}</th>
              <th className="p-2 font-medium">{t(($) => $.flow_designer.vars.col_type)}</th>
              <th className="p-2 font-medium">{t(($) => $.flow_designer.vars.col_default)}</th>
              <th className="p-2 font-medium">{t(($) => $.flow_designer.vars.col_set_by)}</th>
              <th className="p-2 font-medium">{t(($) => $.flow_designer.vars.col_set_at)}</th>
              <th className="p-2 font-medium w-10"></th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border/60">
            {(doc.vars ?? []).map((v) => (
              <tr key={v.key} className="hover:bg-muted/30">
                <td className="p-2 font-mono text-micro text-foreground">{v.key}</td>
                <td className="p-2">
                  <Badge variant="secondary" className="text-micro font-normal">
                    {typeLabel(v.type)}
                  </Badge>
                </td>
                <td className="p-2 font-mono text-micro text-muted-foreground">
                  {JSON.stringify(v.default)}
                </td>
                <td className="p-2 text-micro text-muted-foreground">
                  <div className="flex flex-wrap items-center gap-1">
                    {(v.set_by ?? [])
                      .filter((key) => !declaredRoles.some((r) => r.key === key))
                      .map((key) => (
                        <span key={key}>{key}</span>
                      ))}
                    {declaredRoles.map((r) => {
                      const on = v.set_by?.includes(r.key) ?? false;
                      return (
                        <Button
                          key={r.key}
                          type="button"
                          size="xs"
                          variant={on ? "secondary" : "outline"}
                          aria-pressed={on}
                          onClick={() => handleToggleSetBy(v, r.key)}
                          className="h-6 px-1.5 text-micro font-normal"
                        >
                          {r.key}
                        </Button>
                      );
                    })}
                  </div>
                </td>
                <td className="p-2 text-micro text-muted-foreground">
                  {v.set_at?.join(", ") || "—"}
                </td>
                <td className="p-2 text-right">
                  <Button
                    type="button"
                    variant="ghost"
                    size="xs"
                    aria-label={t(($) => $.flow_designer.vars.delete, { key: v.key })}
                    onClick={() => handleDeleteVar(v.key)}
                    className="h-7 w-7 p-0 text-muted-foreground hover:text-destructive"
                  >
                    <Trash2 className="size-3.5" aria-hidden />
                  </Button>
                </td>
              </tr>
            ))}
            {(doc.vars ?? []).length === 0 && (
              <tr>
                <td colSpan={6} className="p-4 text-center text-muted-foreground">
                  {t(($) => $.flow_designer.vars.empty)}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      <div className="flex items-center gap-2 pt-2 flex-wrap">
        <Input
          // A key is a code token: the same in every language.
          // eslint-disable-next-line no-restricted-syntax
          placeholder="var_key"
          value={newKey}
          onChange={(e) => setNewKey(e.target.value)}
          className="h-8 text-caption w-32"
          disabled={atLimit}
        />
        <select
          value={newType}
          onChange={(e) => setNewType(e.target.value as FlowDocVar["type"])}
          className="h-8 rounded-md border border-input bg-background px-2 text-caption"
          disabled={atLimit}
        >
          <option value="string">{typeLabel("string")}</option>
          <option value="int">{typeLabel("int")}</option>
          <option value="bool">{typeLabel("bool")}</option>
          <option value="enum">{typeLabel("enum")}</option>
          <option value="list_string">{typeLabel("list_string")}</option>
        </select>
        <Input
          placeholder={t(($) => $.flow_designer.vars.default_placeholder)}
          value={newDefault}
          onChange={(e) => setNewDefault(e.target.value)}
          className="h-8 text-caption w-36"
          disabled={atLimit}
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={atLimit || !newKey.trim()}
          onClick={handleAddVar}
          className="h-8 gap-1 text-caption"
        >
          <Plus className="size-3.5" aria-hidden />
          <span>{t(($) => $.flow_designer.vars.add)}</span>
        </Button>
        {atLimit && (
          <span className="text-micro text-muted-foreground">
            {t(($) => $.flow_designer.vars.limit_reached, { count: varLimit })}
          </span>
        )}
      </div>
    </div>
  );
}
