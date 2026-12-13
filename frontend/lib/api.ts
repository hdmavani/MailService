
// Email types matching backend schema
// "scheduled": sent mail still waiting to go out (undo send, scheduled send)
export type Folder = "inbox" | "sent" | "scheduled" | "drafts" | "archive" | "trash" | "spam" | "promotions";

// What a mailbox screen shows: one folder, or the account's favorites or one
// of its tags, gathered from every folder but the trash
export type MailView = Folder | "favorites" | "tag";

export interface Email {
  id: string;
  owner_id: string; // account that reads it; "" while no one holds the address
  domain: string;
  mailbox: string; // recipient address, "sent" or "drafts"
  message_id: string;
  upstream_message_id?: string;
  sender: string;
  recipients: string[] | null;
  subject: string;
  received_at: string;
  file_path: string;
  size_bytes: number;
  flags: string[] | null;
  created_at: string;
  // Your own marks: no other account sees them, and you don't see theirs
  favorite: boolean;
  tags: string[] | null; // IDs of your tags on it
  // Its conversation (Message-ID, In-Reply-To, References)
  thread_id?: string;
  // Threaded listings only: messages in the conversation you can read, and
  // how many of them are unread
  thread_count?: number;
  thread_unread?: number;
  // A sign-in or verification code the server found when it arrived
  code?: string;
}

export interface SendResult {
  id: string;
  status: "sent" | "scheduled";
  send_at?: string; // when a scheduled message goes out
}

export interface EmailListResponse {
  emails: Email[] | null;
  total: number;
  limit: number;
  offset: number;
}

export interface EmailFilters {
  folder?: Folder | "all"; // "all": every folder but the trash
  favorite?: boolean; // only your favorites
  tag?: string; // only messages with this tag of yours
  domain?: string;
  owner?: string; // admins: one account's mail
  address?: string; // one inbox
  q?: string;
  unread?: boolean; // only messages not yet read
  threads?: boolean; // one row per conversation, its newest message here
  limit?: number;
  offset?: number;
}

// Outbound mail goes through SMTP only
export interface OutboundConfig {
  provider?: string;
  smtp_host?: string;
  smtp_port?: number;
  smtp_user?: string;
  // Only ever sent to the server; it never comes back. Empty keeps the saved one.
  smtp_pass?: string;
  smtp_pass_set?: boolean; // a password is saved
}

export interface Domain {
  id: string;
  name: string;
  hmac_secret: string; // admins only; "" for everyone else
  outbound_provider: string; // 'smtp' or '' (none — inbound only)
  outbound_config?: OutboundConfig | null; // admins only
  can_send: boolean; // an SMTP relay is configured
  created_at: string;
  updated_at?: string;
}

// Accounts: admins manage everything and read all mail; users read and send
// only as the addresses assigned to them
export type Role = "admin" | "user";
export type AccountStatus = "active" | "suspended";

export interface User {
  id: string;
  username: string;
  email: string;
  role: Role;
  status: AccountStatus;
  two_factor: boolean; // signs in with a code from an authenticator app too
  last_login_at?: string;
  created_at: string;
  updated_at: string;
}

// An address assigned to one account
export interface Mailbox {
  address: string;
  user_id: string;
  created_at: string;
}

export interface Me {
  user: User;
  mailboxes: Mailbox[];
}

export interface AdminUser extends User {
  mailboxes: string[];
}

export interface NewUserInput {
  username: string;
  email: string;
  password: string;
  role: Role;
  mailboxes: string[];
}

export type UserUpdate = Partial<Pick<User, "email" | "role" | "status">>;

// A name with a color that you put on messages to find them again. Tags are
// yours alone: nobody else sees them, admins included.
export interface Tag {
  id: string;
  name: string;
  color: TagColor;
  created_at: string;
}

