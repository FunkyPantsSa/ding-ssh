package recording

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"time"

	"ding-ssh/internal/cryptox"
)

const (
	encryptedMagic = "DINGREC1"
	plainMagic     = "DINGEVT1"
	maxFrame       = 256 << 10
	maxData        = 32 << 10
)

var (
	ErrPassword = errors.New("录制密码错误或录制文件已损坏")
	ErrFormat   = errors.New("录制格式无效或不受支持")
	ErrLocked   = errors.New("录制已锁定")
)

type Event struct {
	Sequence int64  `json:"sequence"`
	At       int64  `json:"at"`
	Offset   int64  `json:"offset"`
	Kind     string `json:"kind"`
	Data     []byte `json:"data,omitempty"`
	Text     string `json:"text,omitempty"`
	Cols     int    `json:"cols,omitempty"`
	Rows     int    `json:"rows,omitempty"`
}

type Metadata struct {
	OutputOnly bool   `json:"outputOnly,omitempty"`
	ID         string `json:"id"`
	Previous   string `json:"previous,omitempty"`
	Kind       string `json:"kind"`
	Target     string `json:"target"`
	Name       string `json:"name"`
	Encoding   string `json:"encoding"`
	Number     uint64 `json:"number"`
	Part       int    `json:"part"`
	Started    int64  `json:"started"`
	Zone       int    `json:"zone"`
	Midway     bool   `json:"midway"`
	First      int64  `json:"first"`
	Offset     int64  `json:"offset"`
}

func (m Metadata) clock(ms int64) time.Time {
	return time.UnixMilli(ms).In(time.FixedZone("", m.Zone))
}

type frames struct {
	cipher  cipher.AEAD
	index   uint64
	written int64
}

func newCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (f *frames) aad() []byte {
	var data [16]byte
	copy(data[:], encryptedMagic)
	binary.BigEndian.PutUint64(data[8:], f.index)
	return data[:]
}

func writeHeader(w io.Writer, key, salt []byte) (*frames, error) {
	if key == nil {
		_, err := io.WriteString(w, plainMagic)
		return &frames{}, err
	}
	wrapper, err := newCipher(key)
	if err != nil {
		return nil, err
	}
	dataKey := make([]byte, 32)
	rand.Read(dataKey)
	defer clear(dataKey)
	wrapped := wrapper.Seal(nil, nil, dataKey, append([]byte(encryptedMagic), salt...))
	if _, err := w.Write(append(append([]byte(encryptedMagic), salt...), wrapped...)); err != nil {
		return nil, err
	}
	gcm, err := newCipher(dataKey)
	return &frames{cipher: gcm}, err
}

func readHeader(r io.Reader, password string, cached map[[16]byte][]byte) (*frames, error) {
	var magic [8]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return nil, ErrFormat
	}
	switch string(magic[:]) {
	case plainMagic:
		return &frames{}, nil
	case encryptedMagic:
	default:
		return nil, ErrFormat
	}
	var salt [16]byte
	var wrapped [32 + 28]byte
	if _, err := io.ReadFull(r, salt[:]); err != nil {
		return nil, ErrFormat
	}
	if _, err := io.ReadFull(r, wrapped[:]); err != nil {
		return nil, ErrFormat
	}
	key := cached[salt]
	if key == nil {
		if password == "" {
			return nil, ErrLocked
		}
		if len(cached) >= 8 {
			return nil, ErrFormat
		}
		key = cryptox.DeriveKey(password, salt[:])
		cached[salt] = key
	}
	wrapper, err := newCipher(key)
	if err != nil {
		return nil, ErrFormat
	}
	dataKey, err := wrapper.Open(nil, nil, wrapped[:], append(magic[:], salt[:]...))
	if err != nil {
		return nil, ErrPassword
	}
	defer clear(dataKey)
	gcm, err := newCipher(dataKey)
	return &frames{cipher: gcm}, err
}

func (f *frames) write(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if f.cipher != nil {
		data = f.cipher.Seal(nil, nil, data, f.aad())
	}
	if len(data) == 0 || len(data) > maxFrame {
		return ErrFormat
	}
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(data)))
	if _, err := w.Write(length[:]); err != nil {
		return err
	}
	_, err = w.Write(data)
	if err == nil {
		f.written += int64(len(data) + len(length))
	}
	f.index++
	return err
}

func (f *frames) read(r *bufio.Reader, target any) error {
	var length [4]byte
	if _, err := io.ReadFull(r, length[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(length[:])
	if n == 0 || n > maxFrame {
		return ErrFormat
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	if f.cipher != nil {
		var err error
		data, err = f.cipher.Open(data[:0], nil, data, f.aad())
		if err != nil {
			return ErrPassword
		}
		defer clear(data)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return ErrFormat
	}
	f.index++
	return nil
}

func validEvent(e Event) bool {
	if e.Offset < 0 || len(e.Data) > maxData || len(e.Text) > maxData {
		return false
	}
	switch e.Kind {
	case "resize":
		return e.Cols > 0 && e.Cols <= 500 && e.Rows > 0 && e.Rows <= 300 && len(e.Data) == 0
	case "output":
		return len(e.Data) != 0
	case "text", "input", "filtered", "pause", "resume", "transfer", "transfer-end", "end", "rotate", "gap":
		return len(e.Data) == 0
	}
	return false
}
