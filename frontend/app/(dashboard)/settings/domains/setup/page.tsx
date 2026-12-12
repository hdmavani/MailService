import { readFile } from "fs/promises";
import path from "path";
import { Suspense } from "react";
import { SetupGuide } from "@/components/domains/SetupGuide";

// The Email Worker that ships in this repo (worker/index.js), read when the
// page is built so the guide always shows the script for this release
async function workerScript(): Promise<string | null> {
  try {
    return await readFile(path.join(process.cwd(), "..", "worker", "index.js"), "utf8");
  } catch {
    return null;
  }
}

export default async function DomainSetupPage() {
  const script = await workerScript();
  return (
    <Suspense>
      <SetupGuide script={script} />
    </Suspense>
  );
}
