"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { ChevronLeft, ChevronRight, RefreshCw, Search, Tags, X } from "lucide-react";

import { useMailCheck } from "@/lib/mailCheck";
import { MAIL_CHANGED, MailServiceAPI, folderOf, hasUnread, isRead, notifyUnreadChanged, type Email, type EmailListResponse, type Folder, type MailView } from "@/lib/api";
import { errorMessage, formatNumber } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useDomain } from "@/lib/context/DomainContext";
import { useAuth } from "@/lib/context/AuthContext";
import { useTags } from "@/lib/context/TagsContext";
import { TagDot } from "@/components/tags/TagChip";
import { useToast } from "@/components/ui/Toast";
import { useConfirm } from "@/components/ui/Confirm";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { Input } from "@/components/ui/Input";
import { segmentItem, segmentTrack } from "@/components/ui/Segmented";
import { EmailList } from "./EmailList";
import { ReadingPane, type EmailAction } from "./ReadingPane";

const PAGE_SIZE = 50;

const titles: Record<MailView, string> = {
  inbox: "Inbox",
  sent: "Sent",
  scheduled: "Scheduled",
  drafts: "Drafts",
  archive: "Archive",
  trash: "Trash",
  spam: "Spam",
  promotions: "Promotions",
  favorites: "Favorites",
  tag: "Tag", // until the tag's own name is known
};

const confirmations: Record<EmailAction, string> = {
  archive: "Archived",
  delete: "Moved to Trash",
  restore: "Restored",
  destroy: "Deleted forever",
  spam: "Moved to Spam",
  inbox: "Moved to Inbox",
};

