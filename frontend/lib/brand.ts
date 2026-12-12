// Product identity. Set these at build time to rebrand without code changes.
export const APP_NAME = process.env.NEXT_PUBLIC_APP_NAME || "MailService";

// The mark: the name's initial in a rounded square, the same one the sidebar
// and sign-in page show
export const APP_INITIAL = APP_NAME.charAt(0).toUpperCase();

// The favicon as SVG. It follows the system theme: a dark square in light
// mode and a light one in dark mode, so it stays visible on either tab bar.
// Built from APP_NAME, so a rebrand changes it too. The PNG and ICO copies in
// public/ (for browsers without SVG favicons) are drawn from the same file:
// regenerate them with scripts/favicons.sh after changing it.
export function faviconSVG(initial: string = APP_INITIAL): string {
  const letter = initial.replace(/[<>&"']/g, "");
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">` +
    `<style>.b{fill:#171717}.l{fill:#fafafa}@media (prefers-color-scheme:dark){.b{fill:#fafafa}.l{fill:#171717}}</style>` +
    `<rect class="b" width="32" height="32" rx="7"/>` +
    `<text class="l" x="16" y="16.5" text-anchor="middle" dominant-baseline="central" ` +
    `font-family="system-ui,-apple-system,'Segoe UI',Helvetica,Arial,sans-serif" font-size="19" font-weight="700">${letter}</text>` +
    `</svg>`
  );
}
