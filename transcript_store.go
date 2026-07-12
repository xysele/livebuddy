package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type TranscriptStore struct {
	mu       sync.Mutex
	path     string
	sessions []TranscriptSession
}

func NewTranscriptStore() (*TranscriptStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir = filepath.Join(dir, "LiveBuddy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	store := &TranscriptStore{path: filepath.Join(dir, "transcripts.json")}
	data, err := os.ReadFile(store.path)
	if err == nil {
		if err := json.Unmarshal(data, &store.sessions); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return store, nil
}

func (s *TranscriptStore) List() []TranscriptSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]TranscriptSession, len(s.sessions))
	for i := range s.sessions {
		result[i] = cloneTranscript(s.sessions[i])
	}
	sort.Slice(result, func(i, j int) bool { return result[i].StartedAt.After(result[j].StartedAt) })
	return result
}

func (s *TranscriptStore) Upsert(session TranscriptSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.sessions {
		if s.sessions[i].ID == session.ID {
			s.sessions[i] = cloneTranscript(session)
			return s.saveLocked()
		}
	}
	s.sessions = append(s.sessions, cloneTranscript(session))
	return s.saveLocked()
}

func (s *TranscriptStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.sessions {
		if s.sessions[i].ID == id {
			s.sessions = append(s.sessions[:i], s.sessions[i+1:]...)
			break
		}
	}
	return s.saveLocked()
}

func (s *TranscriptStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = nil
	return s.saveLocked()
}

func (s *TranscriptStore) saveLocked() error {
	data, err := json.MarshalIndent(s.sessions, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func cloneTranscript(session TranscriptSession) TranscriptSession {
	result := session
	result.Lines = append([]TranscriptLine(nil), session.Lines...)
	return result
}
