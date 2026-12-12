import path from 'path';
import { PHASE_DEVELOPMENT_SERVER } from 'next/constants';
import type { NextConfig } from 'next';

// The dashboard is plain static files that maild serves on its own port, so
// the browser always calls /api on the same origin. There is no API URL to
// configure.
//
// `npm run build` exports to out/; scripts/build.sh copies that into
// backend/internal/webui/dist, which is embedded in the maild binary.
//
// `npm run dev` runs Next's dev server instead and proxies /api and /health
// to a local maild (MAILD_URL, default http://localhost:9876), so the dev
// server is same-origin too.
export default function config(phase: string): NextConfig {
  const base: NextConfig = {
    // Pin the workspace root to this app. Otherwise a package-lock.json in
    // any parent directory makes Turbopack watch that whole tree.
    turbopack: {
      root: path.join(__dirname),
    },
  };

  if (phase === PHASE_DEVELOPMENT_SERVER) {
    const maild = process.env.MAILD_URL || 'http://localhost:9876';
    return {
      ...base,
      async rewrites() {
        return [
          { source: '/api/:path*', destination: `${maild}/api/:path*` },
          { source: '/health', destination: `${maild}/health` },
        ];
      },
    };
  }

  return {
    ...base,
    output: 'export',
    // No image optimizer without a Node server
    images: { unoptimized: true },
  };
}
