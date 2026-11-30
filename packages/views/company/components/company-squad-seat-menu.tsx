"use client";

import type { ReactElement, ReactNode } from "react";
import { toast } from "sonner";
import { ApiError } from "@delegora/core/api";
import { freeSlots, parseCompanySeatConflict, useSetCompanySeats, type CompanyFloor } from "@delegora/core/company";
import type { Squad } from "@delegora/core/types";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { useT } from "../../i18n";

/**
 * A menu that seats a squad in a room of any floor, moves a seated squad to another floor or
 * room, or takes it out of its room. The server moves it in one request, so the menu lists every
 * free room and a seated squad can be picked again.
 */
export function CompanySquadSeatMenu({
  squad,
  floors,
  allSquads,
  trigger,
  children,
}: {
  squad: Squad;
  floors: readonly CompanyFloor[];
  allSquads: readonly Squad[];
  /** The element that opens the menu; it takes the menu's trigger props. */
  trigger: ReactElement;
  children: ReactNode;
}) {
  const { t } = useT("issues");
  const setSeats = useSetCompanySeats();

  const seat = (floorId: string, slot: number) =>
    setSeats.mutate([{ squad_id: squad.id, floor_id: floorId, slot }], {
      onSuccess: () => toast.success(t(($) => $.company.seat_done, { name: squad.name })),
      onError: (error) => {
        const holder = error instanceof ApiError ? parseCompanySeatConflict(error.body) : null;
        toast.error(holder ? t(($) => $.company.seat_taken, { name: holder.squad_name }) : t(($) => $.company.seat_failed));
      },
    });

  // A null floor and slot clear the seat. The squad list refreshes once the server answers.
  const unseat = () =>
    setSeats.mutate([{ squad_id: squad.id, floor_id: null, slot: null }], {
      onSuccess: () => toast.success(t(($) => $.company.seat_removed, { name: squad.name })),
      onError: () => toast.error(t(($) => $.company.seat_remove_failed)),
    });

  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={trigger}>{children}</DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-48">
        {floors.map((floor) => {
          const slots = freeSlots(floor.id, allSquads);
          return (
            <DropdownMenuSub key={floor.id}>
              <DropdownMenuSubTrigger disabled={slots.length === 0}>{floor.name}</DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                {slots.map((slot) => (
                  <DropdownMenuItem key={slot} onClick={() => seat(floor.id, slot)}>
                    {t(($) => $.company.seat_room, { n: slot + 1 })}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          );
        })}
        {squad.floor_id ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={unseat}>{t(($) => $.company.seat_remove)}</DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
