import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

export default function FavoritesPage() {
  return (
    <Suspense>
      <MailboxView folder="favorites" />
    </Suspense>
  );
}
