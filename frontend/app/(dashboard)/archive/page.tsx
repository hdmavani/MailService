import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function ArchivePage() {
  return (
    <Suspense>
      <MailboxView folder="archive" />
    </Suspense>
  );
}
