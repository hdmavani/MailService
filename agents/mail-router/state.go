package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// State is kept in a small JSON file so a restart neither loses waiting
// messages nor routes a message twice
type State struct {
	path string
	mu   sync.Mutex

	Since      time.Time            `json:"since"`      // polling: newest received_at seen
	Done       map[string]DoneEntry `json:"done"`       // by email ID
	Deliveries map[string]time.Time `json:"deliveries"` // webhook deliveries already taken
	Pending    []*Job               `json:"pending"`
}

type DoneEntry struct {
	Topic string    `json:"topic"` // "" when routing gave up
	At    time.Time `json:"at"`
	Error string    `json:"error,omitempty"`
}

// Job is a message waiting to be routed
type Job struct {
	EmailID  string    `json:"email_id"`
	Mailbox  string    `json:"mailbox"`
	Attempts int       `json:"attempts"`
	NextAt   time.Time `json:"next_at"`
	LastErr  string    `json:"last_error,omitempty"`
	Result   *Result   `json:"result,omitempty"` // kept so a failed handoff doesn't ask Claude again
	Tagged   bool      `json:"tagged,omitempty"`
}

// keepFor is how long finished messages and deliveries are remembered
const keepFor = 30 * 24 * time.Hour

func LoadState(path string) (*State, error) {
	s := &State{path: path, Done: map[string]DoneEntry{}, Deliveries: map[string]time.Time{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if s.Done == nil {
		s.Done = map[string]DoneEntry{}
	}
	if s.Deliveries == nil {
		s.Deliveries = map[string]time.Time{}
	}
	return s, nil
}

// save writes the file whole and renames it into place. Callers hold mu.
func (s *State) save() error {
	now := time.Now()
	for id, d := range s.Done {
		if now.Sub(d.At) > keepFor {
			delete(s.Done, id)
		}
	}
	for id, at := range s.Deliveries {
		if now.Sub(at) > keepFor {
			delete(s.Deliveries, id)
		}
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".mail-router-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
