import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function SentPage() {
  return (
    <Suspense>
      <MailboxView folder="sent" />
    </Suspense>
  );
}
