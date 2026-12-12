import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function SpamPage() {
  return (
    <Suspense>
      <MailboxView folder="spam" />
    </Suspense>
  );
}
