"use client";

import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { toast } from "sonner";
import { Ellipsis, Plus } from "@delegora/ui/icons";
import {
  COMPANY_FLOOR_NAME_MAX_LENGTH,
  COMPANY_MAX_FLOORS,
  useCreateCompanyFloor,
  useUpdateCompanyFloor,
  type CompanyFloor,
} from "@delegora/core/company";
import { Button } from "@delegora/ui/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { Input } from "@delegora/ui/components/ui/input";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../../i18n";
import { FloorDeleteDialog } from "./company-floor-dialogs";

/**
 * The company's floors as tabs. For the owner or an admin a double-click renames
 * a floor in place, a menu moves or deletes it, and the trailing `+` adds one.
 * Everyone else only switches. A dot marks a floor with a proposal waiting.
 */
export function CompanyFloorTabs({
  floors,
  currentId,
  seated,
  attention,
  canManage,
  onSelect,
  vertical = false,
  children,
}: {
  floors: readonly CompanyFloor[];
  currentId: string | null;
  /** Live squads seated on each floor, keyed by floor id, or null while the squad list loads. Delete waits for it so the confirmation can state the count. */
  seated: ReadonlyMap<string, number> | null;
  /** Floors with a pending proposal. */
  attention?: ReadonlySet<string>;
  canManage: boolean;
  onSelect: (floorId: string) => void;
  /** Stacks the floors in a column, for the rooms sidebar. */
  vertical?: boolean;
  /** Trailing controls, aligned to the end of the strip. Horizontal only. */
  children?: ReactNode;
}) {
  const { t } = useT("issues");
  const create = useCreateCompanyFloor();
  const update = useUpdateCompanyFloor();
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [floorToDelete, setFloorToDelete] = useState<CompanyFloor | null>(null);

  const addFloor = () => {
    const used = new Set(floors.map((floor) => floor.name));
    let n = floors.length + 1;
    while (used.has(t(($) => $.company.floor_default_name, { n }))) n += 1;
    create.mutate(
      { name: t(($) => $.company.floor_default_name, { n }) },
      {
        onSuccess: (floor) => onSelect(floor.id),
        onError: () => toast.error(t(($) => $.company.floor_add_failed)),
      },
    );
  };

  const rename = (floor: CompanyFloor, raw: string) => {
    setRenamingId(null);
    const name = raw.trim();
    if (!name || name === floor.name) return;
    update.mutate({ id: floor.id, name }, { onError: () => toast.error(t(($) => $.company.floor_rename_failed)) });
  };

  const move = (floor: CompanyFloor, position: number) =>
    update.mutate({ id: floor.id, position }, { onError: () => toast.error(t(($) => $.company.floor_move_failed)) });

  const deleteFloor = (floor: CompanyFloor) => setFloorToDelete(floor);

  return (
    <div className={cn("flex min-w-0 gap-1", vertical ? "flex-col" : "flex-1 items-center")}>
      <div
        role="tablist"
        aria-label={t(($) => $.company.floors)}
        aria-orientation={vertical ? "vertical" : "horizontal"}
        className={cn("flex min-w-0 gap-1", vertical ? "flex-col" : "items-center overflow-x-auto")}
      >
        {floors.map((floor, index) => {
          const selected = floor.id === currentId;
          return (
            <div key={floor.id} className={cn("flex items-center", vertical ? "min-w-0" : "shrink-0")}>
              {renamingId === floor.id ? (
                <RenameField initial={floor.name} label={t(($) => $.company.floor_rename)} onDone={(name) => rename(floor, name)} />
              ) : (
                <button
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  onClick={() => onSelect(floor.id)}
                  onDoubleClick={canManage ? () => setRenamingId(floor.id) : undefined}
                  className={cn(
                    "flex h-7 items-center gap-1.5 rounded-md px-2.5 text-body outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
                    vertical && "min-w-0 flex-1",
                    selected ? "bg-accent font-medium text-accent-foreground" : "text-muted-foreground hover:bg-accent/50",
                  )}
                >
                  {floor.name}
                  {attention?.has(floor.id) ? (
                    <span aria-label={t(($) => $.company.floor_attention)} role="img" className="size-1.5 rounded-full bg-brand" />
                  ) : null}
                </button>
              )}
              {canManage && selected && renamingId !== floor.id ? (
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        aria-label={t(($) => $.company.floor_menu, { name: floor.name })}
                      />
                    }
                  >
                    <Ellipsis className="size-3.5" />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start" className="w-44">
                    <DropdownMenuItem onClick={() => setRenamingId(floor.id)}>{t(($) => $.company.floor_rename)}</DropdownMenuItem>
                    <DropdownMenuItem disabled={index === 0} onClick={() => move(floor, index - 1)}>
                      {t(($) => $.company.floor_move_left)}
                    </DropdownMenuItem>
                    <DropdownMenuItem disabled={index === floors.length - 1} onClick={() => move(floor, index + 1)}>
                      {t(($) => $.company.floor_move_right)}
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      variant="destructive"
                      disabled={!seated}
                      onClick={() => deleteFloor(floor)}
                    >
                      {t(($) => $.company.floor_delete)}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              ) : null}
            </div>
          );
        })}
        {canManage ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label={t(($) => $.company.floor_add)}
            disabled={floors.length >= COMPANY_MAX_FLOORS || create.isPending}
            onClick={addFloor}
          >
            <Plus className="size-4" />
          </Button>
        ) : null}
      </div>
      {vertical ? null : <div className="ml-auto flex shrink-0 items-center gap-1">{children}</div>}
      {floorToDelete ? (
        <FloorDeleteDialog
          floor={floorToDelete}
          seatedCount={seated?.get(floorToDelete.id) ?? 0}
          onClose={() => setFloorToDelete(null)}
          onDeleted={(deleted) => {
            setFloorToDelete(null);
            if (deleted.id === currentId) {
              const next = floors.find((other) => other.id !== deleted.id);
              if (next) onSelect(next.id);
            }
          }}
        />
      ) : null}
    </div>
  );
}

/** A tab's name as a text field: Enter or leaving it saves, Escape keeps the old name. */
function RenameField({ initial, label, onDone }: { initial: string; label: string; onDone: (name: string) => void }) {
  const cancelled = useRef(false);
  const finish = (value: string) => onDone(cancelled.current ? initial : value);
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") event.currentTarget.blur();
    if (event.key === "Escape") {
      cancelled.current = true;
      event.currentTarget.blur();
    }
  };
  return (
    <Input
      autoFocus
      aria-label={label}
      defaultValue={initial}
      maxLength={COMPANY_FLOOR_NAME_MAX_LENGTH}
      className="h-7 w-36"
      onFocus={(event) => event.currentTarget.select()}
      onKeyDown={onKeyDown}
      onBlur={(event) => finish(event.currentTarget.value)}
    />
  );
}
