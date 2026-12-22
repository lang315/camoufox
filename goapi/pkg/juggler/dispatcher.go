package juggler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// rawEnvelope captures the union of request, response and event shapes
// produced by browser/additions/juggler/protocol/Dispatcher.js.
//
// Request  (client → browser): {id, method, params, sessionId?}
// Response (browser → client): {id, sessionId, result | error}
// Event    (browser → client): {method, params, sessionId}
type rawEnvelope struct {
	ID        uint64           `json:"id,omitempty"`
	SessionID string           `json:"sessionId,omitempty"`
	Method    string           `json:"method,omitempty"`
	Params    json.RawMessage  `json:"params,omitempty"`
	Result    json.RawMessage  `json:"result,omitempty"`
	Error     *ProtocolError   `json:"error,omitempty"`
}

// ProtocolError mirrors the {message, data} payload from Dispatcher.js.
type ProtocolError struct {
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

func (e *ProtocolError) Error() string {
	if e.Data != "" {
		return fmt.Sprintf("juggler: %s (%s)", e.Message, e.Data)
	}
	return "juggler: " + e.Message
}

// Event is a server-pushed notification dispatched to subscribers.
type Event struct {
	SessionID string
	Method    string
	Params    json.RawMessage
}

// EventHandler receives push events. Handlers must not block; offload
// expensive work to their own goroutine.
type EventHandler func(Event)

// Subscription identifies a registered handler. Pass to Connection.Off
// to deregister.
type Subscription struct {
	method string
	id     uint64
}

// Connection is a request/response/event multiplexer over a Pipe.
// All exported methods are safe for concurrent use.
type Connection struct {
	pipe *Pipe

	nextID atomic.Uint64

	pendingMu sync.Mutex
	pending   map[uint64]chan *rawEnvelope

	subsMu    sync.RWMutex
	nextSubID atomic.Uint64
	subs      map[string]map[uint64]EventHandler // method → id→handler, "" key is wildcard

	holdMu sync.Mutex
	holds  map[string]*sessionHold // sessionId → events buffered since its attach

	recent atomic.Pointer[recentLog] // nil unless KeepRecent was called

	closeOnce sync.Once
	closed    chan struct{}
	closeErr  error
}

// sessionHold buffers the events a freshly attached session emits
// between Browser.attachedToTarget and the moment its owner finishes
// registering handlers. Handlers are keyed by method only, so an event
// that arrives inside that window matches nothing and would otherwise
// be dropped by deliverEvent -- which is how a new page could lose its
// first Page.frameAttached / Runtime.executionContextCreated.
type sessionHold struct {
	queue []Event
	at    time.Time
}

const (
	// sessionHoldTTL bounds an unclaimed hold (attach for a target the
	// client never wraps, or a NewPage that failed after the attach).
	sessionHoldTTL = 30 * time.Second
	// sessionHoldMax caps one hold's queue. Owners claim within
	// microseconds, so this is a safety valve, not a working limit;
	// events past it are dropped, as they were before buffering existed.
	sessionHoldMax = 256

	attachedToTargetMethod = "Browser.attachedToTarget"
)

// NewConnection starts a reader goroutine and returns a ready connection.
func NewConnection(p *Pipe) *Connection {
	c := &Connection{
		pipe:    p,
		pending: make(map[uint64]chan *rawEnvelope),
		subs:    make(map[string]map[uint64]EventHandler),
		holds:   make(map[string]*sessionHold),
		closed:  make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Done returns a channel that is closed when the connection is torn down.
func (c *Connection) Done() <-chan struct{} { return c.closed }

// Err returns why the connection ended, once it has: nil after Close or a clean
// end of the pipe.
func (c *Connection) Err() error {
	select {
	case <-c.closed:
		return c.closeErr
	default:
		return nil
	}
}

// Call sends a request and blocks until a matching response arrives
// or the context is canceled. sessionID may be empty for root-session
// calls (e.g. Browser.* methods).
func (c *Connection) Call(ctx context.Context, sessionID, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)

	var rawParams json.RawMessage
	if params != nil {
		buf, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("juggler: marshal params for %s: %w", method, err)
		}
		rawParams = buf
	}

	ch := make(chan *rawEnvelope, 1)
	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	envelope := rawEnvelope{
		ID:        id,
		SessionID: sessionID,
		Method:    method,
		Params:    rawParams,
	}
	if err := c.pipe.SendJSON(envelope); err != nil {
		// Part of a frame may be written: nothing can follow it.
		c.close(err)
		return nil, err
	}
	c.note('>', &envelope)

	select {
	case env := <-ch:
		if env.Error != nil {
			return nil, env.Error
		}
		return env.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closed:
		if c.closeErr != nil {
			return nil, c.closeErr
		}
		return nil, errors.New("juggler: connection closed")
	}
}

// On registers an event handler for the given method (e.g.
// "Browser.attachedToTarget"). Pass "" to receive every event.
// The returned Subscription can be passed to Off to deregister.
func (c *Connection) On(method string, h EventHandler) Subscription {
	id := c.nextSubID.Add(1)
	c.subsMu.Lock()
	defer c.subsMu.Unlock()
	bucket := c.subs[method]
	if bucket == nil {
		bucket = make(map[uint64]EventHandler)
		c.subs[method] = bucket
	}
	bucket[id] = h
	return Subscription{method: method, id: id}
}

// ReplaySession delivers, in arrival order, every event that landed for
// sessionID between its Browser.attachedToTarget and now, then resumes
// live delivery for it. Call it exactly once, straight after registering
// the handlers for a session named by an attach event; calling it for an
// unknown or already-claimed session is a no-op.
func (c *Connection) ReplaySession(sessionID string) {
	if sessionID == "" {
		return
	}
	// Held while dispatching so the read loop, which takes the same
	// lock in holdEvent, cannot interleave a newer event ahead of the
	// replayed ones.
	c.holdMu.Lock()
	defer c.holdMu.Unlock()
	h := c.holds[sessionID]
	delete(c.holds, sessionID)
	c.sweepHoldsLocked(time.Now())
	if h == nil {
		return
	}
	for _, ev := range h.queue {
		c.dispatch(ev)
	}
}

// beginHold starts buffering sessionID's events. Called from the read
// loop before the attach event itself is dispatched, so the hold is in
// place before the client can even learn the session id.
func (c *Connection) beginHold(sessionID string) {
	if sessionID == "" {
		return
	}
	now := time.Now()
	c.holdMu.Lock()
	defer c.holdMu.Unlock()
	c.sweepHoldsLocked(now)
	if _, ok := c.holds[sessionID]; !ok {
		c.holds[sessionID] = &sessionHold{at: now}
	}
}

// holdEvent buffers ev if its session is still held, reporting whether
// it took ownership of the event.
func (c *Connection) holdEvent(ev Event) bool {
	if ev.SessionID == "" {
		return false
	}
	c.holdMu.Lock()
	defer c.holdMu.Unlock()
	h := c.holds[ev.SessionID]
	if h == nil {
		return false
	}
	if len(h.queue) < sessionHoldMax {
		h.queue = append(h.queue, ev)
	}
	return true
}

func (c *Connection) sweepHoldsLocked(now time.Time) {
	for id, h := range c.holds {
		if now.Sub(h.at) > sessionHoldTTL {
			delete(c.holds, id)
		}
	}
}

func sessionIDFromAttach(params json.RawMessage) string {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return ""
	}
	return p.SessionID
}

