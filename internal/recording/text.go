package recording

import (
	"bytes"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

const lineLimit = 8 << 10

// The screen stream retains cursor controls. Text uses a small streaming
// state machine so split escape sequences, UTF-8 and CRLF survive read boundaries.
type lineText struct {
	line      []byte
	at        time.Time
	state     byte
	returned  bool
	continued bool
}

func (l *lineText) take(continuation bool, emit func(time.Time, string)) {
	if l.at.IsZero() {
		return
	}
	line := cleanText(l.line)
	if l.continued {
		line = "〔续行〕" + line
	}
	emit(l.at, line)
	l.line = l.line[:0]
	l.at = time.Time{}
	l.continued = continuation
}

func (l *lineText) feed(data []byte, now time.Time, input bool, emit func(time.Time, string)) {
	for _, b := range data {
		switch l.state {
		case 'e':
			l.state = 0
			switch b {
			case '[':
				l.state = 'c'
			case ']', 'P', '_', '^', 'X':
				l.state = 's'
			case '(', ')', '*', '+', '#', '%', ' ', '-', '.', '/':
				l.state = 'i'
			}
			continue
		case 'i':
			l.state = 0
			continue
		case 'c':
			if b >= 0x40 && b <= 0x7e {
				l.state = 0
			}
			continue
		case 's':
			if b == 7 {
				l.state = 0
			} else if b == 27 {
				l.state = 't'
			}
			continue
		case 't':
			l.state = 0
			if b != '\\' && b != 7 {
				l.state = 's'
			}
			continue
		}
		if input && (b == 3 || b == 21) {
			clear(l.line)
			l.line = l.line[:0]
			l.at = time.Time{}
			l.returned, l.continued = false, false
			continue
		}
		if b == 27 {
			l.state = 'e'
			continue
		}
		if l.at.IsZero() {
			l.at = now
		}
		if b == '\n' && l.returned && input {
			l.returned = false
			l.at = time.Time{}
			continue
		}
		if b == '\n' || (b == '\r' && input) {
			if input {
				l.at = now
			}
			l.take(false, emit)
			l.returned = input && b == '\r'
			continue
		}
		if b == '\r' {
			l.returned = true
			continue
		}
		if l.returned && !input {
			l.line = l.line[:0]
			l.at = now
		}
		l.returned = false
		if b == 8 || b == 127 {
			_, size := utf8.DecodeLastRune(l.line)
			l.line = l.line[:len(l.line)-size]
			continue
		}
		if b >= 32 || b == 9 {
			l.line = append(l.line, b)
		}
		if len(l.line) >= lineLimit && utf8.Valid(l.line[len(l.line)-min(4, len(l.line)):]) {
			l.take(true, emit)
		} else if len(l.line) >= lineLimit+4 {
			l.take(true, emit)
		}
	}
}

func cleanText(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var out strings.Builder
	for len(data) != 0 {
		r, n := utf8.DecodeRune(data)
		if r == utf8.RuneError && n == 1 {
			fmt.Fprintf(&out, "[%02X]", data[0])
		} else {
			out.WriteRune(r)
		}
		data = data[n:]
	}
	return out.String()
}

type streamDecoder struct {
	decoder *encoding.Decoder
	carry   []byte
}

func newDecoder(name string) streamDecoder {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "utf-8", "utf8", "hex":
		return streamDecoder{}
	}
	if codec, err := htmlindex.Get(name); err == nil {
		return streamDecoder{decoder: codec.NewDecoder()}
	}
	return streamDecoder{}
}

func (d *streamDecoder) feed(data []byte) []byte {
	if d.decoder == nil {
		return data
	}
	source := append(d.carry, data...)
	target := make([]byte, len(source)*4+16)
	n, consumed, err := d.decoder.Transform(target, source, false)
	if err != nil && err != transform.ErrShortSrc {
		d.decoder.Reset()
		d.carry = nil
		return bytes.ToValidUTF8(source, []byte("�"))
	}
	d.carry = append([]byte(nil), source[consumed:]...)
	return target[:n]
}
