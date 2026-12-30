package sshx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ding-ssh/internal/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

// Checkpoints live only in the desktop queue. They contain no credentials,
// file bytes or commands. The staged object itself records the actual offset,
// which is always verified from byte zero before continuing.
type fileCheckpoint struct {
	Binding  string
	Stage    string
	Identity string
	Manifest []resumeEntry
}

type resumableTransfer struct {
	ctx            context.Context
	lifetime       context.Context
	parent         string
	req            FileTransferRequest
	cp             fileCheckpoint
	job            *fileJob
	source, target resumeFS
	progress       models.SFTPTransferEvent
	last           time.Time
	notify         Notifier
	buf, check     []byte
}

func (r *resumableTransfer) emit(force bool) {
	if r.notify != nil && (force || time.Since(r.last) >= transferNotifyInterval) {
		r.last = time.Now()
		r.notify("sftp:transfer:"+r.progress.SessionID, r.progress)
	}
}

// Bind every negotiated hop, including the account on the final server. Never
// hash the transport profile as a whole: it also contains credentials.
func (s *Session) transferBinding(req FileTransferRequest, lifetime context.Context, parent string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.transport
	if t == nil || len(t.hosts) == 0 || len(t.hosts) != len(t.profile) || s.lifetime != lifetime || s.closed || s.closing {
		return "", ErrSessionNotFound
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	if err := enc.Encode(req); err != nil {
		return "", err
	}
	_ = enc.Encode(parent)
	for i, host := range t.hosts {
		if host.key == nil {
			return "", errors.New("无法验证服务器身份")
		}
		a := t.profile[i].address
		_ = enc.Encode([]string{a.host, fmt.Sprint(a.port), a.user, a.hostKeyAlias, host.address, ssh.FingerprintSHA256(host.key)})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (r *resumableTransfer) prepare(s *Session, lifetime context.Context, data []byte) error {
	parent, err := r.target.parentIdentity()
	if err != nil {
		return err
	}
	r.parent = parent
	binding, err := s.transferBinding(r.req, lifetime, parent)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		r.cp = fileCheckpoint{Binding: binding, Stage: ".ding-ssh-" + uuid.NewString() + ".tmp"}
		return nil
	}
	if err := json.Unmarshal(data, &r.cp); err != nil {
		return err
	}
	token, err := uuid.Parse(strings.TrimSuffix(strings.TrimPrefix(r.cp.Stage, ".ding-ssh-"), ".tmp"))
	if err != nil || r.cp.Stage != ".ding-ssh-"+token.String()+".tmp" || r.cp.Stage == r.req.Name ||
		len(r.cp.Manifest) == 0 || r.cp.Manifest[0].Rel != "" || r.cp.Manifest[0].Dir != r.req.IsDir ||
		r.cp.Binding != binding || r.cp.Identity == "" {
		return errors.New("服务器身份、传输路径或断点已变化，请重新检查")
	}
	return nil
}

// No directory from a checkpoint is used for access. The destination walk
// must be a subset of the original plan. Reject foreign children and links,
// including during cleanup, rather than recursively deleting a replaced tree.
func (r *resumableTransfer) staged(ctx context.Context, complete bool) ([]resumeEntry, error) {
	parent, err := r.target.parentIdentity()
	if err != nil {
		return nil, err
	}
	if parent != r.parent {
		return nil, ErrEntryChanged
	}
	info, err := r.target.stat(r.cp.Stage)
	if err != nil {
		return nil, err
	}
	if fileIdentity(info) != r.cp.Identity {
		return nil, ErrEntryChanged
	}
	planned := make(map[string]resumeEntry, len(r.cp.Manifest))
	for _, e := range r.cp.Manifest {
		planned[e.Rel] = e
	}
	var found []resumeEntry
	err = r.target.walk(ctx, r.cp.Stage, nil, func(e resumeEntry) error {
		p, ok := planned[e.Rel]
		if !ok || p.Dir != e.Dir || (!p.Dir && (p.Size < e.Size || complete && p.Size != e.Size)) {
			return fmt.Errorf("%w: %s", ErrEntryChanged, path.Join(r.req.Name, e.Rel))
		}
		found = append(found, e)
		return nil
	})
	if err == nil && complete && len(found) != len(planned) {
		return nil, ErrEntryChanged
	}
	return found, err
}

func (r *resumableTransfer) discard() error {
	if _, err := r.target.stat(r.cp.Stage); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	rows, err := r.staged(context.Background(), false)
	if err != nil {
		return err
	}
	for _, e := range slices.Backward(rows) {
		if err := r.target.remove(path.Join(r.cp.Stage, e.Rel), e.Dir); err != nil {
			return err
		}
	}
	return nil
}

func (r *resumableTransfer) stage(save func([]byte) error) error {
	stage := r.cp.Stage
	if r.req.IsDir {
		if err := r.target.mkdir(stage); err != nil {
			return err
		}
	} else {
		file, err := r.target.open(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
		if err != nil {
			return err
		}
		if err = file.Close(); err != nil {
			_ = r.target.remove(stage, false)
			return err
		}
	}
	info, err := r.target.stat(stage)
	if err != nil {
		return err
	}
	r.cp.Identity = fileIdentity(info)
	data, err := json.Marshal(&r.cp)
	if err == nil {
		err = save(data)
	}
	if err != nil {
		return errors.Join(err, r.discard())
	}
	return nil
}

// A directory's own timestamp also changes when a child is added or removed.
// Prefer the actual changed children, and bound the error stored in the queue.
func manifestConflict(name string, before, after []resumeEntry) error {
	previous := make(map[string]*resumeEntry, len(before))
	for i := range before {
		previous[before[i].Rel] = &before[i]
	}
	var paths []string
	add := func(rel string) {
		if len(paths) == 5 {
			paths = append(paths, "…")
		} else if len(paths) < 5 {
			paths = append(paths, path.Join(name, rel))
		}
	}
	var changedDir string
	for _, current := range after {
		old := previous[current.Rel]
		delete(previous, current.Rel)
		if old == nil || old.Dir != current.Dir || (!current.Dir && *old != current) {
			add(current.Rel)
		} else if current.Dir && *old != current {
			changedDir = current.Rel
		}
	}
	for _, old := range before {
		if previous[old.Rel] != nil {
			add(old.Rel)
		}
	}
	if len(paths) == 0 {
		add(changedDir)
	}
	return fmt.Errorf("来源文件或目录已改变，请清理后重新传输: %s", strings.Join(paths, " · "))
}

func (r *resumableTransfer) execute(resuming bool, save func([]byte) error) error {
	source := r.source
	target := r.target
	client := source.remote
	if target.remote != nil {
		client = target.remote
	}
	if err := r.job.check(client); err != nil {
		return err
	}
	if err := waitForTransfer(r.ctx); err != nil {
		return err
	}
	r.progress.Scanning = r.req.IsDir
	var plan []resumeEntry
	if err := source.walk(r.ctx, r.req.Name, &r.progress.SFTPSkips, func(e resumeEntry) error {
		plan = append(plan, e)
		r.progress.Scanned++
		if !e.Dir {
			r.progress.Total += e.Size
		}
		r.emit(false)
		return nil
	}); err != nil {
		return err
	}
	if err := waitForTransfer(r.ctx); err != nil {
		return err
	}
	r.progress.Scanning = false
	r.emit(true)
	existing := map[string]bool{"": true}
	if resuming {
		if !slices.Equal(plan, r.cp.Manifest) {
			return manifestConflict(r.req.Name, r.cp.Manifest, plan)
		}
		r.cp.Manifest = plan
		rows, err := r.staged(r.ctx, false)
		if err != nil {
			return err
		}
		for _, e := range rows {
			existing[e.Rel] = true
		}
	} else {
		r.cp.Manifest = plan
		if err := r.stage(save); err != nil {
			return err
		}
	}
	if err := r.lifetime.Err(); err != nil {
		return err
	}
	if err := DefaultTransferPool.Acquire(r.ctx); err != nil {
		return err
	}
	defer DefaultTransferPool.Release()
	r.buf = make([]byte, 64<<10)
	r.check = make([]byte, 64<<10)
	for _, e := range plan {
		if err := waitForTransfer(r.ctx); err != nil {
			return err
		}
		// Keep uploads inside the exclusively created remote staging tree,
		// including on servers whose REALPATH doesn't resolve symbolic links.
		if target.remote != nil && e.Rel != "" {
			root := path.Join(target.base, r.cp.Stage)
			if err := ValidateRemoteWritePath(client, []string{root}, path.Join(root, e.Rel), false); err != nil {
				return err
			}
		}
		var err error
		if e.Dir {
			if !existing[e.Rel] {
				err = target.mkdir(path.Join(r.cp.Stage, e.Rel))
			}
		} else {
			err = r.copyFile(e, existing[e.Rel])
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path.Join(r.req.Name, e.Rel), err)
		}
	}
	if _, err := r.staged(r.ctx, true); err != nil {
		return err
	}
	if err := waitForTransfer(r.ctx); err != nil {
		return err
	}
	if err := r.lifetime.Err(); err != nil {
		return err
	}
	if target.local != nil {
		// Creating descendants changes the containing folder's timestamp.
		// Restore directories last, from the leaves back to the root.
		for _, e := range slices.Backward(plan) {
			if !e.Dir || e.Modified == 0 {
				continue
			}
			name := filepath.FromSlash(path.Join(r.cp.Stage, e.Rel))
			if err := target.local.Chtimes(name, time.Time{}, time.Unix(e.Modified, 0)); err != nil {
				return err
			}
		}
		if err := waitForTransfer(r.ctx); err != nil {
			return err
		}
		return r.job.publishLocal(filepath.Join(target.base, r.cp.Stage), filepath.Join(target.base, r.req.Name))
	}
	return r.job.publishRemote(client, path.Join(target.base, r.cp.Stage), path.Join(target.base, r.req.Name))
}

func (m *Manager) openResume(ctx context.Context, sessionID string, req FileTransferRequest, checkpoint []byte, discard bool) (*resumableTransfer, context.Context, func(), error) {
	if err := req.Validate(); err != nil {
		return nil, nil, nil, err
	}
	s, err := m.get(sessionID)
	if err != nil {
		return nil, nil, nil, err
	}
	lifetime := s.terminalContext()
	client, err := s.SftpClient()
	if err != nil {
		return nil, nil, nil, err
	}
	var local *os.Root
	if !discard || req.Direction == "download" {
		local, err = os.OpenRoot(req.LocalDir)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	closeRoot := func() {
		if local != nil {
			local.Close()
		}
	}
	src, dst := resumeFS{base: req.LocalDir, local: local}, resumeFS{base: req.RemoteDir, remote: client}
	if req.Direction == "download" {
		src, dst = dst, src
	}
	r := &resumableTransfer{ctx: ctx, lifetime: lifetime, req: req, job: &fileJob{request: req}, source: src, target: dst, notify: m.notify,
		progress: models.SFTPTransferEvent{SessionID: sessionID, TransferID: req.ID, Name: req.Name, Direction: req.Direction}}
	if err = r.prepare(s, lifetime, checkpoint); err != nil {
		closeRoot()
		return nil, nil, nil, err
	}
	return r, lifetime, closeRoot, nil
}

// TransferFilesResumable is called only by the desktop scheduler. The caller
// persists an opaque checkpoint before any data is written and never accepts
// checkpoint paths or offsets from a WebView.
func (m *Manager) TransferFilesResumable(ctx context.Context, sessionID string, req FileTransferRequest, checkpoint []byte, save func([]byte) error) (int64, error) {
	if save == nil {
		return 0, os.ErrInvalid
	}
	if ctx.Err() != nil && len(checkpoint) == 0 {
		return 0, ErrTransferCancelled
	}
	r, lifetime, closeRoot, err := m.openResume(ctx, sessionID, req, checkpoint, false)
	if err != nil {
		return 0, err
	}
	defer closeRoot()
	// Cancellation of the scheduler context is explicit. The terminal lifetime
	// ending (including process shutdown) must preserve the checkpoint.
	user, cancel := context.WithCancel(ctx)
	defer cancel()
	run, interrupt := context.WithCancel(user)
	defer interrupt()
	stop := context.AfterFunc(lifetime, interrupt)
	defer stop()
	run, tr, err := m.beginTransfer(run, sessionID, req.Direction, req.Name, cancel, r.job)
	if err != nil {
		return 0, err
	}
	defer m.unregisterTransfer(tr)
	if req.Direction == "upload" {
		defer m.cache.InvalidateForSession(sessionID, req.RemoteDir)
	}
	r.ctx = run
	err = r.execute(len(checkpoint) > 0, save)
	switch {
	case err == nil:
		err = save(nil)
	case user.Err() != nil:
		err = ErrTransferCancelled
		if r.cp.Identity != "" {
			if cleanup := r.discard(); cleanup != nil {
				err = cleanup
			} else if clear := save(nil); clear != nil {
				err = clear
			}
		}
	case lifetime.Err() != nil:
		err = errors.New("连接已断开，请重新连接后继续传输")
	}
	r.progress.Scanning = false
	r.progress.Done = true
	if err != nil {
		r.progress.Error = err.Error()
	}
	r.emit(true)
	return r.progress.Total, err
}

// DiscardFileTransfer is called only for a stopped job after confirmation.
func (m *Manager) DiscardFileTransfer(sessionID string, req FileTransferRequest, checkpoint []byte) error {
	if len(checkpoint) == 0 {
		return nil
	}
	r, _, closeRoot, err := m.openResume(context.Background(), sessionID, req, checkpoint, true)
	if err != nil {
		return err
	}
	defer closeRoot()
	if req.Direction == "upload" {
		defer m.cache.InvalidateForSession(sessionID, req.RemoteDir)
	}
	return r.discard()
}
