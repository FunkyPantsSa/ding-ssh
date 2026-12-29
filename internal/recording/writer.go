package recording

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const segmentSize = 24 << 20

var errDirectoryUnavailable = errors.New("录制目录不可用")

type segmentWriter struct {
	root         *os.Root
	base         string
	events, txt  *os.File
	buffer, text *bufio.Writer
	format       *frames
	textBytes    int64
}

func openManagedRoot(path string) (*os.Root, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrFormat
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(resolved)
}

func makeSubdir(root *os.Root, path string) error {
	if err := root.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrFormat
	}
	return nil
}

func serverFolder(meta Metadata, groupKey []byte) string {
	bucket := serverBucket(meta, groupKey)
	if meta.Kind != "ssh" {
		return bucket
	}
	var label strings.Builder
	for _, r := range meta.Name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && !strings.ContainsRune(" _-@().", r) {
			r = '-'
		}
		if label.Len()+utf8.RuneLen(r) > 96 {
			break
		}
		label.WriteRune(r)
	}
	name := strings.Trim(label.String(), " .-_")
	if name == "" {
		return bucket
	}
	folder := name + "-" + bucket
	if !filepath.IsLocal(folder) {
		return bucket
	}
	return folder
}

// Keep the stable encrypted library key independent of the display name.
func serverBucket(meta Metadata, groupKey []byte) string {
	sum := sha256.Sum256([]byte(meta.Kind + "\x00" + meta.Target))
	suffix := hex.EncodeToString(sum[:8])
	if len(groupKey) > 0 {
		digest := hmac.New(sha256.New, groupKey)
		digest.Write([]byte(meta.Kind + "\x00" + meta.Target))
		return "srv-" + hex.EncodeToString(digest.Sum(nil)[:8])
	}
	if meta.Kind == "ssh" {
		return "ssh-" + suffix
	}
	label := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, meta.Name)
	label = strings.Trim(label, "-_")
	return fmt.Sprintf("%s-%s-%s", meta.Kind, label[:min(len(label), 40)], suffix)
}

