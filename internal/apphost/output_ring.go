package apphost

import "encoding/binary"

// outputRing keeps the most recent terminal bytes by absolute byte offset.
// The owner serializes reads and writes. Frames belong to the transport:
// no pending send may alias memory that the next append will overwrite.
type outputRing struct {
	data []byte
	end  uint64
	size int
}

const terminalReplayBytes = 256 << 10

func (r *outputRing) append(data []byte) {
	if len(r.data) == 0 {
		r.data = make([]byte, terminalReplayBytes)
	}
	if len(data) >= len(r.data) {
		r.end += uint64(len(data) - len(r.data))
		data = data[len(data)-len(r.data):]
	}
	n := copy(r.data[r.end%uint64(len(r.data)):], data)
	copy(r.data, data[n:])
	r.end += uint64(len(data))
	r.size = min(len(r.data), r.size+len(data))
}

// frame may return a later start than requested. Readers report the gap to
// the user rather than silently stitching unrelated terminal bytes together.
func (r *outputRing) frame(offset uint64) []byte {
	start := max(r.end-uint64(r.size), min(offset, r.end))
	frame := make([]byte, 8+int(r.end-start))
	binary.BigEndian.PutUint64(frame, start)
	if start < r.end {
		n := copy(frame[8:], r.data[start%uint64(len(r.data)):])
		copy(frame[8+n:], r.data)
	}
	return frame
}

func (r *outputRing) resize(limit int) {
	if len(r.data) == limit {
		return
	}
	next := outputRing{data: make([]byte, limit), end: r.end - uint64(r.size)}
	if r.size > 0 {
		next.append(r.frame(0)[8:])
	}
	*r = next
}
