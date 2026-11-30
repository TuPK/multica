"use client";

import { Plus } from "@delegora/ui/icons";
import type { FloorRoom } from "@delegora/core/company";
import type { Squad } from "@delegora/core/types";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { useT } from "../../i18n";
import type { CompanyStage } from "./company-canvas";

const ROOM_CONTROL =
  "pointer-events-auto absolute left-1/2 top-1/2 flex -translate-x-1/2 -translate-y-1/2 cursor-pointer items-center gap-1 whitespace-nowrap rounded-[3px] bg-[#2c2418]/90 px-2 py-1 text-micro font-semibold text-[#fff8ea] shadow hover:bg-[#1d5fd6]";

/**
 * The control at the middle of an empty room. With no squad waiting outside the
 * company it creates one directly; otherwise it opens a menu that creates one or
 * seats one of the waiting squads in this room.
 */
function EmptyRoomAction({
  squads,
  onCreate,
  onSeat,
}: {
  /** Squads outside the company that the viewer may seat. */
  squads: readonly Squad[];
  onCreate: () => void;
  onSeat: (squad: Squad) => void;
}) {
  const { t } = useT("issues");
  if (squads.length === 0) {
    return (
      <button type="button" onClick={onCreate} className={ROOM_CONTROL}>
        <Plus className="size-3" />
        {t(($) => $.company.create_squad)}
      </button>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<button type="button" className={ROOM_CONTROL} />}>
        <Plus className="size-3" />
        {t(($) => $.company.add_squad)}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="center" className="max-h-72 w-56 overflow-y-auto">
        <DropdownMenuItem onClick={onCreate}>{t(($) => $.company.create_new_squad)}</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuLabel>{t(($) => $.company.pick_squad)}</DropdownMenuLabel>
          {squads.map((squad) => (
            <DropdownMenuItem key={squad.id} onClick={() => onSeat(squad)}>
              <span className="truncate">{squad.name}</span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * Controls pinned over the rooms the engine reports, by slot: the add-squad
 * control in an empty room, the `+N` chip of a room whose squad has more agents than
 * desks, a count of the proposals waiting in it, a count of the open
 * initiatives its squad owns, which opens the pipeline filtered to the squad,
 * and the name of the project the squad was given. Each sits at its room's own
 * rectangle, in the stage's layout units.
 */
export function CompanyRoomOverlays({
  stage,
  rooms,
  pendingBySlot,
  initiativesBySlot,
  projectBySlot,
  seatableSquads,
  onCreateSquad,
  onSeatSquad,
  onOpenSquad,
  onOpenDecisions,
  onOpenPipeline,
}: {
  stage: CompanyStage;
  /** The floor's rooms, indexed by slot; the stage's rooms are in the same order. */
  rooms: readonly FloorRoom[];
  /** Pending proposals per slot. */
  pendingBySlot: readonly number[];
  /** Open initiatives owned by the room's squad, per slot. */
  initiativesBySlot: readonly number[];
  /** The title of the project each room's squad holds, per slot; null when none. */
  projectBySlot: readonly (string | null)[];
  /** Squads outside the company that the viewer may seat in an empty room. */
  seatableSquads: readonly Squad[];
  onCreateSquad: () => void;
  /** Seats a squad in the room at `slot` of this floor. */
  onSeatSquad: (squad: Squad, slot: number) => void;
  onOpenSquad: (slot: number) => void;
  onOpenDecisions: () => void;
  onOpenPipeline: (squadId: string) => void;
}) {
  const { t } = useT("issues");
  const { t: tPipeline } = useT("pipeline");
  const { t: tGovernance } = useT("governance");
  const { units } = stage;
  return (
    <>
      {stage.rooms.map((rect, index) => {
        const room = rooms[index];
        if (!room) return null;
        const box = {
          left: `${(rect.x / units.w) * 100}%`,
          top: `${(rect.y / units.h) * 100}%`,
          width: `${(rect.w / units.w) * 100}%`,
          height: `${(rect.h / units.h) * 100}%`,
        };
        const pending = pendingBySlot[index] ?? 0;
        const initiatives = initiativesBySlot[index] ?? 0;
        const project = projectBySlot[index] ?? null;
        return (
          <div key={index} className="absolute" style={box}>
            {initiatives > 0 && room.squad ? (
              <button
                type="button"
                aria-label={tPipeline(($) => $.badge.label, { count: initiatives })}
                title={tPipeline(($) => $.badge.open)}
                onClick={() => onOpenPipeline(room.squad?.id ?? "")}
                className="pointer-events-auto absolute bottom-0 left-0 cursor-pointer rounded-[3px] bg-[#2c2418]/90 px-1.5 py-0.5 text-micro font-semibold text-[#fff8ea] shadow hover:bg-[#1d5fd6]"
              >
                {initiatives}
              </button>
            ) : null}
            {pending > 0 ? (
              <button
                type="button"
                aria-label={t(($) => $.company.decision_badge, { count: pending })}
                onClick={onOpenDecisions}
                // eslint-disable-next-line no-restricted-syntax -- count badge
                className="pointer-events-auto absolute -right-2 -top-2 flex min-w-5 cursor-pointer items-center justify-center rounded-full bg-[#1d5fd6] px-1.5 py-0.5 text-micro font-semibold text-white shadow hover:bg-[#174db0]"
              >
                {pending}
              </button>
            ) : null}
            {!room.squad ? (
              <EmptyRoomAction
                squads={seatableSquads}
                onCreate={onCreateSquad}
                onSeat={(squad) => onSeatSquad(squad, index)}
              />
            ) : null}
            {room.squad ? (
              <span
                title={tGovernance(($) => $.autonomy.level_tag, { level: room.squad?.autonomy_level ?? 1 })}
                className="pointer-events-none absolute left-0 top-0 rounded-[3px] bg-[#2c2418]/90 px-1.5 py-0.5 text-micro font-semibold text-[#fff8ea] shadow"
              >
                {tGovernance(($) => $.autonomy.level_tag, { level: room.squad?.autonomy_level ?? 1 })}
              </span>
            ) : null}
            {project ? (
              <span
                title={project}
                className="pointer-events-none absolute bottom-0 left-1/2 max-w-[60%] -translate-x-1/2 truncate rounded-[3px] bg-[#1d5fd6]/90 px-1.5 py-0.5 text-micro font-semibold text-white shadow"
              >
                {project}
              </span>
            ) : null}
            {room.overflow > 0 ? (
              <button
                type="button"
                aria-label={t(($) => $.company.overflow_label, { count: room.overflow })}
                onClick={() => onOpenSquad(index)}
                className="pointer-events-auto absolute bottom-0 right-0 cursor-pointer rounded-[3px] bg-[#2c2418]/90 px-1.5 py-0.5 text-micro font-semibold text-[#fff8ea] shadow hover:bg-[#1d5fd6]"
              >
                {`+${room.overflow}`}
              </button>
            ) : null}
          </div>
        );
      })}
    </>
  );
}
