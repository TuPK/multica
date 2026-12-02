import { useEffect, useRef, useState } from "react";
import { KeyboardAvoidingView, Linking, Platform, Pressable, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { router, useLocalSearchParams } from "expo-router";
import * as Haptics from "expo-haptics";
import { Text } from "@/components/ui/text";
import { OtpInput, type OtpInputRef } from "@/components/ui/otp-input";
import { Button } from "@/components/ui/button";
import { DelegoraLogo } from "@/components/brand/delegora-logo";
import { useAuthStore } from "@/data/auth-store";
import { i18n, useT } from "@/lib/i18n";
import {
  isAccountNotRegisteredError,
  isAccountPendingApprovalError,
  mapAuthError,
  signupWebUrl,
} from "@/lib/auth-error";

const CODE_LENGTH = 6;
const RESEND_COOLDOWN_SECONDS = 60;

export default function Verify() {
  const sendCode = useAuthStore((s) => s.sendCode);
  const verifyCode = useAuthStore((s) => s.verifyCode);
  const { email = "" } = useLocalSearchParams<{ email?: string }>();
  const [code, setCode] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [cooldown, setCooldown] = useState(RESEND_COOLDOWN_SECONDS);
  const [resending, setResending] = useState(false);
  const [notRegistered, setNotRegistered] = useState(false);
  // The account waits for operator approval. Code entry is replaced by the
  // waiting message, and no session is started.
  const [pendingApproval, setPendingApproval] = useState(false);
  const signUpUrl = signupWebUrl(process.env.EXPO_PUBLIC_WEB_URL);
  const otpRef = useRef<OtpInputRef>(null);
  const { t } = useT("auth");

  useEffect(() => {
    if (cooldown <= 0) return;
    const t = setInterval(() => {
      setCooldown((c) => (c <= 1 ? 0 : c - 1));
    }, 1000);
    return () => clearInterval(t);
  }, [cooldown]);

  const submit = async (value: string) => {
    if (!value || !email || submitting) return;
    void Haptics.selectionAsync();
    setSubmitting(true);
    setError(null);
    setNotRegistered(false);
    try {
      const result = await verifyCode(email, value, "login");
      if (result.mfaRequired) {
        setSubmitting(false);
        router.replace("/mfa");
        return;
      }
      void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success);
      router.replace("/");
    } catch (err) {
      void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error);
      setNotRegistered(isAccountNotRegisteredError(err));
      setPendingApproval(isAccountPendingApprovalError(err));
      setError(mapAuthError(err, t("verify.verify_failed"), (key) => i18n.t(`auth:${key}`)));
      setSubmitting(false);
      otpRef.current?.clear();
      setCode("");
    }
  };

  const onResend = async () => {
    if (cooldown > 0 || resending || !email) return;
    void Haptics.selectionAsync();
    setResending(true);
    setError(null);
    try {
      await sendCode(email, "login");
      setCooldown(RESEND_COOLDOWN_SECONDS);
      otpRef.current?.clear();
      setCode("");
    } catch (err) {
      void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error);
      // A resend can be refused for the same reason as the code itself: the
      // account waits for approval, so the waiting message replaces code entry.
      setPendingApproval(isAccountPendingApprovalError(err));
      setError(mapAuthError(err, t("verify.resend_failed"), (key) => i18n.t(`auth:${key}`)));
    } finally {
      setResending(false);
    }
  };

  return (
    <SafeAreaView className="flex-1 bg-background">
      <KeyboardAvoidingView
        className="flex-1"
        behavior={Platform.OS === "ios" ? "padding" : undefined}
      >
        <View className="flex-1 justify-center px-6 gap-6">
          <View className="items-center gap-3">
            <DelegoraLogo size={30} />
            <View className="gap-1 items-center">
              <Text className="text-2xl font-semibold text-foreground">
                {t("verify.enter_title")}
              </Text>
              <Text className="text-sm text-muted-foreground text-center">
                {t("verify.sent_to", { email })}
              </Text>
            </View>
          </View>

          <View className="gap-3 items-center">
            {pendingApproval ? null : (
              <OtpInput
                ref={otpRef}
                numberOfDigits={CODE_LENGTH}
                value={code}
                onChange={setCode}
                onComplete={submit}
                autoFocus
                editable={!submitting}
              />
            )}
            {error ? (
              <Text className="text-sm text-destructive">{error}</Text>
            ) : null}
            {notRegistered && signUpUrl ? (
              <Pressable
                onPress={() => void Linking.openURL(signUpUrl)}
                className="py-2 items-center"
              >
                <Text className="text-sm text-primary">{t("login.sign_up")}</Text>
              </Pressable>
            ) : null}
          </View>

          <View className="gap-3">
            {pendingApproval ? null : (
              <Button
                size="lg"
                disabled={submitting || code.length < CODE_LENGTH}
                onPress={() => submit(code)}
              >
                <Text>{submitting ? t("verify.verifying") : t("verify.verify")}</Text>
              </Button>
            )}

            {pendingApproval ? null : (
              <Pressable
                onPress={onResend}
                disabled={cooldown > 0 || resending}
                className="py-2 items-center"
              >
                <Text
                  className={
                    cooldown > 0 || resending
                      ? "text-sm text-muted-foreground"
                      : "text-sm text-primary"
                  }
                >
                  {resending
                    ? t("login.sending")
                    : cooldown > 0
                      ? t("verify.resend_in", { count: cooldown })
                      : t("verify.resend")}
                </Text>
              </Pressable>
            )}

            <Button
              variant="ghost"
              disabled={submitting}
              onPress={() => router.back()}
            >
              <Text>{t("verify.change_email")}</Text>
            </Button>
          </View>
        </View>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}