export const TAG_COLORS = ["gray", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink"] as const;
export type TagColor = (typeof TAG_COLORS)[number];
export const TAG_NAME_MAX = 40;

export type TagInput = { name: string; color: TagColor };

// A person the account saved to write to again. Private to the account.
export interface Contact {
  id: string;
  name: string; // may be empty: the address alone
  email: string;
  note: string;
  created_at: string;
  updated_at: string;
}

// Your signature for one address you send from; only you see it
export interface Signature {
  address: string;
  html: string; // as the editor wrote it; sanitized again where it's shown
  text: string;
  updated_at: string;
}
export const SIGNATURE_MAX_BYTES = 10_000;

export type ContactInput = Pick<Contact, "name" | "email" | "note">;
export const CONTACT_NAME_MAX = 100;
export const CONTACT_NOTE_MAX = 500;

// A contact as it is written in To, Cc or Bcc: the bare address, or
// `Name <address>`. A name with characters that mean something in an address
// list (a comma, say) is quoted so it stays one recipient.
export function formatRecipient(contact: Pick<Contact, "name" | "email">): string {
  const name = contact.name.trim();
  if (!name) return contact.email;
  const plain = !/[()<>[\]:;@\\,."]/.test(name);
  return `${plain ? name : `"${name.replace(/[\\"]/g, "\\$&")}"`} <${contact.email}>`;
}

// A saved subject and body to start a message from, private to its account
export interface Template {
  id: string;
  name: string;
  subject: string;
  body: string; // HTML
  created_at: string;
  updated_at: string;
}

export type TemplateInput = Pick<Template, "name" | "subject" | "body">;

// Agent access tokens let an agent harness (an MCP client, a script) use the
// account's mail. A token acts with a plain user's rights, only within its scopes.
export type AgentScope = "mail:read" | "mail:draft" | "mail:modify" | "mail:send";

export const AGENT_SCOPES: { scope: AgentScope; label: string; description: string }[] = [
  { scope: "mail:read", label: "Read mail", description: "List, search and read messages" },
  { scope: "mail:draft", label: "Save drafts", description: "Write drafts for you to review and send" },
  { scope: "mail:modify", label: "Organize mail", description: "Mark read or unread, favorite, tag, archive, trash, restore" },
  { scope: "mail:send", label: "Send mail", description: "Send as your addresses, up to 30 messages an hour" },
];

export interface AgentToken {
  id: string;
  user_id: string;
  name: string;
  hint: string; // first characters of the token
  scopes: AgentScope[];
  created_at: string;
  expires_at: string;
  last_used_at?: string;
  last_used_ip?: string;
}

export interface NewAgentToken {
  name: string;
  scopes: AgentScope[];
  expires_in_days: number;
  password: string; // the account password, confirmed again
}

// The MCP endpoint agent harnesses connect to. maild serves the dashboard
// and the API on one origin, so it is this page's origin.
export function mcpEndpoint(): string {
  const base = typeof window !== "undefined" ? window.location.origin : "";
  return `${base}/api/mcp`;
}

// The outcome of one Cloudflare setup step
export interface CloudflareStep {
  id: "zone" | "worker" | "routing" | "catch_all" | "rules";
  title: string;
  ok: boolean;
  detail: string;
}

export interface CloudflareConnectResult {
  ok: boolean;
  worker: string;
  steps: CloudflareStep[];
  saved?: SavedCloudflareToken;
  save_error?: string;
}

// A Cloudflare API token an admin saved; the token itself never leaves maild
export interface SavedCloudflareToken {
  id: string;
  label: string;
  hint: string;
  created_by: string;
  created_at: string;
  last_used_at?: string;
}

// One address's mailbox. user_id "" means no account holds it: admins manage it.
export interface Inbox {
  address: string;
  domain: string;
  user_id: string;
  username?: string;
  unread: number;
}

export interface SavedCloudflareTokens {
  // false until cloudflare.token_key is set in maild.yaml
  enabled: boolean;
  tokens: SavedCloudflareToken[];
}

// A domain (zone) a saved Cloudflare token can see
export interface CloudflareZone {
  id: string;
  name: string;
  account_id: string;
  account_name?: string;
  status: string; // "active" once its nameservers point at Cloudflare
  added: boolean; // already added to MailService
}

// An Email Worker a domain could use
export interface CloudflareWorker {
  name: string;
  mailservice: boolean; // has HMAC_KEY and INBOUND_API: reusing it only updates them
  routes: string[]; // "catch-all" and addresses that send mail to it now
  exists: boolean; // false: the name a new Worker would get
}

// How a domain's mail is set up in Cloudflare today
export interface CloudflareEmailSetup {
  zone: string;
  zone_status: string;
  routing_enabled: boolean;
  routing_status?: string;
  catch_all: string; // what the catch-all does now; "" when off
  rules: number;
  rules_worker: number;
  workers: CloudflareWorker[];
  suggested: string;
}