// Off deregisters a handler returned from On. No-op for the zero Subscription.
func (c *Connection) Off(sub Subscription) {
	if sub.id == 0 {
		return
	}
	c.subsMu.Lock()
	defer c.subsMu.Unlock()
	if bucket := c.subs[sub.method]; bucket != nil {
		delete(bucket, sub.id)
	}
}

// Close terminates the read loop and the underlying pipe.
func (c *Connection) Close() error {
	c.close(nil)
	return nil
}

// close ends the connection for reason, unless it has already ended.
func (c *Connection) close(reason error) {
	c.closeOnce.Do(func() {
		c.closeErr = reason
		close(c.closed)
		if c.pipe != nil {
			_ = c.pipe.Close()
		}
	})
}

// readLoop ends by closing closed, which fails every pending call: a caller
// whose call the browser's exit failed therefore sees Done closed.
func (c *Connection) readLoop() {
	var reason error
	defer func() {
		c.closeOnce.Do(func() {
			c.closeErr = reason
			close(c.closed)
		})
	}()
	for {
		msg, err := c.pipe.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				reason = err
			}
			return
		}
		var env rawEnvelope
		if err := json.Unmarshal(msg, &env); err != nil {
			reason = fmt.Errorf("juggler: decode envelope: %w (payload=%q)", err, msg)
			return
		}
		c.note('<', &env)
		if env.ID != 0 {
			c.deliverResponse(env)
			continue
		}
		c.deliverEvent(env)
	}
}

func (c *Connection) deliverResponse(env rawEnvelope) {
	c.pendingMu.Lock()
	ch := c.pending[env.ID]
	c.pendingMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- &env:
	default:
	}
}

func (c *Connection) deliverEvent(env rawEnvelope) {
	ev := Event{SessionID: env.SessionID, Method: env.Method, Params: env.Params}
	if env.Method == attachedToTargetMethod {
		c.beginHold(sessionIDFromAttach(env.Params))
	} else if c.holdEvent(ev) {
		return
	}
	c.dispatch(ev)
}

func (c *Connection) dispatch(ev Event) {
	c.subsMu.RLock()
	var handlers []EventHandler
	for _, h := range c.subs[ev.Method] {
		handlers = append(handlers, h)
	}
	for _, h := range c.subs[""] {
		handlers = append(handlers, h)
	}
	c.subsMu.RUnlock()
	for _, h := range handlers {
		h(ev)
	}
}
