package http

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/email"
	"github.com/hdmavani/MailService/internal/mailbox"
	"github.com/hdmavani/MailService/internal/user"
)

// maxJSONBody caps the size of JSON request bodies
const maxJSONBody = 1 << 20

// decodeJSON reads a JSON request body into v, answering 400 on failure
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody)).Decode(v); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}

// currentUser returns the signed-in account set by the auth middleware
func (s *Server) currentUser(w http.ResponseWriter, r *http.Request) (*user.User, bool) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	}
	return u, ok
}

// viewerFor returns whose mail an account may read: admins read everything,
// everyone else only the mail of their own addresses
func viewerFor(u *user.User) email.Viewer {
	return email.Viewer{UserID: u.ID, All: u.IsAdmin()}
}

// mayUseAddress reports whether an account may send or save drafts as
// address. Admins may use any address on a configured domain; everyone else
// only the addresses assigned to them.
func (s *Server) mayUseAddress(ctx context.Context, u *user.User, address string) (bool, error) {
	if u.IsAdmin() {
		return true, nil
	}
	owner, err := s.mailboxRepo.OwnerOf(ctx, address)
	if err != nil {
		return false, err
	}
	return owner == u.ID, nil
}

// domainNames returns the distinct domains of a set of mailboxes
func domainNames(boxes []mailbox.Mailbox) []string {
	seen := map[string]bool{}
	var names []string
	for _, m := range boxes {
		if d := m.Domain(); d != "" && !seen[d] {
			seen[d] = true
			names = append(names, d)
		}
	}
	return names
}
