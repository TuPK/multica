import { useParams } from "react-router-dom";
import { HandoverPage } from "@delegora/views/packs/handover-page";

// The printable handover sheet of a request, opened from the issue's workspace tab.
export function IssueHandoverPage() {
  const { id = "" } = useParams();
  return <HandoverPage issueRef={id} />;
}
