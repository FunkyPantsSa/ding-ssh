package recording

import (
	"errors"
	"os"
	"slices"
	"strings"
	"time"
)

type Filter struct {
	IDs             []string `json:"ids"`
	Name            string   `json:"name"`
	From            string   `json:"from"`
	To              string   `json:"to"`
	Format          string   `json:"format"`
	Status          string   `json:"status"`
	AllowIncomplete bool     `json:"allowIncomplete"`
}

type Skipped struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type Preview struct {
	Token   string    `json:"token"`
	Entries []Entry   `json:"entries"`
	Bytes   int64     `json:"bytes"`
	Skipped []Skipped `json:"skipped"`
}

type CleanupResult struct {
	Deleted int       `json:"deleted"`
	Bytes   int64     `json:"bytes"`
	Failed  []Skipped `json:"failed"`
}

type cleanupPlan struct {
	until           time.Time
	entries         []*libraryEntry
	allowIncomplete bool
}

func (f Filter) matches(e *libraryEntry) bool {
	if len(f.IDs) > 0 && !slices.Contains(f.IDs, e.ID) {
		return false
	}
	if f.Name != "" && !strings.Contains(strings.ToLower(e.Name), strings.ToLower(f.Name)) {
		return false
	}
	if f.Format != "" && e.Format != f.Format || f.Status != "" && e.Status != f.Status {
		return false
	}
	if f.From != "" || f.To != "" {
		for _, date := range e.Dates {
			if (f.From == "" || date >= f.From) && (f.To == "" || date <= f.To) {
				return true
			}
		}
		return false
	}
	return true
}

func (s *Service) canCleanLocked(e *libraryEntry, allowIncomplete bool) string {
	if s.active[e.ID] != nil {
		return "recording"
	}
	for _, p := range s.players {
		if p.id == e.ID {
			return "playing"
		}
	}
	if s.config.Protected[e.ID] {
		return "protected"
	}
	if !e.Imported && !e.owned {
		return "unregistered"
	}
	if e.Status == "incomplete" && !allowIncomplete {
		return "incomplete"
	}
	return ""
}

func (s *Service) Preview(filter Filter, autoDays, autoLimit int) (Preview, error) {
	s.op.Lock()
	defer s.op.Unlock()
	index, lib, err := s.library()
	if err != nil {
		return Preview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed {
		return Preview{}, ErrLocked
	}
	now := time.Now()
	for id, plan := range s.plans {
		if now.After(plan.until) {
			delete(s.plans, id)
		}
	}
	if len(s.plans) >= 8 {
		clear(s.plans)
	}
	preview := Preview{Token: randomID(), Entries: []Entry{}, Skipped: []Skipped{}}
	plan := cleanupPlan{until: now.Add(2 * time.Minute), allowIncomplete: filter.AllowIncomplete}
	entries := lib.Entries
	automatic := autoDays > 0 && autoLimit > 0
	if automatic {
		if autoDays > 36500 || autoLimit > 100000 {
			return Preview{}, ErrFormat
		}
		slices.Reverse(entries)
		slices.SortStableFunc(entries, func(a, b Entry) int {
			if a.Ended < b.Ended {
				return -1
			}
			if a.Ended > b.Ended {
				return 1
			}
			return 0
		})
	}
	used := lib.Bytes
	for _, view := range entries {
		e := index[view.ID]
		if !filter.matches(e) || (automatic && (e.Imported || (e.Ended >= now.AddDate(0, 0, -autoDays).UnixMilli() && used <= int64(autoLimit)<<30))) {
			continue
		}
		if reason := s.canCleanLocked(e, plan.allowIncomplete); reason != "" {
			preview.Skipped = append(preview.Skipped, Skipped{ID: e.ID, Reason: reason})
			continue
		}
		preview.Entries = append(preview.Entries, view)
		plan.entries = append(plan.entries, e)
		if !e.Imported {
			preview.Bytes += e.Bytes
			used -= e.Bytes
		}
	}
	s.plans[preview.Token] = plan
	return preview, nil
}

func (s *Service) Delete(token string) (CleanupResult, error) {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	plan, ok := s.plans[token]
	delete(s.plans, token)
	locked := s.locked || s.closed
	s.mu.Unlock()
	if locked {
		return CleanupResult{}, ErrLocked
	}
	if !ok || time.Now().After(plan.until) {
		return CleanupResult{}, errors.New("清理预览已过期")
	}
	out := CleanupResult{Failed: []Skipped{}}
	for _, e := range plan.entries {
		s.mu.Lock()
		reason := s.canCleanLocked(e, plan.allowIncomplete)
		if s.locked || s.closed {
			reason = "locked"
		}
		if reason != "" {
			s.mu.Unlock()
			out.Failed = append(out.Failed, Skipped{ID: e.ID, Reason: reason})
			continue
		}
		if e.Imported {
			delete(s.imported, e.ID)
			delete(s.importedNames, e.ID)
			s.mu.Unlock()
			out.Deleted++
			continue
		}
		s.mu.Unlock()
		released, err := deleteEntry(e)
		out.Bytes += released
		if err == nil {
			out.Deleted++
		} else {
			out.Failed = append(out.Failed, Skipped{ID: e.ID, Reason: "changed"})
		}
	}
	return out, nil
}

func deleteEntry(e *libraryEntry) (int64, error) {
	root, err := openManagedRoot(e.Directory)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	for _, f := range e.files {
		if f.root != e.Directory || checkParents(root, f.path) != nil {
			return 0, ErrFormat
		}
		info, err := root.Lstat(f.path)
		if err != nil {
			return 0, err
		}
		if !info.Mode().IsRegular() || !os.SameFile(info, f.identity) || info.Size() != f.identity.Size() || !info.ModTime().Equal(f.identity.ModTime()) {
			return 0, ErrFormat
		}
	}
	var out int64
	var failed error
	// Remove the ownership marker last so a partial deletion can be retried.
	for _, f := range e.files {
		if strings.HasSuffix(f.path, ".owned") {
			continue
		}
		if err := root.Remove(f.path); err != nil {
			failed = errors.Join(failed, err)
		} else {
			out += f.identity.Size()
		}
	}
	if failed == nil {
		for _, f := range e.files {
			if strings.HasSuffix(f.path, ".owned") {
				failed = errors.Join(failed, root.Remove(f.path))
			}
		}
	}
	return out, failed
}

func (s *Service) Protect(id string, enabled bool) error {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	if s.locked || s.closed {
		s.mu.Unlock()
		return ErrLocked
	}
	cfg := s.config
	s.mu.Unlock()
	if !idPattern.MatchString(id) {
		return ErrFormat
	}
	all := make(map[string]bool, len(cfg.Protected)+1)
	for key, val := range cfg.Protected {
		all[key] = val
	}
	if enabled {
		all[id] = true
	} else {
		delete(all, id)
	}
	cfg.Protected = all
	if err := s.persist(cfg); err != nil {
		return err
	}
	s.mu.Lock()
	s.config.Protected = cfg.Protected
	s.mu.Unlock()
	return nil
}

func (s *Service) autoCleanup() {
	s.mu.Lock()
	cfg := s.config.Config
	locked := s.locked || s.closed
	s.mu.Unlock()
	if locked || !cfg.Auto {
		return
	}
	preview, err := s.Preview(Filter{}, cfg.Days, cfg.LimitGiB)
	if err == nil && len(preview.Entries) > 0 {
		_, _ = s.Delete(preview.Token)
	}
}