func openSegment(root *os.Root, meta Metadata, at time.Time, key, salt, groupKey []byte) (*segmentWriter, error) {
	if key == nil {
		groupKey = nil
	}
	server := serverFolder(meta, groupKey)
	day := filepath.Join(server, at.Format(time.DateOnly))
	if err := makeSubdir(root, server); err != nil {
		return nil, err
	}
	if err := makeSubdir(root, day); err != nil {
		return nil, err
	}
	base := filepath.Join(day, fmt.Sprintf("%s-%03d_t%02d_%s_p%06d", at.Format("150405"), at.Nanosecond()/1e6, meta.Number, meta.ID, meta.Part))
	suffix := ".events"
	if key != nil {
		suffix = ".dingrec"
	}
	f, err := root.OpenFile(base+suffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	w := &segmentWriter{root: root, base: base, events: f, buffer: bufio.NewWriterSize(f, 64<<10)}
	w.format, err = writeHeader(w.buffer, key, salt)
	if err == nil {
		err = w.format.write(w.buffer, meta)
	}
	if err == nil {
		marker, markErr := root.OpenFile(base+".owned", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if markErr == nil {
			markErr = marker.Close()
		}
		err = markErr
	}
	if err == nil && key == nil {
		w.txt, err = root.OpenFile(base+".txt", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			w.text = bufio.NewWriterSize(w.txt, 32<<10)
		}
	}
	if err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *segmentWriter) flush() error {
	err := w.buffer.Flush()
	if w.text != nil {
		err = errors.Join(err, w.text.Flush())
	}
	return err
}

func (w *segmentWriter) seal(kind string) error {
	if err := w.close(); err != nil {
		return err
	}
	f, err := w.root.OpenFile(w.base+".sealed", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, kind)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = w.root.Remove(w.base + ".sealed")
	}
	return err
}

func (w *segmentWriter) close() error {
	err := errors.Join(w.flush(), w.events.Sync(), w.events.Close())
	if w.txt != nil {
		err = errors.Join(err, w.txt.Sync(), w.txt.Close())
	}
	return err
}

func (s *Service) writeCapture(c *Capture, w *captureWriter) {
	defer s.writers.Done()
	defer close(w.done)
	defer clear(w.key)
	err := s.runWriter(w)
	failed := err != nil || w.failed.Load()
	if failed {
		w.failed.Store(true)
	}
	s.mu.Lock()
	if c.current == w && failed {
		c.problem = true
		switch {
		case isDiskFull(err):
			c.failure = "录制磁盘空间已用完"
		case errors.Is(err, errDirectoryUnavailable), errors.Is(err, os.ErrNotExist):
			c.failure = "录制目录不可用"
		default:
			c.failure = "无法写入录制文件"
		}
		c.finishLocked(false)
	}
	delete(s.active, w.metadata.ID)
	s.mu.Unlock()
	for event := range w.events {
		s.queued.Add(-int64(len(event.Data) + len(event.Text) + 128))
	}
}

func (s *Service) runWriter(w *captureWriter) (result error) {
	path := s.rootFor(w.config)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !slices.Contains(w.roots, resolved) {
		return errDirectoryUnavailable
	}
	root, err := openManagedRoot(resolved)
	if err != nil {
		return err
	}
	defer root.Close()
	rootInfo, err := root.Stat(".")
	if err != nil {
		return err
	}
	meta := w.metadata
	meta.Part = 1
	at := meta.clock(meta.Started)
	day := at.Format(time.DateOnly)
	segment, err := openSegment(root, meta, at, w.key, w.salt, w.groupKey)
	if err != nil {
		return err
	}
	defer func() {
		if segment != nil {
			result = errors.Join(result, segment.close())
		}
	}()
	var lastOffset, seq int64
	decoder := newDecoder(meta.Encoding)
	var out lineText
	var text strings.Builder
	var textAt int64
	put := func(e Event) error {
		e.Sequence = seq
		seq++
		e.Offset = max(lastOffset, e.Offset)
		lastOffset = e.Offset
		return segment.format.write(segment.buffer, e)
	}
	addText := func(at time.Time, value string) {
		if text.Len() == 0 {
			textAt = at.UnixMilli()
		}
		fmt.Fprintf(&text, "[%s]  %s\n", strings.Replace(at.Format("15:04:05.000"), ".", ":", 1), value)
	}
	drainText := func() error {
		value := text.String()
		text.Reset()
		if segment.text != nil {
			n, err := io.WriteString(segment.text, value)
			if err != nil {
				return err
			}
			segment.textBytes += int64(n)
		}
		for value != "" {
			n := min(len(value), maxData)
			if n < len(value) {
				for n > 0 && value[n]&0xc0 == 0x80 {
					n--
				}
			}
			if err := put(Event{Kind: "text", At: textAt, Offset: lastOffset, Text: value[:n]}); err != nil {
				return err
			}
			value = value[n:]
		}
		return nil
	}
	timer := time.NewTicker(250 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case e, open := <-w.events:
			if !open {
				out.take(false, addText)
				if err := drainText(); err != nil {
					return err
				}
				kind := "end"
				if w.failed.Load() {
					kind = "gap"
				}
				now := time.Now()
				if err := put(Event{Kind: kind, At: now.UnixMilli(), Offset: now.Sub(w.start).Milliseconds()}); err != nil {
					return err
				}
				if kind == "end" {
					err := segment.seal("end")
					segment = nil
					return err
				}
				return nil
			}
			s.queued.Add(-int64(len(e.Data) + len(e.Text) + 128))
			at = meta.clock(e.At)
			newDay := at.Format(time.DateOnly)
			if segment.format.written+segment.textBytes >= segmentSize || newDay > day {
				out.take(true, addText)
				if err := drainText(); err != nil {
					return err
				}
				if err := put(Event{Kind: "rotate", At: e.At, Offset: e.Offset}); err != nil {
					return err
				}
				err = segment.seal("rotate")
				segment = nil
				if err != nil {
					return err
				}
				meta.Part++
				meta.First, meta.Offset = seq, lastOffset
				day = newDay
				segment, err = openSegment(root, meta, at, w.key, w.salt, w.groupKey)
				if err != nil {
					return err
				}
			}
			if err := put(e); err != nil {
				return err
			}
			switch e.Kind {
			case "output":
				if meta.Encoding == "hex" {
					addText(at, fmt.Sprintf("% X", e.Data))
				} else {
					out.feed(decoder.feed(e.Data), at, false, addText)
				}
			case "input":
				addText(at, "〔输入〕"+e.Text)
			case "filtered":
				addText(at, "〔已自动过滤密码〕")
			case "pause", "resume", "transfer", "transfer-end", "gap":
				out.take(true, addText)
				out = lineText{}
				decoder = newDecoder(meta.Encoding)
			}
			if err := drainText(); err != nil {
				return err
			}
		case now := <-timer.C:
			info, err := os.Stat(path)
			if err != nil || !os.SameFile(info, rootInfo) {
				return errDirectoryUnavailable
			}
			if !out.at.IsZero() && now.UnixMilli()-out.at.UnixMilli() >= 1500 {
				out.take(true, addText)
				if err := drainText(); err != nil {
					return err
				}
			}
			if err := segment.flush(); err != nil {
				return err
			}
		}
	}
}
