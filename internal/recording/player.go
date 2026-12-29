package recording

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"ding-ssh/internal/cryptox"
)

type Playback struct {
	Token      string   `json:"token"`
	Metadata   Metadata `json:"metadata"`
	Duration   int64    `json:"duration"`
	TextOnly   bool     `json:"textOnly"`
	Incomplete bool     `json:"incomplete"`
}

type Page struct {
	Events     []Event `json:"events"`
	EOF        bool    `json:"eof"`
	Incomplete bool    `json:"incomplete"`
}

type player struct {
	mu                sync.Mutex
	id                string
	files             []source
	keys              map[[16]byte][]byte
	info              Playback
	next              int
	seq, offset       int64
	file              *os.File
	read              *bufio.Reader
	format            *frames
	meta              Metadata
	closed, ended     bool
	txtFirst, txtLast int64
	inputReader       *player
}

func (p *player) closeFile() {
	if p.file != nil {
		p.file.Close()
	}
	p.file, p.read, p.format = nil, nil, nil
}

func (p *player) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeFile()
	if p.inputReader != nil {
		p.inputReader.close()
		p.inputReader = nil
	}
	for _, key := range p.keys {
		clear(key)
	}
	clear(p.keys)
	p.info = Playback{}
	p.meta = Metadata{}
	p.closed = true
}

func decodePart(f source, password string, keys map[[16]byte][]byte) (*os.File, *bufio.Reader, *frames, Metadata, error) {
	return decodePartWithVault(f, password, keys, nil)
}

