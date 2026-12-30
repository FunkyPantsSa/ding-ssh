package sshx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ding-ssh/internal/models"
)

func TestSFTPCacheIsScopedBySession(t *testing.T) {
	cache := NewSFTPCacheManager()
	cache.SetForSession("server-a", "/home/user", []models.SFTPEntry{{Name: "from-a.txt"}})
	cache.SetForSession("server-b", "/home/user", []models.SFTPEntry{{Name: "from-b.txt"}})

	for session, want := range map[string]string{"server-a": "from-a.txt", "server-b": "from-b.txt"} {
		node, ok := cache.GetForSession(session, "/home/user")
		if !ok || len(node.Entries) != 1 || node.Entries[0].Name != want {
			t.Fatalf("cache for %s = %#v, %v; want %q", session, node, ok, want)
		}
	}

	cache.InvalidateForSession("server-a", "/home/user")
	if _, ok := cache.GetForSession("server-a", "/home/user"); ok {
		t.Fatal("invalidated session should not retain the directory")
	}
	if node, ok := cache.GetForSession("server-b", "/home/user"); !ok || node.Entries[0].Name != "from-b.txt" {
		t.Fatalf("invalidating server-a must not affect server-b: node=%#v ok=%v", node, ok)
	}
}

func TestSFTPCacheInvalidationRejectsInFlightRefresh(t *testing.T) {
	cache := NewSFTPCacheManager()
	cache.SetForSession("server-a", "/home/user", []models.SFTPEntry{{Name: "old.txt"}})
	cache.SetForSession("server-a", "/var/log", []models.SFTPEntry{{Name: "system.log"}})
	started := make(chan struct{})
	continueRead := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := cache.RevalidateForSession("server-a", "/home/user", func(string) ([]models.SFTPEntry, error) {
			close(started)
			<-continueRead
			return []models.SFTPEntry{{Name: "new.txt"}}, nil
		})
		result <- err
	}()
	<-started
	cache.InvalidateForSession("server-a", "/home/user")
	close(continueRead)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.GetForSession("server-a", "/home/user"); ok {
		t.Fatal("an in-flight refresh must not restore entries after invalidation")
	}
	if node, ok := cache.GetForSession("server-a", "/var/log"); !ok || node.Entries[0].Name != "system.log" {
		t.Fatalf("invalidating one directory should preserve other cached paths: node=%#v ok=%v", node, ok)
	}
}

func TestSFTPCacheGlobalInvalidationRejectsInitialRead(t *testing.T) {
	cache := NewSFTPCacheManager()
	key := cache.keyForSession("server-a", "/home/user")
	cache.Invalidate("/home/user") // no cached entry exists yet to delete
	if cache.storeByKey(key, &DirCacheNode{Path: "/home/user/", Entries: []models.SFTPEntry{{Name: "stale.txt"}}}) {
		t.Fatal("a listing started before global invalidation must not repopulate the cache")
	}
	if _, ok := cache.GetForSession("server-a", "/home/user"); ok {
		t.Fatal("initial read invalidated while in flight must not populate the cache")
	}
}

func TestSFTPCacheRefreshTTLCoalescingAndExpiry(t *testing.T) {
	cache := NewSFTPCacheManager()
	cache.SetForSession("a", "/home", []models.SFTPEntry{{Name: "item"}})
	var calls atomic.Int32
	start, release := make(chan struct{}), make(chan struct{})
	readDir := func(dir string) ([]models.SFTPEntry, error) {
		if calls.Add(1) == 1 {
			close(start)
		}
		<-release
		return []models.SFTPEntry{{Name: "item", IsDir: true}}, nil
	}
	update := make(chan []models.SFTPEntry, 10)
	refresh := func(force bool) ([]models.SFTPEntry, error) {
		list, _, err := cache.read(context.Background(), cache.keyForSession("a", "//home/./"), force, readDir, func(entries []models.SFTPEntry, _ error) { update <- entries })
		return list, err
	}
	if _, err := refresh(false); err != nil || calls.Load() != 0 {
		t.Fatal("fresh cache triggered I/O", err)
	}
	cache.ttl = 0
	for range 10 {
		list, err := refresh(false)
		if err != nil || len(list) != 1 || list[0].IsDir {
			t.Fatal("missing stale hit", err)
		}
	}
	<-start
	if calls.Load() != 1 {
		t.Fatal("duplicate reads", calls.Load())
	}
	close(release)
	select {
	case list := <-update:
		if len(list) != 1 || !list[0].IsDir {
			t.Fatal("type change missing")
		}
	case <-time.After(time.Second):
		t.Fatal("refresh did not publish file to directory change")
	}
	cache.ttl = time.Hour
	if _, err := refresh(true); err != nil || calls.Load() != 2 {
		t.Fatal("explicit refresh did not force read", err)
	}
}

