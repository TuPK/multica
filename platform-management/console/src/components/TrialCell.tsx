import { Text } from "@astryxdesign/core/Text";
import { t } from "../i18n";

const DAY_MS = 24 * 60 * 60 * 1000;

/** The trial end date, with the days left, or "Expired" once it has passed. */
export function TrialCell({ endsAt, now = Date.now() }: { endsAt: string | null; now?: number }) {
  if (!endsAt) {
    return <Text type="supporting">-</Text>;
  }
  const end = new Date(endsAt).getTime();
  if (Number.isNaN(end)) {
    return <Text type="supporting">-</Text>;
  }
  const daysLeft = Math.ceil((end - now) / DAY_MS);
  return (
    <div className="whitespace-nowrap">
      <Text type="body" hasTabularNumbers className="block whitespace-nowrap">
        {new Date(endsAt).toLocaleDateString()}
      </Text>
      <Text type="supporting" className={`block whitespace-nowrap ${daysLeft <= 0 ? "text-destructive" : "text-muted-foreground"}`}>
        {daysLeft <= 0 ? t("Expired") : t("{0} days left", daysLeft)}
      </Text>
    </div>
  );
}
