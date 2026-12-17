package main

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Router takes arriving messages, asks the classifier for their topic, tags
// them in MailService and hands them to the topic's agent
type Router struct {
	cfg     *Config
	mail    *MailService
	classes Classifier
	handoff *Handoff
	state   *State
	log     *slog.Logger
	wake    chan struct{}
	now     func() time.Time
}

// retryAfter is how long a failed message waits before each next try; after
// the last it is given up
var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

func NewRouter(cfg *Config, mail *MailService, c Classifier, h *Handoff, st *State, log *slog.Logger) *Router {
	return &Router{cfg: cfg, mail: mail, classes: c, handoff: h, state: st, log: log, wake: make(chan struct{}, 1), now: time.Now}
}

// Enqueue adds a message to route, unless it was already routed or is
// waiting. Mail filed in a folder the router doesn't cover is skipped.
// The state is saved before Enqueue returns.
func (r *Router) Enqueue(emailID, mailbox, folder string) error {
	if folder != "" && !contains(r.cfg.Folders, folder) {
		return nil
	}
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	if _, done := r.state.Done[emailID]; done {
		return nil
	}
	for _, j := range r.state.Pending {
		if j.EmailID == emailID {
			return nil
		}
	}
	r.state.Pending = append(r.state.Pending, &Job{EmailID: emailID, Mailbox: mailbox, NextAt: r.now()})
	if err := r.state.save(); err != nil {
		return err
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
	return nil
}

// Run routes waiting messages until ctx ends
func (r *Router) Run(ctx context.Context) {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		r.RunDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-r.wake:
		}
	}
}

// RunDue routes every waiting message whose time has come, one at a time
func (r *Router) RunDue(ctx context.Context) {
	for ctx.Err() == nil {
		job := r.nextDue()
		if job == nil {
			return
		}
		err := r.route(ctx, job)
		r.finish(job, err)
	}
}

func (r *Router) nextDue() *Job {
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	now := r.now()
	for _, j := range r.state.Pending {
		if !j.NextAt.After(now) {
			// Copy, so route works without the lock
			c := *j
			return &c
		}
	}
	return nil
}

// route does one attempt. What succeeded (the classification, the tag) is
// kept on the job, so a retry picks up where it stopped.
func (r *Router) route(ctx context.Context, job *Job) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	content, err := r.mail.Content(ctx, job.EmailID)
	if err != nil {
		return err
	}
	if job.Result == nil {
		res, err := r.classes.Classify(ctx, job.Mailbox, content)
		if err != nil {
			return err
		}
		if res.Topic != OtherTopic && res.Confidence < r.cfg.MinConfidence {
			r.log.Info("topic below min_confidence, treated as other", "email_id", job.EmailID, "topic", res.Topic, "confidence", res.Confidence)
			res.Topic, res.Details = OtherTopic, map[string]string{}
		}
		job.Result = res
		r.saveJob(job)
	}
	topic, ok := r.cfg.Topic(job.Result.Topic)
	if !ok {
		return nil // other: nothing to hand over
	}
	if !job.Tagged && topic.Tag != "-" {
		if err := r.mail.Tag(ctx, job.EmailID, topic.Tag, topic.TagColor); err != nil {
			return err
		}
		job.Tagged = true
		r.saveJob(job)
	}
	if topic.Agent.URL != "" {
		if err := r.handoff.Send(ctx, topic, job, content); err != nil {
			return err
		}
	}
	return nil
}

// saveJob stores what an attempt has done so far
func (r *Router) saveJob(job *Job) {
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	for i, j := range r.state.Pending {
		if j.EmailID == job.EmailID {
			c := *job
			r.state.Pending[i] = &c
		}
	}
	if err := r.state.save(); err != nil {
		r.log.Error("failed to save state", "error", err)
	}
}

func (r *Router) finish(job *Job, err error) {
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	idx := -1
	for i, j := range r.state.Pending {
		if j.EmailID == job.EmailID {
			idx = i
		}
	}
	if idx < 0 {
		return
	}
	cur := job
	done := func(d DoneEntry) {
		r.state.Pending = append(r.state.Pending[:idx], r.state.Pending[idx+1:]...)
		r.state.Done[job.EmailID] = d
	}
	switch {
	case err == nil:
		done(DoneEntry{Topic: cur.Result.Topic, At: r.now()})
		r.log.Info("routed", "email_id", job.EmailID, "topic", cur.Result.Topic, "confidence", cur.Result.Confidence)
	case errors.Is(err, ErrNotFound):
		// Deleted, or not this token's account's mail: nothing to retry
		done(DoneEntry{At: r.now(), Error: "message not found"})
		r.log.Warn("message not found; skipped", "email_id", job.EmailID)
	case cur.Attempts >= len(retryAfter):
		done(DoneEntry{At: r.now(), Error: err.Error()})
		r.log.Error("routing gave up", "email_id", job.EmailID, "attempts", cur.Attempts+1, "error", err)
	default:
		c := *cur
		c.LastErr = err.Error()
		c.NextAt = r.now().Add(retryAfter[c.Attempts])
		c.Attempts++
		r.state.Pending[idx] = &c
		r.log.Warn("routing failed; will retry", "email_id", job.EmailID, "attempt", c.Attempts, "retry_at", c.NextAt.Format(time.RFC3339), "error", err)
	}
	if err := r.state.save(); err != nil {
		r.log.Error("failed to save state", "error", err)
	}
}

// Poll lists the covered folders and queues messages newer than the last
// poll. The first poll only marks where to start, unless since was set.
func (r *Router) Poll(ctx context.Context) error {
	r.state.mu.Lock()
	since := r.state.Since
	r.state.mu.Unlock()
	newest := since
	if since.IsZero() {
		newest = r.now()
	}
	for _, folder := range r.cfg.Folders {
		list, err := r.mail.List(ctx, folder, 100)
		if err != nil {
			return err
		}
		for _, e := range list {
			// A little before the mark too, for mail stored out of order;
			// what was already routed is skipped by Enqueue
			if since.IsZero() || e.ReceivedAt.Before(since.Add(-pollOverlap)) {
				continue
			}
			if err := r.Enqueue(e.ID, e.Mailbox, ""); err != nil {
				return err
			}
			if e.ReceivedAt.After(newest) {
				newest = e.ReceivedAt
			}
		}
	}
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	r.state.Since = newest
	return r.state.save()
}

// pollOverlap is how far before the last mark each poll looks again
const pollOverlap = 10 * time.Minute

// RunPoll polls every interval until ctx ends
func (r *Router) RunPoll(ctx context.Context, every time.Duration) {
	for {
		if err := r.Poll(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("poll failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}
