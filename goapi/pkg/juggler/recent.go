package juggler

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// recentParamsMax bounds the params, result or error text kept for each message.
const recentParamsMax = 160

type recentMsg struct {
	at      time.Time
	dir     byte // '>' sent, '<' received
	id      uint64
	session string
	method  string
	body    string
}

// recentLog is a ring of the last messages on a Connection.
type recentLog struct {
	mu   sync.Mutex
	msgs []recentMsg
	next int // index of the oldest message once the ring is full
}

// KeepRecent starts recording the last n messages, sent and received, for Recent.
// A connection that never calls it records nothing.
func (c *Connection) KeepRecent(n int) {
	c.recent.Store(&recentLog{msgs: make([]recentMsg, 0, n)})
}

func (c *Connection) note(dir byte, env *rawEnvelope) {
	r := c.recent.Load()
	if r == nil {
		return
	}
	body := string(env.Params)
	switch {
	case env.Error != nil:
		body = "error: " + env.Error.Message
	case env.Result != nil:
		body = string(env.Result)
	}
	if len(body) > recentParamsMax {
		body = body[:recentParamsMax] + "..."
	}
	m := recentMsg{at: time.Now(), dir: dir, id: env.ID, session: env.SessionID, method: env.Method, body: body}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.msgs) < cap(r.msgs) {
		r.msgs = append(r.msgs, m)
		return
	}
	r.msgs[r.next] = m
	r.next = (r.next + 1) % len(r.msgs)
}

// Recent lists the last messages KeepRecent recorded, oldest first, one per line:
// the time, > for a request and < for a reply or event, the request id, the session,
// the method, and the start of its params, result or error. It is "" when nothing is kept.
func (c *Connection) Recent() string {
	r := c.recent.Load()
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for i := range r.msgs {
		m := r.msgs[(r.next+i)%len(r.msgs)]
		fmt.Fprintf(&b, "%s %c id=%d session=%s %s %s\n", m.at.Format("15:04:05.000"), m.dir, m.id, m.session, m.method, m.body)
	}
	return b.String()
}
