import { Suspense } from "react";
import { MailboxView } from "@/components/email/MailboxView";

// The messages carrying one tag, named by ?tag=. The dashboard is a static
// export, so the tag can't be part of the path.
export default function TaggedPage() {
  return (
    <Suspense>
      <MailboxView folder="tag" />
    </Suspense>
  );
}
