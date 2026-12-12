package http

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"
)

// statsDays is how many days the daily mail counts cover
const statsDays = 30

// Stats is the admin overview of the server (GET /api/admin/stats)
type Stats struct {
	Accounts struct {
		Total     int `json:"total"`
		Active    int `json:"active"`
		Suspended int `json:"suspended"`
		Admins    int `json:"admins"`
	} `json:"accounts"`
	Domains   int `json:"domains"`
	Addresses int `json:"addresses"`
	Messages  struct {
		Total    int   `json:"total"`
		Received int   `json:"received"` // mail that arrived (inbound, imported, from colleagues)
		Sent     int   `json:"sent"`
		Bytes    int64 `json:"bytes"` // the stored .eml files
	} `json:"messages"`
	// The last statsDays days, oldest first, every day listed (UTC)
	PerDay []DayCount `json:"per_day"`
	// Every domain that holds mail or is configured, most mail first
	PerDomain []DomainCount `json:"per_domain"`
	Disk      DiskUsage     `json:"disk"`
}

// DayCount is one day's mail
type DayCount struct {
	Date     string `json:"date"` // YYYY-MM-DD
	Received int    `json:"received"`
	Sent     int    `json:"sent"`
}

// DomainCount is one domain's share
type DomainCount struct {
	Domain    string `json:"domain"`
	Messages  int    `json:"messages"`
	Bytes     int64  `json:"bytes"`
	Addresses int    `json:"addresses"`
}

// DiskUsage is what the server's storage holds; FreeBytes and TotalBytes
// are 0 where the system can't tell
type DiskUsage struct {
	MailBytes     int64  `json:"mail_bytes"`
	DatabaseBytes int64  `json:"database_bytes"`
	FreeBytes     uint64 `json:"free_bytes"`
	TotalBytes    uint64 `json:"total_bytes"`
}

// GET /api/admin/stats (admin, session only). Counts only: no addresses,
// subjects or senders of anyone's mail.
func (s *Server) handleAdminStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.stats(r.Context(), time.Now().UTC())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "failed to gather statistics", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, st)
}

func (s *Server) stats(ctx context.Context, now time.Time) (*Stats, error) {
	db := s.emailRepo.DB()
	st := &Stats{PerDay: []DayCount{}, PerDomain: []DomainCount{}}

	if err := db.QueryRowContext(ctx, `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'suspended' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN role = 'admin' THEN 1 ELSE 0 END), 0) FROM users`).
		Scan(&st.Accounts.Total, &st.Accounts.Active, &st.Accounts.Suspended, &st.Accounts.Admins); err != nil {
		return nil, err
	}
	if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM domains), (SELECT COUNT(*) FROM mailboxes)`).
		Scan(&st.Domains, &st.Addresses); err != nil {
		return nil, err
	}
	// Drafts are neither received nor sent, but they are stored
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN mailbox NOT IN ('sent', 'drafts') THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN mailbox = 'sent' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(size_bytes), 0) FROM emails`).
		Scan(&st.Messages.Total, &st.Messages.Received, &st.Messages.Sent, &st.Messages.Bytes); err != nil {
		return nil, err
	}

	first := now.AddDate(0, 0, -(statsDays - 1)).Format("2006-01-02")
	byDay := map[string]*DayCount{}
	for i := 0; i < statsDays; i++ {
		d := now.AddDate(0, 0, -(statsDays-1)+i).Format("2006-01-02")
		st.PerDay = append(st.PerDay, DayCount{Date: d})
	}
	for i := range st.PerDay {
		byDay[st.PerDay[i].Date] = &st.PerDay[i]
	}
	rows, err := db.QueryContext(ctx, `SELECT SUBSTR(CAST(received_at AS TEXT), 1, 10) AS day,
		SUM(CASE WHEN mailbox NOT IN ('sent', 'drafts') THEN 1 ELSE 0 END),
		SUM(CASE WHEN mailbox = 'sent' THEN 1 ELSE 0 END)
		FROM emails WHERE received_at >= ? GROUP BY day`, first)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day string
		var rec, sent int
		if err := rows.Scan(&day, &rec, &sent); err != nil {
			rows.Close()
			return nil, err
		}
		if d := byDay[day]; d != nil {
			d.Received, d.Sent = rec, sent
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = db.QueryContext(ctx, `SELECT d, SUM(n), SUM(b), SUM(a) FROM (
		SELECT LOWER(domain) AS d, COUNT(*) AS n, COALESCE(SUM(size_bytes), 0) AS b, 0 AS a FROM emails WHERE domain != '' GROUP BY LOWER(domain)
		UNION ALL SELECT LOWER(name), 0, 0, 0 FROM domains
		UNION ALL SELECT LOWER(SUBSTR(address, INSTR(address, '@') + 1)), 0, 0, COUNT(*) FROM mailboxes GROUP BY 1
	) GROUP BY d ORDER BY SUM(n) DESC, d`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var dc DomainCount
		if err := rows.Scan(&dc.Domain, &dc.Messages, &dc.Bytes, &dc.Addresses); err != nil {
			rows.Close()
			return nil, err
		}
		st.PerDomain = append(st.PerDomain, dc)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	st.Disk.MailBytes = st.Messages.Bytes
	if path := databasePath(s.config.Database.DSN); path != "" {
		for _, p := range []string{path, path + "-wal"} {
			if fi, err := os.Stat(p); err == nil {
				st.Disk.DatabaseBytes += fi.Size()
			}
		}
	}
	st.Disk.FreeBytes, st.Disk.TotalBytes = diskSpace(s.config.Storage.Root)
	return st, nil
}

// databasePath is the SQLite file a DSN names ("" for an in-memory one)
func databasePath(dsn string) string {
	path := strings.TrimPrefix(dsn, "file:")
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if path == ":memory:" {
		return ""
	}
	return path
}