func TestSFTPCacheCapacityAndSessionLifetime(t *testing.T) {
	cache := NewSFTPCacheManager()
	for i := range 500 {
		cache.SetForSession("a", fmt.Sprint(i), nil)
	}
	if len(cache.slots) != cache.maxPerSession || cache.HasForSession("a", "0") {
		t.Fatal("unbounded cache")
	}
	cache.GetForSession("a", "436")
	cache.SetForSession("a", "500", nil)
	if !cache.HasForSession("a", "436") || cache.HasForSession("a", "437") {
		t.Fatal("eviction ignored recent use")
	}
	cache.InvalidateSession("a")
	if len(cache.slots)+len(cache.counts)+cache.lru.Len() != 0 || cache.bytes != 0 {
		t.Fatal("leaked session indices")
	}
	cache.maxBytes = 1024
	cache.SetForSession("a", "1", nil)
	cache.SetForSession("b", "1", nil)
	if cache.HasForSession("a", "1") || !cache.HasForSession("b", "1") {
		t.Fatal("global budget not enforced")
	}
	cache.SetForSession("c", "1", []models.SFTPEntry{{Name: strings.Repeat("x", 4096)}})
	if cache.HasForSession("c", "1") || !cache.HasForSession("b", "1") {
		t.Fatal("oversized directory displaced other sessions")
	}
}

func TestSFTPCacheReportsRevalidationErrorAndRejectsOldConnection(t *testing.T) {
	cache := NewSFTPCacheManager()
	cache.SetForSession("a", "/home", nil)
	cache.ttl = 0
	failed := make(chan error, 1)
	list, _, err := cache.read(context.Background(), cache.keyForSession("a", "/home"), false, func(string) ([]models.SFTPEntry, error) { return nil, os.ErrPermission }, func(_ []models.SFTPEntry, err error) { failed <- err })
	if err != nil || list == nil {
		t.Fatal("empty directory was not a valid cached result")
	}
	select {
	case err = <-failed:
	case <-time.After(time.Second):
		t.Fatal("no notification")
	}
	if !errors.Is(err, os.ErrPermission) || cache.HasForSession("a", "/home") {
		t.Fatal("permission error retained stale data", err)
	}
	old, cancel := context.WithCancel(context.Background())
	defer cancel()
	slot := cache.keyForConnection("a", "/home", old)
	cache.keyForConnection("a", "/home", context.Background())
	if cache.storeByKey(slot, &DirCacheNode{}) {
		t.Fatal("old connection repopulated cache")
	}
}

func TestSFTPRemoveRejectsChangedTargetAndForceRefreshes(t *testing.T) {
	remote := t.TempDir()
	state := &sessionSFTP{client: startInProcessSFTP(t, remote)}
	state.once.Do(func() {})
	m := NewManager(nil)
	m.sessions["a"] = &Session{ID: "a", sftpState: state}
	file := filepath.Join(remote, "item")
	writeFile(t, file, []byte("first"))
	list, err := m.SftpList("a", remoteTestPath(remote), false)
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	original := list[0]
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(file, "keep"), []byte("keep"))
	list, err = m.SftpList("a", remoteTestPath(remote), true)
	if err != nil || len(list) != 1 || !list[0].IsDir {
		t.Fatal("manual refresh failed", err, list)
	}
	if err = m.SftpRemoveEntry("a", original); !errors.Is(err, ErrEntryChanged) {
		t.Fatal("accepted changed target", err)
	}
	assertFileContent(t, filepath.Join(file, "keep"), []byte("keep"))
	if err = m.SftpRemoveEntry("a", list[0]); err != nil {
		t.Fatal("fresh delete failed", err)
	}
}
