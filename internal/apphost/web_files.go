package apphost

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"ding-ssh/internal/cryptox"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/models"
	"ding-ssh/internal/sshconfig"
	"ding-ssh/internal/store"
)

// maxWebUploadBytes bounds browser initiated SFTP uploads before any remote
// temporary file is committed.  The limit also applies to chunked requests
// where Content-Length is unavailable.
const maxWebUploadBytes int64 = 256 << 20

// WebFileHandler is mounted behind the authenticated browser gateway.
func WebFileHandler(f *WebFacade) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /wails/events", f.serveWebEvents)
	mux.HandleFunc("GET /wails/stream/ws", f.serveWebTerminal)
	mux.HandleFunc("POST /api/files/upload", func(w http.ResponseWriter, r *http.Request) {
		id, target, err := f.fileTarget(r)
		if err != nil {
			webFileError(w, err, http.StatusBadRequest)
			return
		}
		if r.ContentLength > maxWebUploadBytes {
			webFileError(w, fmt.Errorf("upload exceeds %d MiB", maxWebUploadBytes>>20), http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxWebUploadBytes)
		var expected *models.SFTPEntry
		if raw := r.Header.Get("X-Ding-Upload-Expected"); raw != "" {
			data, decodeErr := url.PathUnescape(raw)
			if decodeErr != nil || json.Unmarshal([]byte(data), &expected) != nil || expected == nil || expected.Path != target || expected.Revision == "" {
				webFileError(w, errors.New("invalid upload confirmation"), http.StatusBadRequest)
				return
			}
		}
		err = f.app.manager.SftpUploadReader(r.Context(), id, target, r.ContentLength, r.Body, expected)
		if err != nil {
			status := http.StatusBadRequest
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				status = http.StatusRequestEntityTooLarge
			}
			webFileError(w, err, status)
			return
		}
		webFileJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/files/download", func(w http.ResponseWriter, r *http.Request) {
		id, target, err := f.fileTarget(r)
		if err != nil {
			webFileError(w, err, http.StatusBadRequest)
			return
		}
		prepared := false
		err = f.app.manager.SftpDownloadWriter(r.Context(), id, target, w, func(size int64) {
			prepared = true
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(target)}))
			w.Header().Set("Content-Length", fmt.Sprint(size))
			w.WriteHeader(http.StatusOK)
		})
		if err != nil && !prepared {
			webFileError(w, err, http.StatusBadRequest)
		}
	})
	mux.HandleFunc("POST /api/files/config/export", func(w http.ResponseWriter, r *http.Request) {
		if err := f.app.ensureUnlocked(); err != nil {
			webFileError(w, err, http.StatusLocked)
			return
		}
		var request struct {
			MasterPassword string `json:"masterPassword"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&request); err != nil {
			webFileError(w, err, 400)
			return
		}
		if err := f.app.verifyMaster(request.MasterPassword); err != nil {
			webFileError(w, err, http.StatusForbidden)
			return
		}
		servers, err := f.app.store.List()
		if err != nil {
			webFileError(w, err, 500)
			return
		}
		creds, err := f.app.credentials.List()
		if err != nil {
			webFileError(w, err, 500)
			return
		}
		groups, err := f.app.groups.List()
		if err != nil {
			webFileError(w, err, 500)
			return
		}
		blob, err := store.BuildDingpack(request.MasterPassword, servers, creds, groups)
		if err != nil {
			webFileError(w, err, 400)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="ding-ssh.dingpack"`)
		_, _ = w.Write(blob)
	})
	mux.HandleFunc("POST /api/files/config/import", func(w http.ResponseWriter, r *http.Request) {
		if err := f.app.ensureUnlocked(); err != nil {
			webFileError(w, err, http.StatusLocked)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			webFileError(w, err, 400)
			return
		}
		defer r.MultipartForm.RemoveAll()
		master := r.PostFormValue("masterPassword")
		if err := f.app.verifyMaster(master); err != nil {
			webFileError(w, err, http.StatusForbidden)
			return
		}
		password := r.PostFormValue("originalPassword")
		if password == "" {
			password = master
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			webFileError(w, err, 400)
			return
		}
		defer file.Close()
		blob, err := io.ReadAll(file)
		if err != nil {
			webFileError(w, err, 400)
			return
		}
		payload, err := store.ParseDingpack(password, blob)
		if errors.Is(err, cryptox.ErrBadPassword) {
			err = errors.New(i18n.T("文件解密失败，请检查文件是否完整，旧文件需提供原文件密码"))
		}
		if err != nil {
			webFileError(w, err, 400)
			return
		}
		for _, node := range payload.Servers {
			if err = validateWebNode(node); err != nil {
				webFileError(w, err, 400)
				return
			}
		}
		for _, cred := range payload.Credentials {
			if cred.KeyPath != "" {
				webFileError(w, errors.New("configuration contains server private-key paths; import private-key contents instead"), 400)
				return
			}
			if err = validateWebNode(models.ServerNode{AuthType: cred.AuthType}); err != nil {
				webFileError(w, err, 400)
				return
			}
		}
		result, err := f.app.importDingpack(payload, r.FormValue("overwrite") == "true")
		if err != nil {
			webFileError(w, err, 400)
			return
		}
		webFileJSON(w, result)
	})
	return mux
}

