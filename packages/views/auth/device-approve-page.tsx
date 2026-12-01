"use client";

import { useState, type FormEvent, type ReactNode } from "react";
import { useMutation } from "@tanstack/react-query";
import { api, ApiError } from "@delegora/core/api";
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
} from "@delegora/ui/components/ui/card";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { useT } from "../i18n";
import { AUTH_BACKDROP_CLASS } from "./email-auth-parts";

export interface DeviceApprovePageProps {
  logo?: ReactNode;
  email: string;
  /** The code from the URL (`/device?code=...`), filled in when present. */
  initialCode?: string;
}

// The page the CLI points to during `delegora login`. The signed-in person
// types the code the terminal shows; approving it lets the CLI finish signing in.
export function DeviceApprovePage({
  logo,
  email,
  initialCode = "",
}: DeviceApprovePageProps) {
  const { t } = useT("auth");
  const [code, setCode] = useState(initialCode);

  const approve = useMutation({
    mutationFn: (userCode: string) => api.approveCliDeviceLogin(userCode),
  });

  const onSubmit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const trimmed = code.trim();
    if (!trimmed || approve.isPending) return;
    approve.mutate(trimmed);
  };

  const errorMessage = approve.isError
    ? approve.error instanceof ApiError && approve.error.status === 404
      ? t(($) => $.device.error_not_found)
      : t(($) => $.device.error_generic)
    : null;

  return (
    <div className={AUTH_BACKDROP_CLASS}>
      <Card className="w-full max-w-sm shadow-sm">
        <CardHeader className="text-center">
          {logo && <div className="mx-auto mb-4">{logo}</div>}
          <CardTitle className="text-display-sm">
            {approve.isSuccess
              ? t(($) => $.device.done_title)
              : t(($) => $.device.title)}
          </CardTitle>
          <CardDescription>
            {approve.isSuccess
              ? t(($) => $.device.done_description)
              : t(($) => $.device.description, { email })}
          </CardDescription>
        </CardHeader>
        {!approve.isSuccess && (
          <CardContent>
            <form onSubmit={onSubmit} className="flex flex-col gap-3">
              <Label htmlFor="device-user-code">
                {t(($) => $.device.code_label)}
              </Label>
              <Input
                id="device-user-code"
                value={code}
                placeholder={t(($) => $.device.code_placeholder)}
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                onChange={(e) => setCode(e.target.value)}
                className="font-mono tracking-widest text-center"
              />
              {errorMessage && (
                <p role="alert" className="text-center text-body text-destructive">
                  {errorMessage}
                </p>
              )}
              <Button
                type="submit"
                size="lg"
                className="w-full"
                disabled={!code.trim() || approve.isPending}
              >
                {approve.isPending
                  ? t(($) => $.device.approving)
                  : t(($) => $.device.approve)}
              </Button>
            </form>
          </CardContent>
        )}
      </Card>
    </div>
  );
}
