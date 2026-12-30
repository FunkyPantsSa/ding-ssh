package sshx

import (
	"container/list"
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"ding-ssh/internal/models"
)

// Entries are immutable once published. In particular, a refresh never sorts or
// edits a slice already being marshalled to another window.
type DirCacheNode struct {
	Path      string             `json:"path"`
	Entries   []models.SFTPEntry `json:"entries"`
	UpdatedAt time.Time          `json:"updatedAt"`
}

type entryDiff struct {
	Added   []models.SFTPEntry `json:"added"`
	Removed []models.SFTPEntry `json:"removed"`
	Changed []models.SFTPEntry `json:"changed"`
}

type sftpCachePath struct {
	sessionID string
	path      string
}

// Pointer identity represents the current generation of a directory. Removing
// the slot invalidates even a first read, without retaining generation counters
// for every path/session ever opened.
type directorySlot struct {
	sftpCachePath
	owner   context.Context
	node    *DirCacheNode
	flight  *directoryRead
	element *list.Element
	bytes   int64
}

type directoryRead struct {
	done    chan struct{}
	entries []models.SFTPEntry
	diff    *entryDiff
	err     error
}

var errDirectoryInvalidated = errors.New("目录已变更，请刷新后重试")

// SFTPCacheManager bounds both the listing payload and the number of indices.
// The mutex never spans SFTP I/O, sorting, diffing, waiting or event delivery.
type SFTPCacheManager struct {
	mu              sync.Mutex
	slots           map[sftpCachePath]*directorySlot
	lru             list.List
	counts          map[string]int
	bytes, maxBytes int64
	maxPerSession   int
	ttl             time.Duration
	enabled         bool
}

func NewSFTPCacheManager() *SFTPCacheManager {
	return &SFTPCacheManager{
		ttl: 30 * time.Second, enabled: true,
		maxBytes: 32 << 20, maxPerSession: 64,
		slots: make(map[sftpCachePath]*directorySlot), counts: make(map[string]int),
	}
}

func normalizePath(p string) string {
	dir := path.Clean("/" + p)
	if dir != "/" {
		dir += "/"
	}
	return dir
}

func (c *SFTPCacheManager) keyForSession(id, dir string) *directorySlot {
	return c.keyForConnection(id, dir, nil)
}

func (c *SFTPCacheManager) keyForConnection(id, dir string, owner context.Context) *directorySlot {
	key := sftpCachePath{id, normalizePath(dir)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if slot := c.slots[key]; slot != nil {
		if slot.owner == owner {
			return slot
		}
		c.dropLocked(slot)
	}
	slot := &directorySlot{sftpCachePath: key, owner: owner}
	c.slots[key] = slot
	return slot
}

func (c *SFTPCacheManager) Get(dir string) (*DirCacheNode, bool) {
	return c.GetForSession("", dir)
}

func (c *SFTPCacheManager) GetForSession(id, dir string) (*DirCacheNode, bool) {
	key := sftpCachePath{id, normalizePath(dir)}
	c.mu.Lock()
	defer c.mu.Unlock()
	slot := c.slots[key]
	if slot == nil || slot.node == nil {
		return nil, false
	}
	c.lru.MoveToFront(slot.element)
	return slot.node, true
}

func (c *SFTPCacheManager) Has(dir string) bool { return c.HasForSession("", dir) }

func (c *SFTPCacheManager) HasForSession(id, dir string) bool {
	_, ok := c.GetForSession(id, dir)
	return ok
}

func (c *SFTPCacheManager) Set(dir string, entries []models.SFTPEntry) {
	c.SetForSession("", dir, entries)
}

func (c *SFTPCacheManager) SetForSession(id, dir string, entries []models.SFTPEntry) {
	slot := c.keyForSession(id, dir)
	c.storeByKey(slot, &DirCacheNode{Path: slot.path, Entries: sortedEntries(entries), UpdatedAt: time.Now()})
}

func (c *SFTPCacheManager) storeByKey(slot *directorySlot, node *DirCacheNode) bool {
	size := listingSize(slot, node)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.slots[slot.sftpCachePath] != slot {
		return false
	}
	c.storeLocked(slot, node, size)
	return true
}

func listingSize(slot *directorySlot, node *DirCacheNode) int64 {
	// Include string backing bytes plus a conservative allowance for entry
	// headers, map/list indices and allocation rounding.
	n := int64(512 + len(slot.sessionID) + len(slot.path))
	for _, e := range node.Entries {
		n += int64(112 + len(e.Name) + len(e.Path) + len(e.Revision))
	}
	return n
}

func (c *SFTPCacheManager) dropLocked(slot *directorySlot) {
	delete(c.slots, slot.sftpCachePath)
	if slot.element == nil {
		return
	}
	c.lru.Remove(slot.element)
	c.bytes -= slot.bytes
	c.counts[slot.sessionID]--
	if c.counts[slot.sessionID] == 0 {
		delete(c.counts, slot.sessionID)
	}
}

func (c *SFTPCacheManager) storeLocked(slot *directorySlot, node *DirCacheNode, size int64) {
	if !c.enabled || size > c.maxBytes {
		c.dropLocked(slot)
		return
	}
	if slot.element == nil {
		slot.element = c.lru.PushFront(slot)
		c.counts[slot.sessionID]++
	} else {
		c.lru.MoveToFront(slot.element)
	}
	c.bytes += size - slot.bytes
	slot.bytes, slot.node = size, node
	if c.counts[slot.sessionID] > c.maxPerSession {
		for e := c.lru.Back(); e != nil; e = e.Prev() {
			if victim := e.Value.(*directorySlot); victim.sessionID == slot.sessionID {
				c.dropLocked(victim)
				break
			}
		}
	}
	for c.bytes > c.maxBytes || c.lru.Len() > 512 {
		c.dropLocked(c.lru.Back().Value.(*directorySlot))
	}
}

func (c *SFTPCacheManager) invalidate(match func(sftpCachePath) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, slot := range c.slots {
		if match(key) {
			c.dropLocked(slot)
		}
	}
}

func (c *SFTPCacheManager) Invalidate(dir string) {
	dir = normalizePath(dir)
	c.invalidate(func(k sftpCachePath) bool { return k.path == dir })
}

func (c *SFTPCacheManager) InvalidateForSession(id, dir string) {
	key := sftpCachePath{id, normalizePath(dir)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if slot := c.slots[key]; slot != nil {
		c.dropLocked(slot)
	}
}

// A removed/renamed directory may have cached descendants under its old name.
func (c *SFTPCacheManager) invalidateTree(id, dir string) {
	dir = normalizePath(dir)
	c.invalidate(func(k sftpCachePath) bool { return k.sessionID == id && strings.HasPrefix(k.path, dir) })
}

func (c *SFTPCacheManager) InvalidateSession(id string) {
	c.invalidate(func(k sftpCachePath) bool { return k.sessionID == id })
}

func (c *SFTPCacheManager) Clear() {
	c.invalidate(func(sftpCachePath) bool { return true })
}

func (c *SFTPCacheManager) SetEnabled(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enabled = enabled
	if !enabled {
		for _, slot := range c.slots {
			c.dropLocked(slot)
		}
	}
}

func sortedEntries(entries []models.SFTPEntry) []models.SFTPEntry {
	sorted := append([]models.SFTPEntry{}, entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].IsDir != sorted[j].IsDir {
			return sorted[i].IsDir
		}
		return sorted[i].Name < sorted[j].Name
	})
	return sorted
}