func (f *WebFacade) fileTarget(r *http.Request) (string, string, error) {
	if err := f.app.ensureUnlocked(); err != nil {
		return "", "", err
	}
	id, target := r.URL.Query().Get("sessionId"), r.URL.Query().Get("path")
	if id == "" || target == "" || strings.ContainsRune(target, '\x00') || !strings.HasPrefix(target, "/") {
		return "", "", errors.New("sessionId and an absolute remote path are required")
	}
	for _, part := range strings.Split(target, "/") {
		if part == ".." {
			return "", "", errors.New("parent traversal is not accepted")
		}
	}
	f.app.web.mu.Lock()
	entry := f.app.web.sessions[id]
	f.app.web.mu.Unlock()
	if entry == nil || entry.info.Kind != "ssh" {
		return "", "", errors.New("SSH session does not exist")
	}
	return id, path.Clean(target), nil
}

func webFileJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
func webFileError(w http.ResponseWriter, err error, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// Content-only imports cannot follow Include directives or carry host-machine
// private-key, known_hosts or agent paths into a browser-owned profile.
func webSSHPreviews(content string) ([]sshconfig.Preview, error) {
	if len(content) > 1<<20 {
		return nil, errors.New("SSH config exceeds 1 MiB")
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		name := strings.SplitN(fields[0], "=", 2)[0]
		// The SSH parser accepts quoted and escaped directive names. Reject
		// those spellings before it can follow a disguised Include or load a
		// host-machine identity. It also skips leading '=' separators, so an
		// empty name is unsafe. Values may still contain quotes and escapes.
		if name == "" || strings.ContainsAny(name, "\"'\\") {
			return nil, errors.New("SSH directive names must not be empty or contain quotes or escapes")
		}
		switch strings.ToLower(name) {
		case "include", "match", "identityfile", "identityagent", "userknownhostsfile", "globalknownhostsfile", "proxycommand":
			return nil, errors.New("upload SSH config without Include/Match or host file/agent/command directives; upload private keys separately")
		}
	}
	file, err := os.CreateTemp("", "ding-ssh-config-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	if _, err = file.WriteString(content); err != nil {
		file.Close()
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	previews, err := sshconfig.Parse(file.Name())
	for i := range previews {
		previews[i].Node.ImportSource = ""
		// The native importer defaults to SSH Agent authentication. Browser
		// imports must ask for their own credentials instead of using the
		// server process's SSH_AUTH_SOCK.
		previews[i].Node.AuthType = "password"
	}
	return previews, err
}

func (f *WebFacade) PreviewSSHConfigContent(content string) ([]sshconfig.Preview, error) {
	return webSSHPreviews(content)
}
func (f *WebFacade) ImportSSHConfigContent(content string, choices []SSHImportChoice) (int, error) {
	if err := f.app.ensureUnlocked(); err != nil {
		return 0, err
	}
	preview, err := webSSHPreviews(content)
	if err != nil {
		return 0, err
	}
	return f.app.importSSHConfigPreviews("uploaded SSH config", choices, preview, time.Now())
}
