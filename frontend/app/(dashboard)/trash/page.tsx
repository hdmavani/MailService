import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function TrashPage() {
  return (
    <Suspense>
      <MailboxView folder="trash" />
    </Suspense>
  );
}
