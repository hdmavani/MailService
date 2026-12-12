package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/hdmavani/MailService/internal/email"
)

// New mail reaches open dashboards at once over Server-Sent Events
// (GET /api/events). An event says only that something arrived and in which
// folder, never who sent it or what it says: the dashboard then reloads
// through the usual API, which applies the usual visibility. The dashboard
// still checks every 30 s, so a lost stream only delays mail, as before.
const (
	// Streams an account may hold open at once (tabs, devices)
	maxStreamsPerUser = 8
	// A ping keeps proxies from closing a quiet stream
	streamPing = 25 * time.Second
	// A stream is closed after this long and the browser opens a new one,
	// so a signed-out or suspended account doesn't keep listening
	streamLifetime = 30 * time.Minute
)

// eventHub hands arrival notices to the streams that may hear them
type eventHub struct {
	mu      sync.Mutex
	clients map[*streamClient]struct{}
	perUser map[string]int
	closed  bool
	done    chan struct{}
}

type streamClient struct {
	userID string
	admin  bool // admins read every message, so hear of all of them
	events chan string
}

func newEventHub() *eventHub {
	return &eventHub{clients: map[*streamClient]struct{}{}, perUser: map[string]int{}, done: make(chan struct{})}
}

// join adds a stream; false when the account has too many open or the
// server is shutting down
func (h *eventHub) join(c *streamClient) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.perUser[c.userID] >= maxStreamsPerUser {
		return false
	}
	h.clients[c] = struct{}{}
	h.perUser[c.userID]++
	return true
}

func (h *eventHub) leave(c *streamClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	if h.perUser[c.userID]--; h.perUser[c.userID] <= 0 {
		delete(h.perUser, c.userID)
	}
}

// close ends every stream, for shutdown
func (h *eventHub) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.done)
	}
}

// mailArrived tells the streams of whoever reads e: its owner, and every
// admin. A stream that is behind skips the notice; one pending reload covers
// any number of arrivals.
func (h *eventHub) mailArrived(e *email.Email) {
	if h == nil {
		return
	}
	data, _ := json.Marshal(map[string]string{"folder": folderOf(e.Flags)})
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if !c.admin && (e.OwnerID == "" || c.userID != e.OwnerID) {
			continue
		}
		select {
		case c.events <- string(data):
		default:
		}
	}
}

// folderOf names the folder arriving mail was filed in
func folderOf(flags []string) string {
	folder := email.FolderInbox
	for _, f := range flags {
		switch f {
		case "deleted":
			return email.FolderTrash
		case email.FlagSpam:
			folder = email.FolderSpam
		case email.FlagPromotion:
			if folder == email.FolderInbox {
				folder = email.FolderPromotions
			}
		case "archived":
			if folder == email.FolderInbox {
				folder = email.FolderArchive
			}
		}
	}
	return folder
}

// GET /api/events: a Server-Sent Events stream of "mail" events, one when
// mail the account reads arrives. Session only.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	rc := http.NewResponseController(w)
	c := &streamClient{userID: u.ID, admin: u.IsAdmin(), events: make(chan string, 1)}
	if !s.events.join(c) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too many open streams", http.StatusTooManyRequests)
		return
	}
	defer s.events.leave(c)

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no") // nginx: pass each event on at once
	w.WriteHeader(http.StatusOK)

	send := func(msg string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(streamPing + 10*time.Second))
		if _, err := fmt.Fprint(w, msg); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	// The browser waits this long before reconnecting after the stream ends
	if !send("retry: 5000\n: connected\n\n") {
		return
	}

	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	end := time.NewTimer(streamLifetime)
	defer end.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.events.done:
			return
		case <-end.C:
			return
		case <-ping.C:
			if !send(": ping\n\n") {
				return
			}
		case data := <-c.events:
			if !send("event: mail\ndata: " + data + "\n\n") {
				return
			}
		}
	}
}
