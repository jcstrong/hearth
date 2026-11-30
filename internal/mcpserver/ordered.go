package mcpserver

import (
	"context"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Calls are ordered here, at the transport, because nothing above it can do
// it: the SDK reads a call, hands it to its own goroutine and reads the next
// one at once, so two calls written back to back run concurrently and in
// whichever order the scheduler likes. A lock in a middleware only keeps them
// from interleaving; which one enters first is still up to the scheduler.
//
// The connection below holds every call after the first until the one before
// it has ended. One call is in the server's pipeline at a time, so calls run
// in wire order.

// methodSubscriptionsListen is the long-lived call of the stateless
// protocol: it stays open for the whole session and must not hold up the
// calls the client sends next to it.
const methodSubscriptionsListen = "subscriptions/listen"

// gated reports whether a call of this method waits for the call before it.
func gated(method string) bool { return method != methodSubscriptionsListen }

// callGate is the ordering state of one connection: which call is in the
// pipeline, and whether it has reached the receiving middleware yet.
type callGate struct {
	mu      sync.Mutex
	id      jsonrpc.ID    // the call in the pipeline; invalid when there is none
	entered bool          // it reached the receiving middleware
	idle    chan struct{} // closed when that call has ended; nil while none is in
}

func newCallGate() *callGate { return &callGate{} }

// begin makes id the call in the pipeline. The caller has waited for the
// previous one to end.
func (g *callGate) begin(id jsonrpc.ID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.id, g.entered, g.idle = id, false, make(chan struct{})
}

// await blocks while a call is in the pipeline, until stop is closed.
func (g *callGate) await(stop <-chan struct{}) error {
	g.mu.Lock()
	idle := g.idle
	g.mu.Unlock()
	if idle == nil {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-stop:
		return mcp.ErrConnectionClosed
	}
}

// enter notes that the call reached the receiving middleware. From here on
// only the middleware returning ends it.
func (g *callGate) enter() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.idle != nil {
		g.entered = true
	}
}

// leave ends the call: the receiving middleware returned.
func (g *callGate) leave() {
	g.mu.Lock()
	g.end()
	g.mu.Unlock()
}

// answered ends the call when id is the response the SDK wrote for it. A call
// the SDK rejects before the middleware ever sees it (unknown method, bad
// arguments) is only ever announced by its response, so that response is what
// releases the next call. The ID is matched so the late response of an
// earlier call cannot release this one.
func (g *callGate) answered(id jsonrpc.ID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	// A duplicate request ID is rejected with the ID cleared; that response
	// belongs to no call but this one.
	if g.idle == nil || (id.IsValid() && (g.entered || id != g.id)) {
		return
	}
	g.end()
}

// end closes the pipeline; the caller holds mu.
func (g *callGate) end() {
	if g.idle != nil {
		close(g.idle)
		g.idle = nil
	}
}

// middleware reports to the gate when a call enters the handler chain and
// when that chain returns. Notifications pass by untouched: they are not
// calls, and a cancellation must reach a running handler whatever the gate
// holds.
func (g *callGate) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if !gated(method) || strings.HasPrefix(method, "notifications/") {
			return next(ctx, method, req)
		}
		g.enter()
		defer g.leave()
		return next(ctx, method, req)
	}
}

// transport wraps t with the gate's ordering.
func (g *callGate) transport(t mcp.Transport) mcp.Transport {
	return &orderedTransport{Transport: t, gate: g}
}

// orderedTransport wraps a transport so its connection orders calls.
type orderedTransport struct {
	mcp.Transport
	gate *callGate
}

func (t *orderedTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	c, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &orderedConn{Connection: c, gate: t.gate, closed: make(chan struct{})}, nil
}

// SupportsProtocolVersion keeps the declaration of the wrapped transport. A
// transport without the interface supports every version, and so does this
// wrapper over it.
func (t *orderedTransport) SupportsProtocolVersion(version string) bool {
	if p, ok := t.Transport.(mcp.ProtocolVersionSupporter); ok {
		return p.SupportsProtocolVersion(version)
	}
	return true
}

// orderedConn is the connection the SDK reads and writes through.
type orderedConn struct {
	mcp.Connection
	gate   *callGate
	closed chan struct{}
	once   sync.Once
}

// Read hands over the next message. Notifications and responses go straight
// through, so a cancellation or a reply the running call is waiting for is
// never delayed. A call that arrives while another one is in the pipeline has
// been read already but is held back here until that one has ended.
func (c *orderedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if err != nil {
		return nil, err
	}
	req, ok := msg.(*jsonrpc.Request)
	if !ok || !req.IsCall() || !gated(req.Method) {
		return msg, nil
	}
	if err := c.gate.await(c.closed); err != nil {
		return c.Connection.Read(ctx) // closing: let the delegate say so
	}
	c.gate.begin(req.ID)
	return msg, nil
}

// Write passes the message on and tells the gate which call was answered. The
// gate hears about it even when the write failed: the connection is going
// down, and nothing would ever release the held call otherwise.
func (c *orderedConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	err := c.Connection.Write(ctx, msg)
	if resp, ok := msg.(*jsonrpc.Response); ok {
		c.gate.answered(resp.ID)
	}
	return err
}

// Close unblocks a Read that is holding a call, then closes the delegate.
func (c *orderedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Connection.Close()
}
