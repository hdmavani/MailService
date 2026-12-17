package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// WebhookHandler takes MailService's email.received events. It only queues
// the message and answers at once: MailService waits 15 seconds at most,
// and asking Claude can take longer.
func WebhookHandler(r *Router, secret string, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("POST /webhook", func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(io.LimitReader(req.Body, 1<<20+1))
		if err != nil || len(body) > 1<<20 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ts := req.Header.Get("X-MailService-Timestamp")
		sig := req.Header.Get("X-MailService-Signature")
		if !Verify(secret, ts, sig, body, r.now()) {
			log.Warn("webhook with a bad or old signature rejected", "remote", req.RemoteAddr)
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		var ev struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Data struct {
				EmailID string `json:"email_id"`
				Mailbox string `json:"mailbox"`
				Folder  string `json:"folder"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &ev); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		switch ev.Type {
		case "ping":
			log.Info("webhook test received")
			w.WriteHeader(http.StatusOK)
			return
		case "email.received":
		default:
			w.WriteHeader(http.StatusOK) // a newer event type: nothing to do
			return
		}
		if ev.Data.EmailID == "" {
			http.Error(w, "no email_id", http.StatusBadRequest)
			return
		}
		r.state.mu.Lock()
		_, seen := r.state.Deliveries[ev.ID]
		r.state.mu.Unlock()
		if seen {
			w.WriteHeader(http.StatusOK)
			return
		}
		if err := r.Enqueue(ev.Data.EmailID, ev.Data.Mailbox, ev.Data.Folder); err != nil {
			log.Error("failed to queue message", "email_id", ev.Data.EmailID, "error", err)
			http.Error(w, "could not queue", http.StatusInternalServerError) // MailService retries
			return
		}
		r.state.mu.Lock()
		r.state.Deliveries[ev.ID] = time.Now()
		err = r.state.save()
		r.state.mu.Unlock()
		if err != nil {
			log.Error("failed to save state", "error", err)
		}
		w.WriteHeader(http.StatusAccepted)
	})
	return mux
}
