import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function InboxPage() {
  return (
    <Suspense>
      <MailboxView folder="inbox" />
    </Suspense>
  );
}
