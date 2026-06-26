package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Manager handles session CRUD, listing, and searching.
type Manager struct {
	Dir string
}

// NewManager creates a session manager that stores sessions in the given directory.
func NewManager(dir string) *Manager {
	return &Manager{Dir: dir}
}

// Create creates a new session with the given model and provider.
func (m *Manager) Create(model, provider string, name string) *Session {
	s := NewSession(model, provider)
	if name != "" {
		s.Name = name
	}

	// Derive file path: ~/.cog/sessions/{id}.jsonl
	s.FilePath = filepath.Join(m.Dir, s.ID+".jsonl")
	return s
}

// Save persists a session to disk.
func (m *Manager) Save(s *Session) error {
	return s.Save()
}

// Load loads a session from a file path or session ID.
func (m *Manager) Load(idOrPath string) (*Session, error) {
	path := idOrPath

	// If it's just an ID, look in the sessions directory
	if !filepath.IsAbs(path) && !strings.Contains(path, "/") && !strings.Contains(path, string(filepath.Separator)) {
		path = filepath.Join(m.Dir, idOrPath+".jsonl")
	}

	// Try with .jsonl suffix
	if !strings.HasSuffix(path, ".jsonl") {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			path = path + ".jsonl"
		}
	}

	s, err := LoadSession(path)
	if err != nil {
		return nil, err
	}

	// Update file path to the resolved location
	s.FilePath = path
	return s, nil
}

// List returns all available sessions sorted by modification time (newest first).
func (m *Manager) List() ([]SessionInfo, error) {
	entries, err := os.ReadDir(m.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}

	var sessions []SessionInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}

		info, err := e.Info()
		if err != nil {
			continue
		}

		id := strings.TrimSuffix(e.Name(), ".jsonl")
		sessions = append(sessions, SessionInfo{
			ID:        id,
			Path:      filepath.Join(m.Dir, e.Name()),
			Modified:  info.ModTime(),
			Size:      info.Size(),
		})

		// Try to read the session name from the file header
		s, err := LoadSession(filepath.Join(m.Dir, e.Name()))
		if err == nil && s.Name != "" {
			sessions[len(sessions)-1].Name = s.Name
		}
	}

	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Modified.After(sessions[j].Modified)
	})

	return sessions, nil
}

// SessionInfo summarizes a saved session.
type SessionInfo struct {
	ID       string    `json:"id"`
	Name     string    `json:"name,omitempty"`
	Path     string    `json:"path"`
	Modified time.Time `json:"modified"`
	Size     int64     `json:"size"`
}

// Delete removes a session file.
func (m *Manager) Delete(id string) error {
	path := filepath.Join(m.Dir, id+".jsonl")
	return os.Remove(path)
}

// MostRecent returns the most recently modified session.
func (m *Manager) MostRecent() (*Session, error) {
	sessions, err := m.List()
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, fmt.Errorf("no sessions found")
	}
	return m.Load(sessions[0].ID)
}