func computeDiff(old, current []models.SFTPEntry) entryDiff {
	var diff entryDiff
	oldMap := make(map[string]models.SFTPEntry, len(old))
	for _, e := range old {
		oldMap[e.Name] = e
	}
	for _, e := range current {
		prev, ok := oldMap[e.Name]
		if !ok {
			diff.Added = append(diff.Added, e)
		} else if prev != e {
			diff.Changed = append(diff.Changed, e)
		}
		delete(oldMap, e.Name)
	}
	for _, e := range oldMap {
		diff.Removed = append(diff.Removed, e)
	}
	return diff
}

type directoryReader func(string) ([]models.SFTPEntry, error)
type directoryUpdate func([]models.SFTPEntry, error)

// read returns fresh hits immediately, serves expired entries while one caller
// revalidates, and makes cold/explicit reads wait for the shared result.
func (c *SFTPCacheManager) read(ctx context.Context, slot *directorySlot, force bool, readDir directoryReader, update directoryUpdate) ([]models.SFTPEntry, *entryDiff, error) {
	c.mu.Lock()
	if c.slots[slot.sftpCachePath] != slot {
		c.mu.Unlock()
		return nil, nil, errDirectoryInvalidated
	}
	if err := ctx.Err(); err != nil {
		c.dropLocked(slot)
		c.mu.Unlock()
		return nil, nil, err
	}
	old := slot.node
	if old != nil {
		c.lru.MoveToFront(slot.element)
		if !force && time.Since(old.UpdatedAt) < c.ttl {
			c.mu.Unlock()
			return old.Entries, nil, nil
		}
	}
	f := slot.flight
	leader := f == nil
	if leader {
		f = &directoryRead{done: make(chan struct{})}
		slot.flight = f
	}
	c.mu.Unlock()

	run := func() {
		entries, err := readDir(slot.path)
		var node *DirCacheNode
		var size int64
		if err == nil {
			f.entries = sortedEntries(entries)
			node = &DirCacheNode{Path: slot.path, Entries: f.entries, UpdatedAt: time.Now()}
			size = listingSize(slot, node)
			if old != nil {
				d := computeDiff(old.Entries, f.entries)
				f.diff = &d
			}
		}
		c.mu.Lock()
		slot.flight = nil
		f.err = err
		current := c.slots[slot.sftpCachePath] == slot
		switch {
		case !current:
			f.err = errDirectoryInvalidated
		case ctx.Err() != nil:
			f.err = ctx.Err()
			c.dropLocked(slot)
		case err != nil:
			// Never continue serving a listing after a permissions failure.
			c.dropLocked(slot)
		default:
			c.storeLocked(slot, node, size)
		}
		close(f.done)
		c.mu.Unlock()
		if update != nil && current && ctx.Err() == nil && old != nil {
			d := f.diff
			if err != nil || (d != nil && len(d.Added)+len(d.Changed)+len(d.Removed) > 0) {
				update(f.entries, err)
			}
		}
	}
	if !force && old != nil {
		if leader {
			go run()
		}
		return old.Entries, nil, nil
	}
	if leader {
		run()
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-f.done:
		if f.err != nil {
			return nil, nil, f.err
		}
		return f.entries, f.diff, nil
	}
}

func (c *SFTPCacheManager) RevalidateForSession(id, dir string, readDir directoryReader) (*entryDiff, error) {
	_, diff, err := c.read(context.Background(), c.keyForSession(id, dir), true, readDir, nil)
	if errors.Is(err, errDirectoryInvalidated) {
		return nil, nil
	}
	return diff, err
}
