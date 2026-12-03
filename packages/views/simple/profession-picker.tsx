"use client";

import { useState } from "react";
import { BookOpen, Building2, Loader2 } from "@delegora/ui/icons";
import { toast } from "sonner";
import { api } from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import { saveQuestionnaire, type QuestionnaireAnswers } from "@delegora/core/onboarding";
import { useWorkspacePaths } from "@delegora/core/paths";
import {
  trackSimpleProfessionSelected,
  type PilotProfession,
} from "@delegora/core/simple";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@delegora/ui/components/ui/card";
import { useT } from "../i18n";
import { useNavigation } from "../navigation";

export interface ProfessionPickerProps {
  onSelect?: (profession: PilotProfession) => void;
  onSkip?: () => void;
}

function buildQuestionnairePatch(
  stored: Record<string, unknown> | null | undefined,
  patch: Partial<QuestionnaireAnswers>,
): Partial<QuestionnaireAnswers> {
  return {
    ...(stored as Partial<QuestionnaireAnswers> | undefined),
    ...patch,
    version: 2,
  };
}

/**
 * First-visit profession selector shown to invited simple-mode candidates who
 * have neither picked a role nor skipped the question.
 */
export function ProfessionPicker({ onSelect, onSkip }: ProfessionPickerProps) {
  const { t } = useT("simple");
  const wsPaths = useWorkspacePaths();
  const { push } = useNavigation();
  const [pendingAction, setPendingAction] = useState<PilotProfession | "skip" | null>(null);

  const busy = pendingAction !== null;

  const choose = async (profession: PilotProfession) => {
    if (busy) return;
    setPendingAction(profession);
    try {
      const user = useAuthStore.getState().user;
      await saveQuestionnaire(
        buildQuestionnairePatch(user?.onboarding_questionnaire, {
          role: profession,
          role_other: null,
          role_skipped: false,
        }),
      );
      const updated = await api.updateMe({ ui_mode: "simple" });
      if (updated) useAuthStore.getState().setUser(updated);
      trackSimpleProfessionSelected(profession);
      onSelect?.(profession);
    } catch (err) {
      toast.error(err instanceof Error && err.message ? err.message : t(($) => $.profession_picker.save_failed));
    } finally {
      setPendingAction(null);
    }
  };

  const skip = async () => {
    if (busy) return;
    setPendingAction("skip");
    try {
      const user = useAuthStore.getState().user;
      await saveQuestionnaire(
        buildQuestionnairePatch(user?.onboarding_questionnaire, {
          role: null,
          role_other: null,
          role_skipped: true,
        }),
      );
      if (user?.ui_mode === "simple") {
        const updated = await api.updateMe({ ui_mode: "full" });
        if (updated) useAuthStore.getState().setUser(updated);
      }
      onSkip?.();
      push(wsPaths.company());
    } catch (err) {
      toast.error(err instanceof Error && err.message ? err.message : t(($) => $.profession_picker.save_failed));
    } finally {
      setPendingAction(null);
    }
  };

  const options: { id: PilotProfession; label: string; icon: typeof BookOpen }[] = [
    { id: "teacher", label: t(($) => $.profession_picker.teacher), icon: BookOpen },
    { id: "real_estate", label: t(($) => $.profession_picker.real_estate), icon: Building2 },
  ];

  return (
    <div className="mx-auto flex w-full max-w-md flex-col px-4 py-8">
      <Card>
        <CardHeader>
          <CardTitle>{t(($) => $.profession_picker.title)}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          {options.map((option) => {
            const Icon = option.icon;
            const isPending = pendingAction === option.id;
            return (
              <Button
                key={option.id}
                type="button"
                variant="outline"
                size="lg"
                disabled={busy}
                aria-busy={isPending || undefined}
                onClick={() => void choose(option.id)}
                className="h-auto min-h-12 w-full justify-start gap-3 px-4 py-3 text-left"
              >
                {isPending ? (
                  <Loader2 className="size-4 shrink-0 animate-spin" aria-hidden="true" />
                ) : (
                  <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                )}
                <span className="min-w-0 flex-1 whitespace-normal font-medium">{option.label}</span>
              </Button>
            );
          })}
        </CardContent>
        <CardFooter className="justify-end">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={busy}
            aria-busy={pendingAction === "skip" || undefined}
            onClick={() => void skip()}
          >
            {pendingAction === "skip" && <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />}
            {t(($) => $.profession_picker.skip)}
          </Button>
        </CardFooter>
      </Card>
    </div>
  );
}