func decodePartWithVault(f source, password string, keys map[[16]byte][]byte, vault *cryptox.Vault) (*os.File, *bufio.Reader, *frames, Metadata, error) {
	file, err := f.open()
	if err != nil {
		return nil, nil, nil, Metadata{}, err
	}
	r := bufio.NewReaderSize(file, 64<<10)
	var meta Metadata
	if f.format == "txt" {
		return file, r, nil, meta, nil
	}
	format, err := readHeaderWithVault(r, password, keys, vault)
	if err == nil {
		err = format.read(r, &meta)
		if err == nil && (!validMetadata(meta) || (format.cipher != nil) != (f.format == "dingrec")) {
			err = ErrFormat
		}
	}
	if err != nil {
		file.Close()
		return nil, nil, nil, meta, err
	}
	return file, r, format, meta, nil
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func validMetadata(meta Metadata) bool {
	return idPattern.MatchString(meta.ID) && (meta.Previous == "" || idPattern.MatchString(meta.Previous)) &&
		meta.Part > 0 && meta.Part <= 999999 && meta.First >= 0 && meta.Offset >= 0 &&
		meta.Zone >= -24*3600 && meta.Zone <= 24*3600 && meta.Started > 0 &&
		len(meta.Name) <= 4096 && len(meta.Target) <= 8192 && len(meta.Encoding) <= 100 &&
		(meta.Kind == "ssh" || meta.Kind == "local" || meta.Kind == "serial")
}

func (s *Service) Open(id, password string) (Playback, error) {
	return s.OpenWithVault(id, password, nil)
}

// OpenWithVault is only called with a vault after fresh master authentication.
// The file password is used for portable and legacy files missing a local key.
func (s *Service) OpenWithVault(id, password string, vault *cryptox.Vault) (Playback, error) {
	s.op.Lock()
	defer s.op.Unlock()
	index, _, err := s.library()
	if err != nil {
		return Playback{}, err
	}
	rec := index[id]
	if rec == nil || len(rec.main) == 0 {
		return Playback{}, errors.New("录制文件不可用")
	}
	if rec.Format == "dingrec" && password == "" {
		return Playback{}, ErrLocked
	}
	s.mu.Lock()
	epoch := s.epoch
	if len(s.players) >= 4 {
		s.mu.Unlock()
		return Playback{}, errors.New("请先关闭一个回放")
	}
	s.mu.Unlock()
	p := &player{id: id, keys: map[[16]byte][]byte{}, txtFirst: -1,
		info: Playback{Token: randomID(), Duration: max(0, rec.Ended-rec.Started),
			TextOnly: true, Incomplete: rec.Status == "incomplete" || rec.Status == "active"}}
	opened := false
	defer func() {
		if !opened {
			p.close()
		}
	}()
	for _, src := range rec.main {
		if src.format == "txt" {
			p.files = append(p.files, src)
			continue
		}
		file, _, _, meta, err := decodePartWithVault(src, password, p.keys, vault)
		if err != nil {
			if p.info.TextOnly {
				return Playback{}, err
			}
			p.info.Incomplete = true
			continue
		}
		file.Close()
		if p.info.TextOnly {
			p.info.Metadata = meta
			p.info.TextOnly = false
			if meta.Part != 1 || meta.First != 0 {
				p.info.Incomplete = true
			}
		} else if !sameRecording(p.info.Metadata, meta) {
			p.info.Incomplete = true
			continue
		}
		if !rec.Imported && (meta.ID != id || meta.Part != src.part) {
			return Playback{}, ErrFormat
		}
		if vault != nil && len(p.files) == 0 && src.format == "dingrec" {
			for salt, key := range p.keys {
				if err := vault.RememberRecordingKey(salt, key); err != nil {
					return Playback{}, err
				}
			}
		}
		p.files = append(p.files, src)
	}
	if p.info.TextOnly {
		p.info.Metadata = Metadata{ID: id, Name: rec.Name, Started: rec.Started}
	} else if rec.Imported {
		// Duration is learned while paging imported files.
		p.info.Duration = p.info.Metadata.Offset
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed || epoch != s.epoch {
		return Playback{}, ErrLocked
	}
	if rec.Imported {
		s.importedNames[id] = p.info.Metadata.Name
	} else if rec.Format == "dingrec" {
		s.rememberDisplayNameLocked(rec.Bucket, p.info.Metadata.Name)
	}
	s.players[p.info.Token] = p
	opened = true
	return p.info, nil
}

func sameRecording(a, b Metadata) bool {
	return a.ID == b.ID && a.Started == b.Started && a.Zone == b.Zone && a.Encoding == b.Encoding &&
		a.Kind == b.Kind && a.OutputOnly == b.OutputOnly && a.Name == b.Name && a.Target == b.Target && a.Number == b.Number && a.Previous == b.Previous && a.Midway == b.Midway
}

func (s *Service) ClosePlayer(token string) {
	s.mu.Lock()
	p := s.players[token]
	delete(s.players, token)
	s.mu.Unlock()
	if p != nil {
		p.close()
	}
}

func (s *Service) Read(token string, reset bool) (Page, error) {
	s.mu.Lock()
	p := s.players[token]
	epoch := s.epoch
	s.mu.Unlock()
	if p == nil {
		return Page{}, ErrLocked
	}
	page, err := p.page(reset)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed || s.epoch != epoch || s.players[token] != p {
		return Page{}, ErrLocked
	}
	return page, err
}

// ReadInputs pages through an independent cursor authorized by the same
// playback token. The screen timeline can seek without consuming these rows.
func (s *Service) ReadInputs(ctx context.Context, token string) (Page, error) {
	s.mu.Lock()
	p := s.players[token]
	s.mu.Unlock()
	if p == nil {
		return Page{}, ErrLocked
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return Page{}, ErrLocked
	}
	if p.inputReader == nil {
		p.inputReader = p.newReaderLocked()
	}
	reader := p.inputReader
	p.mu.Unlock()
	result := Page{Events: []Event{}}
	for range 16 {
		if err := ctx.Err(); err != nil {
			return Page{}, err
		}
		batch, err := reader.page(false)
		if err != nil {
			return Page{}, err
		}
		result.EOF, result.Incomplete = batch.EOF, batch.Incomplete
		for _, e := range batch.Events {
			if e.Kind == "input" || e.Kind == "filtered" {
				result.Events = append(result.Events, e)
			}
		}
		if result.EOF || len(result.Events) != 0 {
			break
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed || s.players[token] != p {
		return Page{}, ErrLocked
	}
	return result, nil
}

func (p *player) newReaderLocked() *player {
	reader := &player{files: p.files, info: p.info, keys: make(map[[16]byte][]byte), txtFirst: -1}
	for salt, key := range p.keys {
		reader.keys[salt] = bytes.Clone(key)
	}
	return reader
}

func (p *player) page(reset bool) (Page, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return Page{}, ErrLocked
	}
	if reset {
		p.closeFile()
		p.next, p.seq, p.offset, p.txtFirst, p.txtLast = 0, 0, 0, -1, 0
		p.ended = false
	}
	res := Page{Events: []Event{}}
	cost := 0
	for len(res.Events) < 256 && cost < 256<<10 && !p.ended {
		if p.file == nil {
			if p.next == len(p.files) {
				p.ended = true
				break
			}
			source := p.files[p.next]
			p.next++
			f, r, frames, meta, err := decodePart(source, "", p.keys)
			if err != nil || (frames != nil && !sameRecording(p.info.Metadata, meta)) {
				if f != nil {
					f.Close()
				}
				p.info.Incomplete = true
				continue
			}
			p.file, p.read, p.format, p.meta = f, r, frames, meta
			if frames != nil && (p.seq != meta.First || p.offset > meta.Offset) {
				p.info.Incomplete = true
				if p.seq > meta.First {
					p.closeFile()
					continue
				}
				if p.seq < meta.First {
					res.Events = append(res.Events, Event{Kind: "gap", Offset: meta.Offset, At: meta.Started + meta.Offset, Sequence: p.seq})
				}
				p.seq = meta.First
				p.offset = meta.Offset
			}
		}
		if p.format == nil {
			e, err := p.readText()
			if e.Text != "" {
				res.Events = append(res.Events, e)
				cost += len(e.Text) + 128
			}
			if err != nil {
				p.closeFile()
				if !errors.Is(err, io.EOF) {
					p.info.Incomplete = true
				}
			}
			continue
		}
		var e Event
		err := p.format.read(p.read, &e)
		if err != nil || !validEvent(e) || e.Sequence != p.seq || e.Offset < p.offset {
			p.info.Incomplete = true
			p.closeFile()
			continue
		}
		p.seq++
		p.offset = e.Offset
		res.Events = append(res.Events, e)
		cost += len(e.Data) + len(e.Text) + 128
		if e.Kind == "end" || e.Kind == "rotate" {
			if _, err := p.read.Peek(1); !errors.Is(err, io.EOF) {
				p.info.Incomplete = true
			}
			p.closeFile()
			if (e.Kind == "end") != (p.next == len(p.files)) {
				p.info.Incomplete = true
			}
		}
	}
	res.EOF, res.Incomplete = p.ended, p.info.Incomplete
	return res, nil
}

func (p *player) readText() (Event, error) {
	line, err := p.read.ReadSlice('\n')
	at := p.info.Metadata.Started + p.offset
	if len(line) >= 14 && line[0] == '[' && line[13] == ']' {
		if clock, parseErr := time.Parse("15:04:05.000", string(line[1:9])+"."+string(line[10:13])); parseErr == nil {
			stamp := int64(clock.Hour()*3600+clock.Minute()*60+clock.Second())*1000 + int64(clock.Nanosecond()/1e6)
			if p.txtFirst < 0 {
				p.txtFirst = stamp
			}
			const day = 24 * 60 * 60 * 1000
			for stamp+12*60*60*1000 < p.txtLast {
				stamp += day
			}
			p.txtLast = stamp
			p.offset = max(p.offset, stamp-p.txtFirst)
			at = p.info.Metadata.Started + p.offset
		}
	}
	e := Event{Kind: "text", Offset: p.offset, At: at, Sequence: p.seq, Text: cleanText(line)}
	p.seq++
	if errors.Is(err, bufio.ErrBufferFull) {
		return e, nil
	}
	return e, err
}

// Preview exposes the default/effective directory without opening arbitrary paths.
func (s *Service) Directory() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed {
		return "", ErrLocked
	}
	root := s.rootFor(s.config.Config)
	if !filepath.IsAbs(root) {
		return "", ErrFormat
	}
	return root, nil
}

type Match struct {
	Offset   int64  `json:"offset"`
	Sequence int64  `json:"sequence"`
	Text     string `json:"text"`
}

func (s *Service) Search(ctx context.Context, token, query string, input bool) ([]Match, error) {
	if len(query) > 1024 {
		return nil, ErrFormat
	}
	query = strings.ToLower(strings.TrimSpace(query))
	out := []Match{}
	if query == "" {
		return out, nil
	}
	s.mu.Lock()
	original := s.players[token]
	s.mu.Unlock()
	if original == nil {
		return nil, ErrLocked
	}
	original.mu.Lock()
	if original.closed {
		original.mu.Unlock()
		return nil, ErrLocked
	}
	scan := original.newReaderLocked()
	original.mu.Unlock()
	defer scan.close()
searching:
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		active := !s.locked && !s.closed && s.players[token] == original
		s.mu.Unlock()
		if !active {
			return nil, ErrLocked
		}
		page, err := scan.page(false)
		if err != nil {
			return nil, err
		}
		for _, event := range page.Events {
			want := "text"
			if input {
				want = "input"
			}
			if event.Kind != want {
				continue
			}
			for _, line := range strings.Split(event.Text, "\n") {
				if strings.Contains(strings.ToLower(line), query) {
					runes := []rune(line)
					out = append(out, Match{Offset: event.Offset, Sequence: event.Sequence, Text: string(runes[:min(400, len(runes))])})
					if len(out) >= 100 {
						break searching
					}
				}
			}
		}
		if page.EOF {
			break
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed || s.players[token] != original {
		return nil, ErrLocked
	}
	return out, nil
}
