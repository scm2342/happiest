package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
)

// Tokens is the usage of one model answer, from the field "usage" of the answer (plan 06, "The budget").
type Tokens struct {
	// Input is the input that the provider did not read from the cache and did not write to it.
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
	// CacheRead is the input from the cache. CacheWrite is the input to the cache with the lifetime of 5 minutes,
	// CacheWrite1h with the lifetime of 1 hour.
	CacheRead    int64 `json:"cache_read,omitempty"`
	CacheWrite   int64 `json:"cache_write,omitempty"`
	CacheWrite1h int64 `json:"cache_write_1h,omitempty"`
}

// apiUsage is the field "usage" of an answer of the Messages API. A stream gives it two times: in message_start
// (the input), and in each message_delta (the output until then, and the fields that changed).
type apiUsage struct {
	Input      *int64 `json:"input_tokens"`
	Output     *int64 `json:"output_tokens"`
	CacheRead  *int64 `json:"cache_read_input_tokens"`
	CacheWrite *int64 `json:"cache_creation_input_tokens"`
	// CacheCreation divides the written tokens by the lifetime of the cache entry.
	CacheCreation *struct {
		FiveMinutes int64 `json:"ephemeral_5m_input_tokens"`
		OneHour     int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

// The limits of the meter: a longer line of a stream is not read, and a longer JSON answer is not counted.
const (
	meterLine = 1 << 20
	meterBody = 8 << 20
)

// tokenMeter reads the usage from the body of a model answer while the body goes to the session. It does not
// change the body. done gets the model and the usage one time, at the end of the body or when it is closed.
type tokenMeter struct {
	io.ReadCloser
	// stream: the body is a stream of server-sent events; else it is one JSON object.
	stream bool
	done   func(model string, t Tokens)

	buf   []byte
	skip  bool // the current line is longer than meterLine
	model string
	use   apiUsage
	once  sync.Once
}

func (m *tokenMeter) Read(p []byte) (int, error) {
	n, err := m.ReadCloser.Read(p)
	if n > 0 {
		m.feed(p[:n])
	}
	if err != nil {
		m.finish()
	}
	return n, err
}

func (m *tokenMeter) Close() error {
	m.finish()
	return m.ReadCloser.Close()
}

func (m *tokenMeter) feed(p []byte) {
	if !m.stream {
		if len(m.buf)+len(p) > meterBody {
			m.skip = true
			m.buf = nil
		}
		if !m.skip {
			m.buf = append(m.buf, p...)
		}
		return
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if len(m.buf)+len(p) > meterLine {
				m.skip, m.buf = true, m.buf[:0]
			}
			if !m.skip {
				m.buf = append(m.buf, p...)
			}
			return
		}
		if !m.skip {
			m.line(append(m.buf, p[:i]...))
		}
		m.skip, m.buf = false, m.buf[:0]
		p = p[i+1:]
	}
}

// line reads one line of a stream: the events message_start and message_delta have the usage.
func (m *tokenMeter) line(l []byte) {
	l = bytes.TrimSpace(l)
	if !bytes.HasPrefix(l, []byte("data:")) || !bytes.Contains(l, []byte(`"usage"`)) {
		return
	}
	var ev struct {
		Type    string `json:"type"`
		Message struct {
			Model string    `json:"model"`
			Usage *apiUsage `json:"usage"`
		} `json:"message"`
		Usage *apiUsage `json:"usage"`
	}
	if json.Unmarshal(bytes.TrimSpace(l[len("data:"):]), &ev) != nil {
		return
	}
	switch ev.Type {
	case "message_start":
		m.model = ev.Message.Model
		m.merge(ev.Message.Usage)
	case "message_delta":
		m.merge(ev.Usage)
	}
}

// merge takes the fields that a usage has: a later usage of a stream replaces the earlier values.
func (m *tokenMeter) merge(u *apiUsage) {
	if u == nil {
		return
	}
	if u.Input != nil {
		m.use.Input = u.Input
	}
	if u.Output != nil {
		m.use.Output = u.Output
	}
	if u.CacheRead != nil {
		m.use.CacheRead = u.CacheRead
	}
	if u.CacheWrite != nil {
		m.use.CacheWrite = u.CacheWrite
	}
	if u.CacheCreation != nil {
		m.use.CacheCreation = u.CacheCreation
	}
}

func (m *tokenMeter) finish() {
	m.once.Do(func() {
		if !m.stream && !m.skip {
			var msg struct {
				Model string    `json:"model"`
				Usage *apiUsage `json:"usage"`
			}
			if json.Unmarshal(m.buf, &msg) == nil {
				m.model = msg.Model
				m.merge(msg.Usage)
			}
		}
		m.buf = nil
		val := func(p *int64) int64 {
			if p == nil || *p < 0 {
				return 0
			}
			return *p
		}
		t := Tokens{Input: val(m.use.Input), Output: val(m.use.Output), CacheRead: val(m.use.CacheRead),
			CacheWrite: val(m.use.CacheWrite)}
		if c := m.use.CacheCreation; c != nil && c.OneHour > 0 {
			t.CacheWrite1h = c.OneHour
			if t.CacheWrite = c.FiveMinutes; m.use.CacheWrite != nil {
				t.CacheWrite = max(val(m.use.CacheWrite)-c.OneHour, 0)
			}
		}
		if t != (Tokens{}) && m.done != nil {
			m.done(m.model, t)
		}
	})
}

// isStream says if a content type is a stream of server-sent events.
func isStream(contentType string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "text/event-stream")
}