// One folder's mail, or with folder "favorites" or "tag" (the tag named by
// ?tag=) the messages you marked, gathered from every folder but the trash
export function MailboxView({ folder: view }: { folder: MailView }) {
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const query = searchParams.get("q") || "";
  const gathered = view === "favorites" || view === "tag";
  const tagId = view === "tag" ? searchParams.get("tag") || "" : "";
  const { byId: tagById, loaded: tagsLoaded } = useTags();
  const tag = tagById(tagId);
  // The link names a tag this account doesn't have: deleted, or cut short
  const tagGone = view === "tag" && tagsLoaded && !tag;
  // Admins can narrow any folder to one account's mail (from Admin, "View mail")
  const owner = searchParams.get("owner") || undefined;
  const ownerName = searchParams.get("name") || "one account";
  // Sent mail and drafts are always read, so the filter only applies elsewhere
  const canFilterUnread = view !== "sent" && view !== "drafts" && view !== "scheduled";
  const unreadOnly = canFilterUnread && searchParams.get("unread") === "1";
  // Folders list conversations, one row each; favorites, tags, drafts and
  // the trash list single messages
  const threaded = view === "inbox" || view === "sent" || view === "archive" || view === "spam" || view === "promotions";
  const { currentDomain, currentInbox, setCurrentInbox } = useDomain();
  const address = currentInbox ?? undefined;
  const { me } = useAuth();
  const domainId = currentDomain?.id;
  const toast = useToast();
  const confirm = useConfirm();

  // Data State
  const [emails, setEmails] = useState<Email[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // UI State
  const [selectedId, setSelectedId] = useState<string | null>(null);
  // The open message as last seen in the list. A reload can drop it from the
  // list (its star came off in Favorites, say) while it stays open.
  const [kept, setKept] = useState<Email | null>(null);
  const [search, setSearch] = useState(query);

  // Paging resets whenever the listing itself changes
  const listKey = `${view}|${tagId}|${query}|${domainId ?? ""}|${address ?? ""}|${owner ?? ""}|${unreadOnly}`;
  const [page, setPage] = useState({ key: listKey, offset: 0 });
  const offset = page.key === listKey ? page.offset : 0;

  const [reloadKey, setReloadKey] = useState(0);
  const quietReload = useRef(false);
  const reload = useCallback((quiet = false) => {
    quietReload.current = quiet;
    setReloadKey((k) => k + 1);
  }, []);

  useEffect(() => setSearch(query), [query]);
  useEffect(() => setSelectedId(null), [listKey]);

  useEffect(() => {
    let cancelled = false;
    if (!quietReload.current) setLoading(true);
    quietReload.current = false;
    setError(null);

    // A tag screen without a tag (a link cut short) has nothing to list
    const listing: Promise<Pick<EmailListResponse, "emails" | "total">> =
      view === "tag" && !tagId
        ? Promise.resolve({ emails: [], total: 0 })
        : MailServiceAPI.listEmails({
            folder: gathered ? "all" : view,
            favorite: view === "favorites",
            tag: tagId || undefined,
            q: query || undefined,
            domain: domainId,
            address,
            owner,
            unread: unreadOnly,
            threads: threaded,
            limit: PAGE_SIZE,
            offset,
          });
    listing
      .then((res) => {
        if (cancelled) return;
        setEmails(res.emails ?? []);
        setTotal(res.total);
        // New mail may have arrived; keep the sidebar count in step
        notifyUnreadChanged();
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [view, gathered, threaded, tagId, query, domainId, address, owner, unreadOnly, offset, reloadKey]);

  // Sending mail elsewhere in the app (compose) refreshes this list
  useEffect(() => {
    const onChange = () => reload(true);
    window.addEventListener(MAIL_CHANGED, onChange);
    return () => window.removeEventListener(MAIL_CHANGED, onChange);
  }, [reload]);

  // New mail shows up on its own: on an interval, and as soon as the reader
  // comes back to the tab
  useMailCheck(() => reload(true));

  const submitSearch = (e: React.FormEvent) => {
    e.preventDefault();
    const params = new URLSearchParams(searchParams.toString());
    if (search.trim()) params.set("q", search.trim());
    else params.delete("q");
    const qs = params.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname);
  };

  const clearSearch = () => {
    setSearch("");
    const params = new URLSearchParams(searchParams.toString());
    params.delete("q");
    const qs = params.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname);
  };

  const setUnreadOnly = (on: boolean) => {
    const params = new URLSearchParams(searchParams.toString());
    if (on) params.set("unread", "1");
    else params.delete("unread");
    const qs = params.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname);
  };

  const clearOwner = () => {
    const params = new URLSearchParams(searchParams.toString());
    params.delete("owner");
    params.delete("name");
    const qs = params.toString();
    router.replace(qs ? `${pathname}?${qs}` : pathname);
  };

  // Changes one message here, ahead of the server's answer
  const patch = (id: string, change: (e: Email) => Email) => {
    setEmails((list) => list.map((e) => (e.id === id ? change(e) : e)));
    setKept((e) => (e?.id === id ? change(e) : e));
  };

  // Read marks the row's whole conversation read; unread, its newest message
  const setRead = (id: string, read: boolean) => {
    patch(id, (e) => {
      const flags = (e.flags ?? []).filter((f) => f !== "read" && f !== "seen");
      const unread = e.thread_count ? (read ? 0 : Math.max(1, e.thread_unread ?? 0)) : e.thread_unread;
      return { ...e, flags: read ? [...flags, "read"] : flags, thread_unread: unread };
    });
  };

  // An admin looking at another account's mail leaves it unread for its owner
  const readsItself = (e: Email) => e.owner_id === me.user.id || e.owner_id === "";

  // The messages of a conversation this row stands for: those in this
  // listing's folder, inbox and account
  const membersHere = async (row: Email): Promise<string[]> => {
    if (!threaded || (row.thread_count ?? 0) < 2) return [row.id];
    const all = await MailServiceAPI.getThread(row.id);
    const here = all
      .filter((m) => folderOf(m) === view)
      .filter((m) => !owner || m.owner_id === owner)
      .filter((m) => !currentDomain || m.domain === currentDomain.name)
      .filter((m) => !address || view === "sent" || m.mailbox === address)
      .map((m) => m.id);
    return here.includes(row.id) ? here : [row.id, ...here];
  };

  // Opening a conversation reads every message in it
  const handleThreadLoaded = (messages: Email[]) => {
    const unread = messages.filter((m) => !isRead(m) && readsItself(m) && m.id !== selectedId);
    if (unread.length === 0) return;
    Promise.all(unread.map((m) => MailServiceAPI.markAsRead(m.id)))
      .then(notifyUnreadChanged)
      .catch((err) => console.error(err));
  };

  // Favorites and tags are the reader's own marks. In Favorites or a tag's
  // list, a message whose mark comes off stays until the next refresh, so a
  // slip is undone with one more click.
  const handleToggleFavorite = async (id: string, on: boolean) => {
    patch(id, (e) => ({ ...e, favorite: on }));
    try {
      await MailServiceAPI.setFavorite(id, on);
    } catch (err) {
      patch(id, (e) => ({ ...e, favorite: !on }));
      toast({ title: "That didn't work", description: errorMessage(err), tone: "error" });
    }
  };

  const handleToggleTag = async (id: string, changed: string, on: boolean) => {
    const set = (present: boolean) =>
      patch(id, (e) => {
        const others = (e.tags ?? []).filter((t) => t !== changed);
        return { ...e, tags: present ? [...others, changed] : others };
      });
    set(on);
    try {
      await MailServiceAPI.setEmailTag(id, changed, on);
    } catch (err) {
      set(!on);
      toast({ title: "That didn't work", description: errorMessage(err), tone: "error" });
    }
  };

  const handleSelect = (id: string) => {
    setSelectedId(id);
    setKept(emails.find((e) => e.id === id) ?? null);

    // Opening a message marks it read, optimistically; the rest of its
    // conversation is read once loaded (handleThreadLoaded)
    const email = emails.find((e) => e.id === id);
    if (email && readsItself(email) && hasUnread(email)) {
      setRead(id, true);
      if (!isRead(email)) {
        MailServiceAPI.markAsRead(id)
          .then(notifyUnreadChanged)
          .catch((err) => {
            setRead(id, false);
            console.error(err);
          });
      }
    }
  };

  const handleToggleRead = async (id: string, read: boolean) => {
    setRead(id, read);
    // Leave a message marked unread closed, or reopening it would read it again
    if (!read && selectedId === id) setSelectedId(null);

    try {
      const row = emails.find((e) => e.id === id);
      if (read && row && (row.thread_unread ?? 0) > 0) {
        // The whole conversation
        const all = await MailServiceAPI.getThread(id);
        await Promise.all(
          all.filter((m) => m.id === id || (!isRead(m) && readsItself(m))).map((m) => MailServiceAPI.markAsRead(m.id))
        );
      } else {
        await (read ? MailServiceAPI.markAsRead(id) : MailServiceAPI.markAsUnread(id));
      }
      notifyUnreadChanged();
    } catch (err) {
      setRead(id, !read);
      toast({ title: "That didn't work", description: errorMessage(err), tone: "error" });
    }
  };

  const handleAction = async (id: string, action: EmailAction) => {
    if (action === "destroy") {
      const ok = await confirm({
        title: "Delete this message forever?",
        description: "The message and its stored file are removed from the server. This can't be undone.",
        confirmLabel: "Delete forever",
        destructive: true,
      });
      if (!ok) return;
    }

    // Favorites and tags show a message wherever it is filed, so there it
    // only leaves the list for the trash
    const leaves = !gathered || action === "delete" || action === "destroy";

    // Optimistic update
    if (leaves) {
      setEmails((list) => list.filter((e) => e.id !== id));
      setTotal((t) => Math.max(0, t - 1));
      if (selectedId === id) setSelectedId(null);
    }

    const row = emails.find((e) => e.id === id) ?? (kept?.id === id ? kept : undefined);
    try {
      // A conversation's row moves every message it stands for
      const ids = row ? await membersHere(row) : [id];
      await Promise.all(
        ids.map((m) => {
          if (action === "archive") return MailServiceAPI.archiveEmail(m);
          if (action === "delete") return MailServiceAPI.deleteEmail(m);
          if (action === "restore") return MailServiceAPI.restoreEmail(m);
          if (action === "destroy") return MailServiceAPI.deleteEmailPermanently(m);
          if (action === "spam") return MailServiceAPI.fileEmail(m, "spam");
          return MailServiceAPI.fileEmail(m, "inbox");
        })
      );
      toast({ title: confirmations[action] });
      notifyUnreadChanged();
      if (!leaves) reload(true); // Its folder changed; show where it is now
    } catch (err) {
      toast({ title: "That didn't work", description: errorMessage(err), tone: "error" });
      reload(true); // Revert
    }
  };

  const selectedEmail = emails.find((e) => e.id === selectedId) ?? (kept?.id === selectedId ? kept : undefined);
  // What the reader can do with a message depends on the folder it is in
  const openFolder: Folder = !gathered ? view : selectedEmail ? folderOf(selectedEmail) : "inbox";

  const goTo = (nextOffset: number) => setPage({ key: listKey, offset: nextOffset });

  return (
    <div className="flex h-full">
      {/* Message list */}
      <section
        className={cn(
          "flex w-full min-w-0 flex-col md:w-[340px] md:shrink-0 md:border-r lg:w-[384px]",
          selectedId && "hidden md:flex"
        )}
      >
        <header className="shrink-0 space-y-2.5 px-4 pb-2 pt-2.5">
          <div className="flex h-7 items-center justify-between gap-2">
            <div className="flex min-w-0 items-baseline gap-2">
              <h1 className="flex min-w-0 items-center gap-2 text-[15px] font-semibold">
                {tag && <TagDot color={tag.color} className="h-2.5 w-2.5" />}
                <span className="truncate">{tag?.name ?? titles[view]}</span>
              </h1>
              {currentDomain && (
                <span className="truncate text-[13px] text-muted-foreground">{currentDomain.name}</span>
              )}
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              {canFilterUnread && (
                <div className={segmentTrack} role="group" aria-label="Show">
                  {[
                    { label: "All", on: false },
                    { label: "Unread", on: true },
                  ].map(({ label, on }) => (
                    <button
                      key={label}
                      type="button"
                      onClick={() => setUnreadOnly(on)}
                      aria-pressed={unreadOnly === on}
                      className={segmentItem(unreadOnly === on)}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              )}
              <Button variant="ghost" size="icon-sm" onClick={() => reload()} aria-label="Refresh" title="Refresh">
                <RefreshCw className={cn("!size-3.5", loading && "animate-spin")} />
              </Button>
            </div>
          </div>
          {address && (
            <div className="flex h-8 items-center justify-between gap-2 rounded-md bg-muted px-2.5 text-[13px]">
              <span className="truncate">
                Showing <span className="font-medium">{address}</span>
              </span>
              <button type="button" onClick={() => setCurrentInbox(null)} className="shrink-0 text-xs text-muted-foreground hover:text-foreground">
                All of {currentDomain?.name ?? "this domain"}
              </button>
            </div>
          )}
          {owner && (
            <div className="flex h-8 items-center justify-between gap-2 rounded-md bg-muted px-2.5 text-[13px]">
              <span className="truncate">
                Showing mail for <span className="font-medium">{ownerName}</span>
              </span>
              <button type="button" onClick={clearOwner} className="shrink-0 text-xs text-muted-foreground hover:text-foreground">
                Show all
              </button>
            </div>
          )}
          <form onSubmit={submitSearch} className="relative">
            <Input
              startIcon={Search}
              placeholder="Search mail"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="pr-8"
              aria-label="Search mail"
            />
            {search && (
              <button
                type="button"
                onClick={clearSearch}
                aria-label="Clear search"
                className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}
          </form>
        </header>

        <div className="min-h-0 flex-1 overflow-y-auto">
          {error ? (
            <div className="m-4 rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-[13px] text-destructive">
              Couldn&apos;t load messages: {error}
            </div>
          ) : tagGone ? (
            <EmptyState
              icon={Tags}
              title="This tag isn't here any more"
              description="It was deleted, or the link is out of date. Your tags are listed in the sidebar."
            />
          ) : (
            <EmailList
              emails={emails}
              folder={view}
              loading={loading}
              searchTerm={query}
              unreadOnly={unreadOnly}
              selectedId={selectedId}
              onSelect={handleSelect}
              onToggleFavorite={handleToggleFavorite}
            />
          )}
        </div>

        <footer className="flex h-10 shrink-0 items-center justify-between border-t pl-4 pr-2 text-xs text-muted-foreground">
          <span className="tabular-nums">
            {total === 0
              ? "No messages"
              : `${formatNumber(offset + 1)}–${formatNumber(Math.min(offset + PAGE_SIZE, total))} of ${formatNumber(total)}`}
          </span>
          <div className="flex gap-0.5">
            <Button variant="ghost" size="icon-sm" disabled={offset === 0} onClick={() => goTo(Math.max(0, offset - PAGE_SIZE))} aria-label="Newer">
              <ChevronLeft />
            </Button>
            <Button variant="ghost" size="icon-sm" disabled={offset + PAGE_SIZE >= total} onClick={() => goTo(offset + PAGE_SIZE)} aria-label="Older">
              <ChevronRight />
            </Button>
          </div>
        </footer>
      </section>

      {/* Reading pane */}
      <section className={cn("min-w-0 flex-1", !selectedId && "hidden md:block")}>
        <ReadingPane
          emailId={selectedId}
          folder={openFolder}
          read={selectedEmail ? isRead(selectedEmail) : true}
          favorite={selectedEmail?.favorite}
          tags={selectedEmail?.tags ?? undefined}
          onClose={() => setSelectedId(null)}
          onAction={handleAction}
          onToggleRead={handleToggleRead}
          onToggleFavorite={handleToggleFavorite}
          onToggleTag={handleToggleTag}
          onThreadLoaded={handleThreadLoaded}
        />
      </section>
    </div>
  );
}
