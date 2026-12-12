"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";

// Admin moved into Settings; keep old links working
export default function AdminRedirect() {
  const router = useRouter();
  useEffect(() => {
    router.replace("/settings/admin" + window.location.search);
  }, [router]);
  return null;
}