export type CloudflareConnectInput =
  | { api_token: string; inbound_url: string; save?: boolean; label?: string }
  | { token_id: string; inbound_url: string };

export class ApiError extends Error {
  // retryAfter is the server's Retry-After in seconds, when it sent one (429).
  // twoFactor: sign-in needs a code from the authenticator app (or the one
  // sent was wrong).
  constructor(
    readonly status: number,
    message: string,
    readonly retryAfter?: number,
    readonly twoFactor = false
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export interface TwoFactorStatus {
  enabled: boolean;
  recovery_codes_left: number;
}

export interface TwoFactorSetup {
  secret: string; // to type into the app by hand
  uri: string;
  qr: string; // data: URL of a PNG to scan
}

// A mobile app this server offers (GET /api/apps)
export interface AppDownload {
  version?: string;
  size_bytes: number;
  sha256: string;
  url: string; // same origin
}

export interface AppDownloads {
  android: AppDownload | null; // null when this build of maild has no APK
}

type RequestOptions = Omit<RequestInit, "body"> & { body?: BodyInit; json?: unknown };

// The session is an HttpOnly cookie maild sets at sign-in: no script here can
// read it, and the browser sends it only to this origin. Every request also
// carries this header, which maild requires for changes made with the cookie;
// other sites can't add it, so they can't act with the session.
const SESSION_HEADER = { name: "X-Requested-With", value: "MailService" };

async function send(path: string, { json, headers, ...init }: RequestOptions = {}): Promise<Response> {
  const h = new Headers(headers);
  h.set(SESSION_HEADER.name, SESSION_HEADER.value);
  if (json !== undefined) h.set("Content-Type", "application/json");

  // Same origin: maild serves the dashboard (`npm run dev` proxies /api to a
  // local maild; see next.config.ts)
  const response = await fetch(path, {
    cache: "no-store",
    credentials: "same-origin",
    ...init,
    headers: h,
    body: json !== undefined ? JSON.stringify(json) : init.body,
  });

  // The session ended (expired, or the account was suspended or deleted)
  if (response.status === 401 && path !== "/api/login") {
    if (!window.location.pathname.startsWith("/login")) {
      window.location.href = "/login?session=expired";
    }
  }

  if (!response.ok) {
    // The backend answers errors with a plain-text message meant for people
    const message = (await response.text().catch(() => "")).trim();
    const retryAfter = Number.parseInt(response.headers.get("Retry-After") ?? "", 10);
    throw new ApiError(
      response.status,
      message || response.statusText || "Request failed",
      Number.isFinite(retryAfter) && retryAfter > 0 ? retryAfter : undefined,
      response.headers.get("X-Two-Factor") === "required"
    );
  }

  return response;
}

async function json<T>(path: string, options?: RequestOptions): Promise<T> {
  const response = await send(path, options);
  return response.json() as Promise<T>;
}

async function done(path: string, options?: RequestOptions): Promise<void> {
  await send(path, options);
}

export const MailServiceAPI = {
  // code: from the authenticator app (or a recovery code), for accounts
  // with two-step sign-in; sent again with the password
  login(username: string, password: string, code?: string) {
    return json<{ token: string; user: User }>("/api/login", {
      method: "POST",
      json: code ? { username, password, code } : { username, password },
    });
  },

  // Ends the session: maild clears the cookie
  logout: () => done("/api/logout", { method: "POST" }),

  // The mobile apps this server offers. Public, so the sign-in page can ask.
  apps: () => json<AppDownloads>("/api/apps"),

  // Current account
  me: () => json<Me>("/api/me"),

  // Two-step sign-in. Turning it on signs out every other session; maild
  // sets a new session cookie so this one stays signed in.
  twoFactorStatus: () => json<TwoFactorStatus>("/api/me/two-factor"),
  setupTwoFactor: (password: string) =>
    json<TwoFactorSetup>("/api/me/two-factor/setup", { method: "POST", json: { password } }),
  enableTwoFactor: (code: string) =>
    json<{ recovery_codes: string[] }>("/api/me/two-factor/enable", { method: "POST", json: { code } }),
  disableTwoFactor: (password: string, code: string) =>
    done("/api/me/two-factor/disable", { method: "POST", json: { password, code } }),
  newRecoveryCodes: (password: string, code: string) =>
    json<{ recovery_codes: string[] }>("/api/me/two-factor/recovery-codes", { method: "POST", json: { password, code } }),
  updateProfile: (profile: { email: string }) => json<Me>("/api/me", { method: "PATCH", json: profile }),
  // A password change signs out every other session; maild sets a new
  // session cookie so this one stays signed in
  async changePassword(oldPassword: string, newPassword: string) {
    await done("/api/user/password", {
      method: "POST",
      json: { old_password: oldPassword, new_password: newPassword },
    });
  },

  /**
   * List emails in a folder with optional filters
   */
  listEmails(filters: EmailFilters = {}) {
    const params = new URLSearchParams();
    if (filters.folder) params.set("folder", filters.folder);
    if (filters.favorite) params.set("favorite", "1");
    if (filters.tag) params.set("tag", filters.tag);
    if (filters.domain) params.set("domain", filters.domain);
    if (filters.owner) params.set("owner", filters.owner);
    if (filters.address) params.set("address", filters.address);
    if (filters.q) params.set("q", filters.q);
    if (filters.unread) params.set("unread", "1");
    if (filters.threads) params.set("threads", "1");
    if (filters.limit) params.set("limit", String(filters.limit));
    if (filters.offset) params.set("offset", String(filters.offset));
    const qs = params.toString();
    return json<EmailListResponse>(`/api/emails${qs ? `?${qs}` : ""}`);
  },

  getEmail: (id: string) => json<Email>(`/api/emails/${id}`),

  /** The conversation the message is part of, oldest first (drafts and the trash left out, except this message) */
  async getThread(id: string): Promise<Email[]> {
    const res = await json<{ emails: Email[] | null }>(`/api/emails/${id}/thread`);
    return res.emails ?? [];
  },

  /**
   * Raw .eml bytes, kept binary so non-UTF-8 messages parse correctly
   */
  getRawEmail: (id: string) => send(`/api/emails/${id}/raw`).then((r) => r.arrayBuffer()),

  /**
   * Save the raw .eml file. Fetched with the auth header, so a plain link won't do.
   */
  async downloadRawEmail(id: string) {
    const blob = await send(`/api/emails/${id}/raw`).then((r) => r.blob());
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `${id}.eml`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  },

  markAsRead: (id: string) => done(`/api/emails/${id}/read`, { method: "POST" }),
  markAsUnread: (id: string) => done(`/api/emails/${id}/read`, { method: "DELETE" }),
  // Star a message, or take the star off
  setFavorite: (id: string, on: boolean) => done(`/api/emails/${id}/favorite`, { method: on ? "POST" : "DELETE" }),
  // Put one of your tags on a message, or take it off
  setEmailTag: (id: string, tagId: string, on: boolean) =>
    done(`/api/emails/${id}/tags/${tagId}`, { method: on ? "POST" : "DELETE" }),

  /**
   * Inbox messages not yet read, scoped like the inbox listing
   */
  unreadCount(filters: { domain?: string; owner?: string; address?: string } = {}) {
    const params = new URLSearchParams();
    if (filters.domain) params.set("domain", filters.domain);
    if (filters.owner) params.set("owner", filters.owner);
    if (filters.address) params.set("address", filters.address);
    const qs = params.toString();
    return json<{ inbox: number }>(`/api/emails/unread-count${qs ? `?${qs}` : ""}`).then((r) => r.inbox);
  },
  archiveEmail: (id: string) => done(`/api/emails/${id}/archive`, { method: "POST" }),
  restoreEmail: (id: string) => done(`/api/emails/${id}/restore`, { method: "POST" }),
  // File a message under Spam or Promotions, or back in the inbox
  fileEmail: (id: string, to: "spam" | "promotion" | "inbox") => done(`/api/emails/${id}/${to}`, { method: "POST" }),
  deleteEmail: (id: string) => done(`/api/emails/${id}`, { method: "DELETE" }),
  deleteEmailPermanently: (id: string) => done(`/api/emails/${id}/permanent`, { method: "DELETE" }),
  // "scheduled" (with send_at) when the form asked for a delay or a time
  sendEmail: (form: FormData) => json<SendResult>("/api/emails/send", { method: "POST", body: form }),
  // Stops a message waiting to go out; it becomes a draft, which comes back
  cancelSend: (id: string) => json<Email>(`/api/emails/${id}/cancel-send`, { method: "POST" }),
  saveDraft: (form: FormData) => json<{ id: string; status: string }>("/api/emails/draft", { method: "POST", body: form }),

  // Agent access tokens; the secret comes back only from createToken
  listTokens: () => json<AgentToken[]>("/api/tokens"),
  createToken: (input: NewAgentToken) =>
    json<{ token: AgentToken; secret: string }>("/api/tokens", { method: "POST", json: input }),
  revokeToken: (id: string) => done(`/api/tokens/${id}`, { method: "DELETE" }),

  // Your tags. Deleting one takes it off its messages; the mail stays.
  listTags: () => json<Tag[]>("/api/tags"),
  createTag: (input: TagInput) => json<Tag>("/api/tags", { method: "POST", json: input }),
  updateTag: (id: string, input: TagInput) => json<Tag>(`/api/tags/${id}`, { method: "PUT", json: input }),
  deleteTag: (id: string) => done(`/api/tags/${id}`, { method: "DELETE" }),

  // Message templates
  // Contacts: the account's address book
  listContacts: () => json<Contact[]>("/api/contacts"),
  createContact: (input: ContactInput) => json<Contact>("/api/contacts", { method: "POST", json: input }),
  updateContact: (id: string, input: ContactInput) => json<Contact>(`/api/contacts/${id}`, { method: "PUT", json: input }),
  deleteContact: (id: string) => done(`/api/contacts/${id}`, { method: "DELETE" }),

  // Signatures: one per address you send from
  listSignatures: () => json<Signature[]>("/api/signatures"),
  // Empty (nothing to show) removes it
  async setSignature(address: string, html: string): Promise<Signature | null> {
    const res = await send("/api/signatures", { method: "PUT", json: { address, html } });
    return res.status === 204 ? null : ((await res.json()) as Signature);
  },

  listTemplates: () => json<Template[]>("/api/templates"),
  createTemplate: (input: TemplateInput) => json<Template>("/api/templates", { method: "POST", json: input }),
  updateTemplate: (id: string, input: TemplateInput) => json<Template>(`/api/templates/${id}`, { method: "PUT", json: input }),
  deleteTemplate: (id: string) => done(`/api/templates/${id}`, { method: "DELETE" }),

  // Domains: everyone can list the ones they use; only admins change them
  listDomains: () => json<Domain[] | null>("/api/domains").then((d) => d ?? []),
  createDomain: (input: { name: string; outbound_provider?: string; outbound_config?: OutboundConfig; hmac_secret?: string }) =>
    json<Domain>("/api/domains", { method: "POST", json: input }),
  updateDomain: (id: string, updates: { hmac_secret?: string; outbound_provider?: string; outbound_config?: OutboundConfig }) =>
    json<Domain>(`/api/domains/${id}`, { method: "PUT", json: updates }),
  deleteDomain: (id: string) => done(`/api/domains/${id}`, { method: "DELETE" }),
  // One-time Cloudflare setup; the token is used for this request and not kept
  connectCloudflare: (id: string, input: CloudflareConnectInput) =>
    json<CloudflareConnectResult>(`/api/domains/${id}/cloudflare`, { method: "POST", json: input }),
  // Inboxes the account reads; admins get every address
  listInboxes: () => json<Inbox[]>("/api/inboxes"),
  // The saved token whose Cloudflare account holds the domain, if any
  matchCloudflareToken: (id: string) =>
    json<{ token: SavedCloudflareToken | null }>(`/api/domains/${id}/cloudflare/token`),
  listCloudflareTokens: () => json<SavedCloudflareTokens>("/api/cloudflare/tokens"),
  saveCloudflareToken: (input: { label: string; api_token: string }) =>
    json<SavedCloudflareToken>("/api/cloudflare/tokens", { method: "POST", json: input }),
  deleteCloudflareToken: (id: string) => done(`/api/cloudflare/tokens/${id}`, { method: "DELETE" }),
  listCloudflareZones: (tokenId: string) => json<CloudflareZone[]>(`/api/cloudflare/tokens/${tokenId}/zones`),
  inspectCloudflareZone: (tokenId: string, zone: string) =>
    json<CloudflareEmailSetup>(`/api/cloudflare/tokens/${tokenId}/zones/${encodeURIComponent(zone)}/email`),
  // Adds a domain picked from Cloudflare and connects it to the chosen Worker
  addCloudflareDomain: (input: { token_id: string; name: string; worker: string; inbound_url: string }) =>
    json<{ domain: Domain; connect: CloudflareConnectResult }>("/api/domains/cloudflare", { method: "POST", json: input }),
};

// Operator-only endpoints; the backend answers 403 for everyone else
export const AdminAPI = {
  listUsers: () => json<AdminUser[]>("/api/admin/users"),
  // A new address; without user_id no one holds it and admins manage it
  createInbox: (input: { address: string; user_id?: string }) =>
    json<Inbox>("/api/admin/inboxes", { method: "POST", json: input }),
  createUser: (input: NewUserInput) => json<AdminUser>("/api/admin/users", { method: "POST", json: input }),
  updateUser: (id: string, update: UserUpdate) => json<AdminUser>(`/api/admin/users/${id}`, { method: "PATCH", json: update }),
  resetPassword: (id: string, password: string) => done(`/api/admin/users/${id}/password`, { method: "POST", json: { password } }),
  // For someone who lost their phone and their recovery codes
  resetTwoFactor: (id: string) => json<AdminUser>(`/api/admin/users/${id}/two-factor`, { method: "DELETE" }),
  deleteUser: (id: string) => done(`/api/admin/users/${id}`, { method: "DELETE" }),

  // Addresses an account reads and sends as
  assignMailbox: (userId: string, address: string) =>
    json<AdminUser>(`/api/admin/users/${userId}/mailboxes`, { method: "POST", json: { address } }),
  removeMailbox: (address: string) => done(`/api/admin/mailboxes/${encodeURIComponent(address)}`, { method: "DELETE" }),

  // Database snapshots, the full backup download and how long trash and spam are kept
  backups: () => json<BackupStatus>("/api/admin/backups"),
  backupNow: () => json<BackupSnapshot>("/api/admin/backups", { method: "POST" }),
  setRetention: (retention: Retention) => json<Retention>("/api/admin/retention", { method: "PUT", json: retention }),
};

// Days before trashed and spam mail is deleted for good; 0 keeps it
export interface Retention {
  trash_days: number;
  spam_days: number;
}

// One daily copy of the database, downloadable at /api/admin/backups/{name}
export interface BackupSnapshot {
  name: string;
  size_bytes: number;
  created_at: string;
}

export interface BackupStatus {
  snapshot_dir: string; // "" when snapshots are turned off in the config
  keep: number;
  last_error?: string;
  last_purge_at?: string;
  last_purged: number;
  snapshots: BackupSnapshot[];
  retention: Retention;
  mailstore_dir: string;
}

// What happened to one imported message
export interface ImportResult {
  id?: string; // the stored email; absent for a duplicate
  duplicate: boolean; // the inbox already had its Message-ID
  message_id: string;
  subject: string;
  sender: string;
}

// One message Resend received, as listed before importing
export interface ResendMessage {
  id: string;
  address: string; // the inbox here it goes into
  from: string;
  subject: string;
  received_at: string;
  imported: boolean; // the inbox already holds it
}

// A typed-in Resend API key, or the ID of a domain whose saved Resend relay
// password (which is an API key) the server should use
export type ResendKey = { api_key?: string; key_domain?: string };

// Importing mail from another provider (admins only). One message per
// request; the Resend API key goes with each request and is never stored.
export const ImportAPI = {
  uploadEml: (address: string, file: File) =>
    json<ImportResult>(`/api/admin/import/eml?address=${encodeURIComponent(address)}`, {
      method: "POST",
      headers: { "Content-Type": "message/rfc822" },
      body: file,
    }),
  // Domains that send through Resend, whose saved relay key (an API key)
  // an import can use by naming the domain; the key itself is never sent here
  resendKeys: () => json<{ id: string; name: string }[]>("/api/admin/import/resend/keys"),
  // One address, or every address on a domain
  resendList: (input: ResendKey & { address?: string; domain?: string; source?: string; after?: string }) =>
    json<{ emails: ResendMessage[]; next: string }>("/api/admin/import/resend/list", { method: "POST", json: input }),
  resendImport: (input: ResendKey & { address: string; id: string }) =>
    json<ImportResult>("/api/admin/import/resend/email", { method: "POST", json: input }),
};

// Fired after anything that changes mailbox contents, so open lists refresh
export const MAIL_CHANGED = "mail:changed";

export function notifyMailChanged() {
  window.dispatchEvent(new Event(MAIL_CHANGED));
}

// Fired when messages are read, marked unread, or leave the inbox, so the
// unread count refreshes without reloading the list itself
export const UNREAD_CHANGED = "mail:unread-changed";

export function notifyUnreadChanged() {
  window.dispatchEvent(new Event(UNREAD_CHANGED));
}

export function isRead(email: Pick<Email, "flags">): boolean {
  return !!email.flags?.includes("read");
}

// Whether a list row has anything unread: in a threaded listing, any message
// of its conversation; otherwise the message itself
export function hasUnread(email: Pick<Email, "flags" | "thread_count" | "thread_unread">): boolean {
  if (email.thread_count) return (email.thread_unread ?? 0) > 0;
  return !isRead(email);
}

// The folder a message is in now, for screens that gather mail from all of
// them (Favorites, a tag). Same order of precedence as the server's listings.
export function folderOf(email: Pick<Email, "mailbox" | "flags">): Folder {
  const has = (flag: string) => !!email.flags?.includes(flag);
  if (has("deleted")) return "trash";
  if (email.mailbox === "sent") return has("scheduled") ? "scheduled" : "sent";
  if (email.mailbox === "drafts") return "drafts";
  if (has("spam")) return "spam";
  if (has("archived") || email.mailbox === "archive") return "archive";
  if (has("promotion")) return "promotions";
  return "inbox";
}

// A domain can send once its SMTP relay is configured
export function canSend(d: Domain): boolean {
  return d.can_send;
}

// One of your rules for arriving mail: which messages, and what happens to
// them. Rules are yours alone, tried in order; they never delete mail.
// The body is the message's text; it takes contains and doesn't contain only
export type RuleField = "from" | "to" | "subject" | "body";
export type RuleOp = "contains" | "not_contains" | "is" | "ends_with";
export type RuleFolder = "" | "inbox" | "archive" | "promotions" | "spam" | "trash";

export interface RuleCondition {
  field: RuleField;
  op: RuleOp;
  value: string;
}

export interface RuleActions {
  folder?: RuleFolder;
  read?: boolean;
  favorite?: boolean;
  tag_id?: string;
  stop?: boolean;
}

export interface Rule {
  id: string;
  name: string;
  enabled: boolean;
  match_all: boolean;
  conditions: RuleCondition[];
  actions: RuleActions;
  created_at: string;
}

export type RuleInput = Omit<Rule, "id" | "created_at">;

export const RulesAPI = {
  list: () => json<Rule[]>("/api/rules"),
  create: (input: RuleInput) => json<Rule>("/api/rules", { method: "POST", json: input }),
  update: (id: string, input: RuleInput) => json<Rule>(`/api/rules/${id}`, { method: "PUT", json: input }),
  remove: (id: string) => done(`/api/rules/${id}`, { method: "DELETE" }),
  reorder: (ids: string[]) => json<Rule[]>("/api/rules/reorder", { method: "POST", json: { ids } }),
  // Applies a rule to the mail already in your inbox
  run: (id: string) => json<{ matched: number }>(`/api/rules/${id}/run`, { method: "POST" }),
};

// An HTTPS endpoint of yours told when mail arrives (docs/WEBHOOKS.md). Its
// signing secret comes back only from create.
export interface Webhook {
  id: string;
  url: string;
  address: string; // "" for every inbox you read
  enabled: boolean;
  created_at: string;
  last_status: number; // HTTP status of the last attempt; 0 if none or no answer
  last_error?: string;
  last_attempt_at?: string;
}

export interface WebhookDelivery {
  id: string;
  event: string; // email.received or ping
  status: "pending" | "delivered" | "failed";
  attempts: number;
  response_status: number;
  last_error?: string;
  created_at: string;
  next_attempt_at?: string;
  subject?: string;
}

export interface WebhookInput {
  url: string;
  address: string;
  enabled?: boolean;
}

export const WebhooksAPI = {
  list: () => json<Webhook[]>("/api/webhooks"),
  create: (input: WebhookInput) => json<{ webhook: Webhook; secret: string }>("/api/webhooks", { method: "POST", json: input }),
  update: (id: string, input: WebhookInput) => json<Webhook>(`/api/webhooks/${id}`, { method: "PUT", json: input }),
  remove: (id: string) => done(`/api/webhooks/${id}`, { method: "DELETE" }),
  test: (id: string) => json<WebhookDelivery>(`/api/webhooks/${id}/test`, { method: "POST" }),
  deliveries: (id: string) => json<WebhookDelivery[]>(`/api/webhooks/${id}/deliveries`),
};

// A sender the account blocked: an address, or a whole domain ("@shop.example").
// Their mail is still stored, filed under Spam.
export interface BlockedSender {
  id: string;
  pattern: string;
  created_at: string;
}

export const BlockedAPI = {
  list: () => json<BlockedSender[]>("/api/blocked-senders"),
  // Also files the mail already received from them under Spam
  add: (pattern: string) =>
    json<{ block: BlockedSender; moved: number }>("/api/blocked-senders", { method: "POST", json: { pattern } }),
  remove: (id: string) => done(`/api/blocked-senders/${id}`, { method: "DELETE" }),
};

// The admins' server-wide block list: arriving mail whose sender, subject or
// body contains the value goes to Spam for everyone
export type ServerBlockField = "from" | "subject" | "body";
export interface ServerBlock {
  id: string;
  field: ServerBlockField;
  value: string;
  created_at: string;
}

export const ServerBlocksAPI = {
  list: () => json<ServerBlock[]>("/api/admin/blocklist"),
  add: (field: ServerBlockField, value: string) =>
    json<ServerBlock>("/api/admin/blocklist", { method: "POST", json: { field, value } }),
  remove: (id: string) => done(`/api/admin/blocklist/${id}`, { method: "DELETE" }),
};

// Counts for the admins' statistics page
export interface ServerStats {
  accounts: { total: number; active: number; suspended: number; admins: number };
  domains: number;
  addresses: number;
  messages: { total: number; received: number; sent: number; bytes: number };
  per_day: { date: string; received: number; sent: number }[];
  per_domain: { domain: string; messages: number; bytes: number; addresses: number }[];
  disk: { mail_bytes: number; database_bytes: number; free_bytes: number; total_bytes: number };
}

export const StatsAPI = {
  get: () => json<ServerStats>("/api/admin/stats"),
};

// The service's name and sign-in picture (public), and the admins'
// announcement (signed in)
export interface Branding {
  site_name: string; // "" for the built-in name
  background: string; // the picture's address, "" when there is none
}

export interface Banner {
  text: string;
  level: "info" | "warning";
  id: string; // changes with the text
}

export const BrandingAPI = {
  get: () => json<Branding>("/api/branding"),
  banner: () => json<Banner>("/api/banner"),
  save: (input: { site_name: string; banner_text: string; banner_level: string }) =>
    json<{ branding: Branding; banner: Banner }>("/api/admin/branding", { method: "PUT", json: input }),
  setBackground: (file: Blob) => json<Branding>("/api/admin/branding/background", { method: "PUT", body: file }),
  removeBackground: () => done("/api/admin/branding/background", { method: "DELETE" }),
};

// Which version of MailService the server runs (everyone signed in)
export const AboutAPI = {
  get: () => json<{ version: string }>("/api/about"),
};

// New releases, for admins: maild asks the root updater on the server to
// install them (Settings → Updates)
export interface UpdateRelease {
  version: string;
  name: string;
  notes: string;
  url: string;
  published_at: string;
  installable: boolean;
  problem?: string;
}

export interface UpdateJob {
  state: "requested" | "running" | "succeeded" | "failed";
  from?: string;
  to?: string;
  message?: string;
  started_at?: string;
  finished_at?: string;
  log?: string;
}

export interface UpdateStatus {
  current: string;
  supported: boolean;
  reason?: string;
  can_check: boolean;
  auto: boolean;
  latest?: UpdateRelease;
  checked_at?: string;
  check_error?: string;
  update_available: boolean;
  job?: UpdateJob;
}

export const UpdatesAPI = {
  status: () => json<UpdateStatus>("/api/admin/update"),
  check: () => json<UpdateStatus>("/api/admin/update/check", { method: "POST" }),
  install: (version: string) => json<UpdateStatus>("/api/admin/update/install", { method: "POST", json: { version } }),
  setAuto: (auto: boolean) => json<UpdateStatus>("/api/admin/update/auto", { method: "PUT", json: { auto } }),
};
