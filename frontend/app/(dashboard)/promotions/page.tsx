import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function PromotionsPage() {
  return (
    <Suspense>
      <MailboxView folder="promotions" />
    </Suspense>
  );
}
