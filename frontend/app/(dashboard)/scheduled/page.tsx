import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function ScheduledPage() {
  return (
    <Suspense>
      <MailboxView folder="scheduled" />
    </Suspense>
  );
}
