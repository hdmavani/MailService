import { Suspense } from "react";
import { AdminConsole } from "@/components/admin/AdminConsole";

export default function AdminSettingsPage() {
  return (
    <Suspense>
      <AdminConsole />
    </Suspense>
  );
}
