package email

import (
	"errors"
	"time"
)

// ErrNotFound is returned when an email does not exist or is not visible to the caller
var ErrNotFound = errors.New("email not found")

// Folders a mailbox listing can show
const (
	FolderInbox   = "inbox"
	FolderSent    = "sent"
	FolderDrafts  = "drafts"
	FolderArchive = "archive"
	FolderTrash   = "trash"
	// Filed on arrival by internal/filter, or moved there by the reader
	FolderSpam       = "spam"
	FolderPromotions = "promotions"
	// Sent mail still waiting to go out (undo send, scheduled send)
	FolderScheduled = "scheduled"
	// Every folder except the trash, sent mail and drafts included. Favorites
	// and tags are looked up here, wherever the message was filed since.
	FolderAll = "all"
)

// Flags that file a message under Spam or Promotions (internal/filter sets
// them on arrival)
const (
	FlagSpam      = "spam"
	FlagPromotion = "promotion"
	// Outgoing mail waiting for its send time (send_at); see FolderScheduled
	FlagScheduled = "scheduled"
)

// Email represents an email message metadata
type Email struct {
	ID                string    `json:"id"`                  // UUID
	OwnerID           string    `json:"owner_id"`            // Account that reads this message; "" if no one holds the address
	Domain            string    `json:"domain"`              // Receiving domain
	Mailbox           string    `json:"mailbox"`             // Receiving mailbox (user@domain.com), or "sent"
	MessageID         string    `json:"message_id"`          // RFC-822 Message-ID
	UpstreamMessageID string    `json:"upstream_message_id"` // Provider ID (re_123, etc)
	Sender            string    `json:"sender"`              // From header
	Recipients        []string  `json:"recipients"`          // To/Cc headers
	Subject           string    `json:"subject"`             // Subject line
	ReceivedAt        time.Time `json:"received_at"`         // When email was received
	FilePath          string    `json:"file_path"`           // Relative path to .eml file
	SizeBytes         int64     `json:"size_bytes"`          // Email size in bytes
	Flags             []string  `json:"flags"`               // ["read", "archived", "deleted"]
	CreatedAt         time.Time `json:"created_at"`          // Database record creation time
	// A sign-in or verification code found when it arrived (parser.FindCode)
	Code string `json:"code,omitempty"`

	// The marks of the account asking, never anyone else's (see Viewer)
	Favorite bool     `json:"favorite"` // The viewer starred it
	Tags     []string `json:"tags"`     // IDs of the viewer's tags on it

	// Its conversation (see Repository.AssignThread); "" until assigned
	ThreadID string `json:"thread_id"`
	// In threaded listings: messages in the conversation the viewer can
	// read, and how many of them are unread
	ThreadCount  int `json:"thread_count,omitempty"`
	ThreadUnread int `json:"thread_unread,omitempty"`
	// When a message waiting under "sent" goes out (FlagScheduled); zero
	// for everything else. Insert writes it; listings don't read it.
	SendAt time.Time `json:"-"`
	// Message-IDs from In-Reply-To and References, for Insert to thread it
	References []string `json:"-"`
}

// Viewer is who is asking for mail: one account, which sees only its own
// messages, or an admin, who sees every message on the server.
type Viewer struct {
	UserID string
	All    bool
}

// CanSee reports whether the viewer may read e
func (v Viewer) CanSee(e *Email) bool {
	return v.All || (v.UserID != "" && e.OwnerID == v.UserID)
}

// Filters for querying emails
type Filters struct {
	Viewer   Viewer // Required: whose mail may be returned
	OwnerID  string // Admins only: narrow the listing to one account's mail
	DomainID string // Filter by Domain UUID
	// One inbox: mail received at this address, or for sent and drafts,
	// sent from it. Lowercase.
	Address string
	Folder  string // inbox (default), sent, drafts, archive, trash, spam, promotions or all
	Query   string // Search query
	Unread  bool   // Only messages without the "read" flag
	// Only the viewer's favorites, or the messages carrying one of the
	// viewer's tags. Another account's tag ID matches nothing.
	Favorite bool
	TagID    string
	// Admins only: just the mail they read themselves, on their own addresses
	// or ones no one holds, leaving out other accounts' messages
	Personal bool
	// One row per conversation: its newest message in this listing, with
	// ThreadCount and ThreadUnread filled in
	Threads bool
}
