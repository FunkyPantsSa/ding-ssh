package recording

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompressedRecordingFrames(t *testing.T) {
	event := Event{Kind: "output", Data: bytes.Repeat([]byte("service ready  200 OK\r\n"), 1000)}
	raw, _ := json.Marshal(event)
	for _, encrypted := range []bool{false, true} {
		var key []byte
		var salt [16]byte
		if encrypted {
			key = bytes.Repeat([]byte{1}, 32)
		}
		var buf bytes.Buffer
		writer, err := writeHeader(&buf, key, salt[:])
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.write(&buf, event); err != nil {
			t.Fatal(err)
		}
		t.Logf("encrypted=%v: JSON %d bytes, stored frame %d bytes", encrypted, len(raw), writer.written)
		if writer.written >= int64(len(raw)/2) {
			t.Fatal("repetitive output did not compress")
		}
		reader := bufio.NewReader(&buf)
		format, err := readHeader(reader, "", map[[16]byte][]byte{salt: key})
		if err != nil {
			t.Fatal(err)
		}
		var got Event
		if err := format.read(reader, &got); err != nil || !bytes.Equal(got.Data, event.Data) {
			t.Fatalf("read %v", err)
		}
	}
	oversized, err := compressFrame(bytes.Repeat([]byte("x"), maxFrame+1))
	if err != nil || oversized[0] != 0 {
		t.Fatal("bad compressed fixture")
	}
	for _, bad := range [][]byte{oversized[1:], oversized[1:10]} {
		if _, err := expandFrame(bad); !errors.Is(err, ErrFormat) {
			t.Fatal("invalid stream accepted")
		}
	}
}

func TestLegacyFrames(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		var buf bytes.Buffer
		var salt [16]byte
		key := bytes.Repeat([]byte{2}, 32)
		old := frames{legacy: true}
		if encrypted {
			wrapper, _ := newCipher(key)
			buf.WriteString("DINGREC1")
			buf.Write(salt[:])
			buf.Write(wrapper.Seal(nil, nil, key, buf.Bytes()))
			old.cipher, _ = newCipher(key)
		} else {
			buf.WriteString("DINGEVT1")
		}
		value := Event{Kind: "text", Text: strings.Repeat("旧记录", 128)}
		if err := old.write(&buf, value); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(&buf)
		format, err := readHeader(reader, "", map[[16]byte][]byte{salt: key})
		if err != nil {
			t.Fatal(err)
		}
		var got Event
		if err := format.read(reader, &got); err != nil || got.Text != value.Text {
			t.Fatalf("legacy frame lost: %v", err)
		}
	}
}

func TestSSHNamedFolders(t *testing.T) {
	for _, format := range []string{"plain", "encrypted"} {
		s, root := newTestService(t, nil)
		pwd := ""
		if format == "encrypted" {
			pwd = "fixture-password"
		}
		enable(t, s, root, format, pwd)
		c := s.Begin(Terminal{SessionID: "foo", Kind: "ssh", Target: "target", Name: "生产/数据库: 01"})
		c.Output([]byte(strings.Repeat("hello ", 800) + "\n"))
		play, events := closeAndRead(t, s, c, pwd)
		if !strings.Contains(outputOf(events), "hello") {
			t.Fatal("output missing")
		}
		ext := ".events"
		if format == "encrypted" {
			ext = ".dingrec"
		}
		dir := filepath.Base(filepath.Dir(filepath.Dir(matching(t, root, ext)[0])))
		if !strings.HasPrefix(dir, "生产-数据库- 01-") {
			t.Fatalf("unexpected folder %q", dir)
		}
		reopened, err := s.Open(play.Metadata.ID, pwd)
		if err != nil {
			t.Fatal(err)
		}
		matches, err := s.Search(t.Context(), reopened.Token, "hello", false)
		s.ClosePlayer(reopened.Token)
		if err != nil || len(matches) == 0 {
			t.Fatalf("missing search result: %v", err)
		}
	}
	for _, name := range []string{"../../", "中文" + strings.Repeat("中", 100), "\\*?:", "a.b 123", "srv-xxx"} {
		dir := serverFolder(Metadata{Kind: "ssh", Name: name}, nil)
		if !utf8.ValidString(dir) || !filepath.IsLocal(dir) || filepath.Base(dir) != dir || len(dir) > 120 || (!namedSSHFolder.MatchString(dir) && !folderName.MatchString(dir)) {
			t.Fatalf("bad folder %q", dir)
		}
	}
}
