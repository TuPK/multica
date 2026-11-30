import { useParams } from "react-router-dom";
import { SkillDetailPage as SharedSkillDetailPage } from "@delegora/views/skills";

export function SkillDetailPage() {
  const { id } = useParams<{ id: string }>();

  if (!id) return null;
  return <SharedSkillDetailPage skillId={id} />;
}
