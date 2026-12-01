import { useEffect } from "react";
import { Linking, Modal, View } from "react-native";
import { router } from "expo-router";
import { api } from "@/data/api";
import { queryClient } from "@/data/query-client";
import { useAuthStore } from "@/data/auth-store";
import { getCurrentSlug, useWorkspaceStore } from "@/data/workspace-store";
import { useWorkspaceAccessStore } from "@/data/stores/workspace-access-store";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useT } from "@/lib/i18n";
import { TRIAL_RECHECK_MS, isTrialExpired, trialWebUrl } from "@/lib/trial";

/**
 * Blocking popup for an account whose trial ended with no paid plan (web and
 * desktop: TrialExpiredGate). It cannot be dismissed: the Modal has no close
 * control and ignores the Android back button. Mobile has no plan-purchase
 * screen, so the plan is bought on the web. The popup re-reads the profile
 * while it is up and closes once a paid plan is active.
 */
export function TrialExpiredPopup() {
  const { t } = useT("trial");
  const user = useAuthStore((s) => s.user);
  const expired = isTrialExpired(user);

  useEffect(() => {
    if (!expired) return;
    const timer = setInterval(() => {
      // A failed read leaves the popup up; the next tick tries again.
      api
        .getMe()
        .then((next) => useAuthStore.getState().setUser(next))
        .catch(() => {});
    }, TRIAL_RECHECK_MS);
    return () => clearInterval(timer);
  }, [expired]);

  if (!expired) return null;

  const slug = getCurrentSlug();
  const hasWorkspace = slug !== null;
  const webTarget = trialWebUrl(process.env.EXPO_PUBLIC_WEB_URL, slug);

  const signOut = async () => {
    await useAuthStore.getState().logout(null);
    await useWorkspaceStore.getState().clear();
    useWorkspaceAccessStore.getState().clearAll();
    queryClient.clear();
    router.replace("/login");
  };

  return (
    <Modal
      visible
      transparent={false}
      animationType="fade"
      presentationStyle="fullScreen"
      statusBarTranslucent
      onRequestClose={() => {}}
    >
      <View className="flex-1 items-center justify-center gap-4 bg-background px-6">
        <Text className="text-center text-xl font-semibold">
          {t(hasWorkspace ? "trial_expired.title" : "trial_expired.create_title")}
        </Text>
        <Text className="text-center text-muted-foreground">
          {t(hasWorkspace ? "trial_expired.description" : "trial_expired.create_description")}
        </Text>
        {webTarget ? (
          <Button onPress={() => void Linking.openURL(webTarget)}>
            <Text>{t(hasWorkspace ? "trial_expired.open_web" : "trial_expired.open_web_create")}</Text>
          </Button>
        ) : null}
        <Button variant="outline" onPress={() => void signOut()}>
          <Text>{t("trial_expired.sign_out")}</Text>
        </Button>
      </View>
    </Modal>
  );
}
