import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function DraftsPage() {
  return (
    <Suspense>
      <MailboxView folder="drafts" />
    </Suspense>
  );
}
