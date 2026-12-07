package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

type memTailnet struct{ raw string }

func (m *memTailnet) Status(context.Context) (tailscale.Status, error) {
	st := tailscale.Status{BackendState: "Running", CertDomains: []string{"box.ts.net"}}
	st.Self.DNSName = "box.ts.net."
	return st, nil
}
func (m *memTailnet) GetServeConfig(context.Context) ([]byte, string, error) {
	return []byte(m.raw), "1", nil
}
func (m *memTailnet) SetServeConfig(_ context.Context, raw []byte, _ string) error {
	m.raw = string(raw)
	return nil
}
func (m *memTailnet) Refused(context.Context) (bool, error) { return false, nil }

type prober map[int]netprobe.Binding

func (p prober) Probe(_ context.Context, port int) (netprobe.Binding, error) {
	if b, ok := p[port]; ok {
		return b, nil
	}
	return netprobe.NotListening, nil
}

// connect wires a real MCP client to the server over an in-memory transport.
func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"},
		Prober: prober{5199: netprobe.Loopback, 6000: netprobe.AllInterfaces},
	})
	srv := New(Static(svc))
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func text(t *testing.T, r *mcp.CallToolResult) string {
	t.Helper()
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestToolsAreListedWithDescriptions(t *testing.T) {
	cs := connect(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, tl := range res.Tools {
		got[tl.Name] = tl.Description
	}
	for _, name := range []string{"app_list", "app_publish", "app_unpublish"} {
		if got[name] == "" {
			t.Errorf("tool %s missing or has no description", name)
		}
	}
	if !strings.Contains(got["app_publish"], "127.0.0.1") {
		t.Error("app_publish description must state the loopback precondition")
	}
}

func TestPublishListUnpublishOverMCP(t *testing.T) {
	cs := connect(t)
	ctx := context.Background()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_publish", Arguments: map[string]any{
		"name": "Demo", "port": 5199, "owner": "openclaw",
	}})
	if err != nil || res.IsError {
		t.Fatalf("publish: err=%v res=%+v", err, res)
	}
	var pub struct {
		App struct {
			ID        string `json:"id"`
			RemoteURL string `json:"remote_url"`
			Source    string `json:"source"`
		} `json:"app"`
		NotifyKey string `json:"notify_key"`
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &pub); err != nil {
		t.Fatal(err)
	}
	if pub.App.ID != "demo" || pub.App.RemoteURL != "https://box.ts.net:5199/" || pub.App.Source != "mcp" || pub.NotifyKey == "" {
		t.Fatalf("structured = %s", raw)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list"})
	if err != nil || res.IsError {
		t.Fatalf("list: err=%v res=%+v", err, res)
	}
	if strings.Contains(text(t, res), pub.NotifyKey) {
		t.Fatal("notify key leaked through app_list")
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_unpublish", Arguments: map[string]any{"id": "demo"}})
	if err != nil || res.IsError {
		t.Fatalf("unpublish: err=%v res=%+v", err, res)
	}
}

func TestErrorsAreParseableWithFixHint(t *testing.T) {
	cs := connect(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "app_publish", Arguments: map[string]any{
		"name": "x", "port": 6000,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("binding to 0.0.0.0 must be a tool error")
	}
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		FixHint string `json:"fix_hint"`
	}
	if err := json.Unmarshal([]byte(text(t, res)), &e); err != nil {
		t.Fatalf("error text is not JSON: %q", text(t, res))
	}
	if e.Code != "port_bound_to_all_interfaces" || e.FixHint == "" {
		t.Fatalf("got %+v", e)
	}
}

// The handshake must not depend on the database: tools/list works even when
// the services cannot be built, and a tool call then fails with a parseable
// error instead of hanging.
func TestHandshakeDoesNotNeedServices(t *testing.T) {
	ctx := context.Background()
	called := 0
	srv := New(func(context.Context) (*service.Services, error) {
		called++
		return nil, herr.New("store_open_failed", "cannot open database", "check the data directory")
	})
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	if _, err := cs.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatalf("provider called %d times during handshake and tools/list, want 0", called)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list"})
	if err != nil || !res.IsError {
		t.Fatalf("err=%v res=%+v, want a tool error", err, res)
	}
	var e struct {
		Code string `json:"code"`
	}
	if json.Unmarshal([]byte(text(t, res)), &e) != nil || e.Code != "store_open_failed" {
		t.Fatalf("error text = %q", text(t, res))
	}
}

type fakeOutlet struct{ sent []outlet.Message }

func (f *fakeOutlet) Send(_ context.Context, _ outlet.Device, m outlet.Message) error {
	f.sent = append(f.sent, m)
	return nil
}

func TestNotifyToolOverMCP(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fo := &fakeOutlet{}
	svc := service.New(service.Deps{Store: st, Outlet: fo, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{5199: netprobe.Loopback}})
	if _, err := svc.Apps.Publish(ctx, service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := New(Static(svc)).Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tools, _ := cs.ListTools(ctx, nil)
	found := false
	for _, tl := range tools.Tools {
		if tl.Name == "notify" {
			found = true
		}
	}
	if !found {
		t.Fatal("notify tool is not registered")
	}

	// no Bark/WebPush device yet: records in bell center with no_outlet=true
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "notify", Arguments: map[string]any{"app_id": "demo", "title": "hi"}})
	if err != nil || res.IsError {
		t.Fatalf("err=%v res=%+v", err, res)
	}
	var noOut struct {
		ID       int64  `json:"id"`
		NoOutlet bool   `json:"no_outlet"`
		Warning  string `json:"warning"`
	}
	if json.Unmarshal([]byte(text(t, res)), &noOut) != nil || noOut.ID <= 0 || !noOut.NoOutlet || noOut.Warning == "" {
		t.Fatalf("no_outlet response = %q", text(t, res))
	}

	if _, err := svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "notify", Arguments: map[string]any{"app_id": "demo", "title": "hi", "body": "b", "level": "passive"}})
	if err != nil || res.IsError {
		t.Fatalf("err=%v res=%+v text=%s", err, res, text(t, res))
	}
	if len(fo.sent) != 1 || fo.sent[0].Title != "hi" || fo.sent[0].Level != "passive" {
		t.Fatalf("sent = %+v", fo.sent)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(raw), "DEVICEKEY") {
		t.Fatalf("result leaks the device key: %s", raw)
	}
}

// ---- call ordering (D2) ----

// orderProbe records what the tools of the ordering tests did, in the order
// they did it.
type orderProbe struct {
	mu      sync.Mutex
	events  []string
	release chan struct{} // closed to let a blocking call finish
}

func newOrderProbe() *orderProbe { return &orderProbe{release: make(chan struct{})} }

func (p *orderProbe) add(event string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, event)
}

func (p *orderProbe) snapshot() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.events...)
}

func (p *orderProbe) log() string { return strings.Join(p.snapshot(), ",") }

// addOrderProbe registers a tool that reports when it starts and ends. With
// block it waits until the probe is released, or until its call is cancelled.
func addOrderProbe(srv *mcp.Server, p *orderProbe) {
	mcp.AddTool(srv, &mcp.Tool{Name: "order_probe", Description: "Records when a call starts and ends; for tests."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
			Label string `json:"label"`
			Block bool   `json:"block,omitempty"`
		}) (*mcp.CallToolResult, string, error) {
			p.add("start:" + in.Label)
			if in.Block {
				select {
				case <-p.release:
				case <-ctx.Done():
					p.add("cancelled:" + in.Label)
					return nil, "", ctx.Err()
				}
			}
			p.add("end:" + in.Label)
			return nil, "ok " + in.Label, nil
		})
}

// idInt and idStr build request IDs the way the wire decoder does.
func idInt(n int64) jsonrpc.ID {
	id, err := jsonrpc.MakeID(float64(n))
	if err != nil {
		panic(err)
	}
	return id
}

func idStr(v string) jsonrpc.ID {
	id, err := jsonrpc.MakeID(v)
	if err != nil {
		panic(err)
	}
	return id
}

// rawWire talks JSON-RPC to the server by hand, so a test decides exactly
// what is written and when. Responses are collected as they arrive.
type rawWire struct {
	t    *testing.T
	ctx  context.Context
	conn mcp.Connection
	next int64

	mu       sync.Mutex
	arrived  map[string]*jsonrpc.Response
	order    []jsonrpc.ID // the order the responses arrived in
	overflow []jsonrpc.Message
}

// connectOrdered wires a raw client to a server ordered like the one behind
// `hearth mcp`, runs the handshake and returns the wire. setup registers
// extra tools before the connection is made.
func connectOrdered(t *testing.T, get Provider, setup func(*mcp.Server)) *rawWire {
	t.Helper()
	ctx := context.Background()
	gate := newCallGate()
	srv := newServer(get, gate)
	if setup != nil {
		setup(srv)
	}
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, gate.transport(stt), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	conn, err := ct.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	w := &rawWire{t: t, ctx: ctx, conn: conn, arrived: map[string]*jsonrpc.Response{}}

	// The handshake every MCP client starts with.
	id := w.newID()
	w.send("initialize", &id, map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "0"},
	})
	if res := w.answer(id); res.Error != nil {
		t.Fatalf("initialize: %+v", res.Error)
	}
	w.notify("notifications/initialized", nil)
	w.mu.Lock()
	w.order = nil // the arrival order a test looks at starts after the handshake
	w.mu.Unlock()
	return w
}

func (w *rawWire) newID() jsonrpc.ID {
	w.next++
	return idInt(w.next)
}

// send writes one request; id nil makes it a notification.
func (w *rawWire) send(method string, id *jsonrpc.ID, params any) {
	w.t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		w.t.Fatal(err)
	}
	req := &jsonrpc.Request{Method: method, Params: raw}
	if id != nil {
		req.ID = *id
	}
	if err := w.conn.Write(w.ctx, req); err != nil {
		w.t.Fatalf("write %s: %v", method, err)
	}
}

func (w *rawWire) notify(method string, params any) { w.send(method, nil, params) }

func (w *rawWire) callTool(id jsonrpc.ID, args map[string]any) {
	w.send("tools/call", &id, map[string]any{"name": "order_probe", "arguments": args})
}

func keyOf(id jsonrpc.ID) string { return fmt.Sprintf("%v", id.Raw()) }

// pull reads the next message into the pending sets.
func (w *rawWire) pull() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.ctx, 3*time.Second)
	defer cancel()
	msg, err := w.conn.Read(ctx)
	if err != nil {
		w.t.Fatalf("nothing more arrived (%v); responses so far: %v", err, w.order)
	}
	if resp, ok := msg.(*jsonrpc.Response); ok {
		w.mu.Lock()
		w.arrived[keyOf(resp.ID)] = resp
		w.order = append(w.order, resp.ID)
		w.mu.Unlock()
		return
	}
	w.mu.Lock()
	w.overflow = append(w.overflow, msg)
	w.mu.Unlock()
}

// answer waits for the response to id; the others stay queued for their turn.
func (w *rawWire) answer(id jsonrpc.ID) *jsonrpc.Response {
	w.t.Helper()
	w.mu.Lock()
	resp := w.arrived[keyOf(id)]
	w.mu.Unlock()
	for resp == nil {
		w.pull()
		w.mu.Lock()
		resp = w.arrived[keyOf(id)]
		w.mu.Unlock()
	}
	return resp
}

// arrivalOrder lists the calls in the order their responses were written.
func (w *rawWire) arrivalOrder() []string {
	w.t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, 0, len(w.order))
	for _, id := range w.order {
		out = append(out, keyOf(id))
	}
	return out
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// textOf is the text content of a successful tool result.
func textOf(t *testing.T, res *jsonrpc.Response) string {
	t.Helper()
	var r mcp.CallToolResult
	if err := json.Unmarshal(res.Result, &r); err != nil {
		t.Fatalf("result %s: %v", res.Result, err)
	}
	// A string result is repeated as a quoted JSON string in the text block.
	var v any
	if err := json.Unmarshal([]byte(text(t, &r)), &v); err != nil {
		t.Fatalf("text %q is not JSON: %v", text(t, &r), err)
	}
	return fmt.Sprint(v)
}

// TestCallsRunInWireOrder is the guarantee of the ordering transport: three
// calls written in one burst run in the order they were written. The first
// blocks until the test lets it finish; the other two may not start before it.
func TestCallsRunInWireOrder(t *testing.T) {
	p := newOrderProbe()
	w := connectOrdered(t, Static(orderedServices(t)), func(srv *mcp.Server) { addOrderProbe(srv, p) })

	first, second, third := w.newID(), w.newID(), w.newID()
	w.callTool(first, map[string]any{"label": "first", "block": true})
	w.callTool(second, map[string]any{"label": "second"})
	w.callTool(third, map[string]any{"label": "third"})

	waitUntil(t, "the first call to start", func() bool { return len(p.snapshot()) > 0 })
	time.Sleep(60 * time.Millisecond) // plenty for a pipelined call to sneak in if it could
	if got := p.log(); got != "start:first" {
		t.Fatalf("calls after the first started before it ended: %s", got)
	}

	close(p.release)
	for _, c := range []struct {
		id    jsonrpc.ID
		label string
	}{{first, "first"}, {second, "second"}, {third, "third"}} {
		if res := w.answer(c.id); res.Error != nil || textOf(t, res) != "ok "+c.label {
			t.Fatalf("call %s: %+v", c.label, res)
		}
	}
	if got := p.log(); got != "start:first,end:first,start:second,end:second,start:third,end:third" {
		t.Fatalf("execution order = %s", got)
	}
	// Which responses came back is checked as a set, not in their arrival
	// order: the gate lets the next call go as soon as the handler before it
	// returns, and that call's response is written afterwards by its own
	// goroutine, so under load it can land behind the later ones. A client
	// matches a response by its ID; no order is promised.
	want := []string{keyOf(first), keyOf(second), keyOf(third)}
	got := w.arrivalOrder()
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("responses arrived as %v, want one each for %v", got, want)
	}
}

// TestRejectedCallDoesNotBlockTheNext: the SDK answers an unknown method and
// an undecodable call before any middleware sees them. The next call must
// still be read after them.
func TestRejectedCallDoesNotBlockTheNext(t *testing.T) {
	p := newOrderProbe()
	w := connectOrdered(t, Static(orderedServices(t)), func(srv *mcp.Server) { addOrderProbe(srv, p) })

	unknown, malformed, good := w.newID(), w.newID(), w.newID()
	w.send("no/such_method", &unknown, nil)
	w.send("tools/call", &malformed, map[string]any{"name": 5})
	w.callTool(good, map[string]any{"label": "after"})

	if res := w.answer(unknown); res.Error == nil {
		t.Fatalf("unknown method answered %+v", res)
	}
	if res := w.answer(malformed); res.Error == nil {
		t.Fatalf("undecodable call answered %+v", res)
	}
	// Without the response of a rejected call releasing the next one, this
	// would never arrive.
	if res := w.answer(good); res.Error != nil || textOf(t, res) != "ok after" {
		t.Fatalf("the call after a rejected one: %+v", res)
	}
	if got := p.log(); got != "start:after,end:after" {
		t.Fatalf("probe log = %s", got)
	}
}

// TestNotificationPassesARunningCall: a notification is never held back, so
// the client can cancel a call that is still running.
func TestNotificationPassesARunningCall(t *testing.T) {
	p := newOrderProbe()
	w := connectOrdered(t, Static(orderedServices(t)), func(srv *mcp.Server) { addOrderProbe(srv, p) })

	id := w.newID()
	w.callTool(id, map[string]any{"label": "long", "block": true})
	waitUntil(t, "the call to start", func() bool { return p.log() == "start:long" })

	w.notify("notifications/cancelled", map[string]any{"requestId": id.Raw()})
	// A cancelled tool call comes back as a tool error, not a protocol error.
	var r mcp.CallToolResult
	if res := w.answer(id); res.Error != nil || !r.IsError && json.Unmarshal(res.Result, &r) != nil || !r.IsError {
		t.Fatalf("a cancelled call must not succeed: %+v", res)
	}
	if got := p.log(); got != "start:long,cancelled:long" {
		t.Fatalf("the cancellation must reach the running handler: %s", got)
	}
}

// scriptedConn is a Connection that hands out fixed messages, then EOF.
type scriptedConn struct {
	mu     sync.Mutex
	msgs   []jsonrpc.Message
	closed bool
}

func (c *scriptedConn) Read(context.Context) (jsonrpc.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.msgs) == 0 {
		return nil, io.EOF
	}
	m := c.msgs[0]
	c.msgs = c.msgs[1:]
	return m, nil
}

func (c *scriptedConn) Write(context.Context, jsonrpc.Message) error { return nil }

func (c *scriptedConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *scriptedConn) SessionID() string { return "" }

func wireCall(id jsonrpc.ID, method string) jsonrpc.Message {
	return &jsonrpc.Request{ID: id, Method: method, Params: json.RawMessage(`{}`)}
}

func wireNotify(method string) jsonrpc.Message {
	return &jsonrpc.Request{Method: method, Params: json.RawMessage(`{}`)}
}

// TestOrderedConn is the transport layer on its own: what is handed over at
// once while a call is running, and what a close does to a held call.
func TestOrderedConn(t *testing.T) {
	ctx := context.Background()
	start := func(msgs ...jsonrpc.Message) (*orderedConn, *scriptedConn) {
		fake := &scriptedConn{msgs: msgs}
		return &orderedConn{Connection: fake, gate: newCallGate(), closed: make(chan struct{})}, fake
	}
	// readAsync starts a Read that is expected to block, and reports whether it did.
	readAsync := func(conn *orderedConn) (<-chan error, func() bool) {
		done := make(chan error, 1)
		go func() {
			_, err := conn.Read(ctx)
			done <- err
		}()
		blocked := func() bool {
			select {
			case <-done:
				return false
			case <-time.After(40 * time.Millisecond):
				return true
			}
		}
		return done, blocked
	}

	// A notification never waits, so a cancellation reaches a running call.
	cancel := wireNotify("notifications/cancelled")
	conn, _ := start(wireCall(idInt(1), "tools/call"), cancel, wireCall(idInt(2), "tools/call"))
	if _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	if msg, err := conn.Read(ctx); err != nil || msg != cancel { // the same value the delegate handed out
		t.Fatalf("the notification was held or altered: %+v %v", msg, err)
	}
	if done, blocked := readAsync(conn); !blocked() {
		t.Errorf("the call behind a running one was handed over at once: %v", <-done)
	}

	// The subscription stream is not a call in this sense: it does not wait and does not hold.
	listen := wireCall(idInt(9), "subscriptions/listen")
	conn, _ = start(wireCall(idInt(1), "tools/call"), listen, wireCall(idInt(2), "tools/call"))
	if _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	if msg, err := conn.Read(ctx); err != nil || msg != listen {
		t.Fatalf("the subscription stream was held: %+v %v", msg, err)
	}
	if done, blocked := readAsync(conn); !blocked() {
		t.Errorf("the subscription stream must not hold the next call: %v", <-done)
	}

	// A response the SDK writes releases a call that never reached the middleware.
	conn, _ = start(wireCall(idInt(1), "tools/call"), wireCall(idInt(2), "tools/call"))
	if _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	done, blocked := readAsync(conn)
	if !blocked() {
		t.Fatalf("the second call was handed over before the first was answered: %v", <-done)
	}
	if err := conn.Write(ctx, &jsonrpc.Response{ID: idInt(1)}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the held call: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("writing the answer of the first call did not release the second one")
	}

	// Closing the connection releases a held call instead of leaving the
	// reader hanging, and reaches the delegate once however often it is called.
	conn, fake := start(wireCall(idInt(1), "tools/call"), wireCall(idInt(2), "tools/call"))
	if _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	done, blocked = readAsync(conn)
	if !blocked() {
		t.Fatalf("the second call was handed over at once: %v", <-done)
	}
	for i := 0; i < 2; i++ {
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-done:
		if err != io.EOF {
			t.Fatalf("the held call ended with %v, want the delegate's end of stream", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("closing the connection did not release the held call")
	}
	if !fake.closed {
		t.Fatal("Close must reach the wrapped connection")
	}
}

// TestCallGateRules pins the two signals that end a call: the receiving
// middleware returning, or the matching response of a call that never reached
// the middleware (including one the SDK rejected for a duplicate ID).
func TestCallGateRules(t *testing.T) {
	g := newCallGate()
	stop := make(chan struct{})
	// Nothing in the pipeline: a wait returns at once.
	if err := g.await(stop); err != nil {
		t.Fatalf("await with no call in flight: %v", err)
	}

	held := func() bool {
		done := make(chan error, 1)
		go func() { done <- g.await(stop) }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("await: %v", err)
			}
			return false
		case <-time.After(40 * time.Millisecond):
			return true
		}
	}
	settles := func(what string) {
		t.Helper()
		if held() {
			t.Fatalf("still held after %s", what)
		}
	}

	// A call that reached the middleware ends when the middleware returns.
	g.begin(idInt(1))
	if !held() {
		t.Fatal("a call in the pipeline must hold the next one")
	}
	g.enter()
	g.answered(idInt(1)) // its own response does not end it
	if !held() {
		t.Fatal("a response must not end a call that entered the middleware")
	}
	g.leave()
	settles("the middleware returned")

	// A call the middleware never saw ends with the response that carries its ID.
	g.begin(idStr("b"))
	g.answered(idInt(1))
	g.answered(idStr("other"))
	if !held() {
		t.Fatal("a response for another call must not release this one")
	}
	g.answered(idStr("b"))
	settles("its response was written")

	// A duplicate ID is answered with the ID cleared; that releases the call.
	g.begin(idInt(3))
	g.answered(jsonrpc.ID{})
	settles("the cleared response was written")

	// An answer with nothing in flight is ignored, and so are late ones.
	g.answered(jsonrpc.ID{})
	g.begin(idInt(4))
	g.leave()
	g.answered(idInt(4))
	if err := g.await(stop); err != nil {
		t.Fatalf("await after the call ended: %v", err)
	}

	// A closed connection ends a wait rather than leaving it hanging.
	g.begin(idInt(5))
	closed := make(chan struct{})
	close(closed)
	if err := g.await(closed); err == nil {
		t.Fatal("await must give up once the connection is closed")
	}
	if !gated("tools/call") || !gated("initialize") || gated("subscriptions/listen") {
		t.Fatal("only the subscription stream is exempt from ordering")
	}
}

// orderedServices is the service set behind the raw-wire tests.
func orderedServices(t *testing.T) *service.Services {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"},
		Prober: prober{5199: netprobe.Loopback, 6000: netprobe.AllInterfaces},
	})
}

// structured decodes the structured content of a successful tool result.
func structuredOf(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %s", text(t, res))
	}
	var m map[string]any
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("structured content is not an object: %s", raw)
	}
	return m
}

// TestIntegrationsOverMCP (D1): what app_publish and app_set_meta register is
// what app_context hands back.
func TestIntegrationsOverMCP(t *testing.T) {
	cs := connect(t)
	ctx := context.Background()
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}
	integrationsOf := func() string {
		t.Helper()
		raw, _ := json.Marshal(structuredOf(t, call("app_context", map[string]any{"app_id": "demo"}))["integrations"])
		return string(raw)
	}

	call("app_publish", map[string]any{"name": "Demo", "port": 5199, "agent": "openclaw", "integrations": []map[string]any{
		{"name": "高德地图 API", "url": "https://restapi.amap.com/v3", "note": "查路线"},
		{"name": "天气", "note": "只记名字"},
	}})
	want := `[{"name":"高德地图 API","note":"查路线","url":"https://restapi.amap.com/v3"},{"name":"天气","note":"只记名字"}]`
	if got := integrationsOf(); got != want {
		t.Fatalf("after app_publish: %s, want %s", got, want)
	}

	call("app_set_meta", map[string]any{"agent": "openclaw", "app_id": "demo", "integrations": []map[string]any{{"name": "Bark"}}})
	if got := integrationsOf(); got != `[{"name":"Bark"}]` {
		t.Fatalf("after app_set_meta: %s", got)
	}
	call("app_set_meta", map[string]any{"agent": "openclaw", "app_id": "demo", "integrations": []map[string]any{}})
	if got := integrationsOf(); got != `[]` {
		t.Fatalf("after clearing: %s", got)
	}
}

// TestPublishUnpublishAgentAndDryRunOverMCP (D5): both tools take agent like
// every write tool, and app_unpublish can report instead of remove.
func TestPublishUnpublishAgentAndDryRunOverMCP(t *testing.T) {
	cs := connect(t)
	ctx := context.Background()
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res
	}
	codeOf := func(res *mcp.CallToolResult) string {
		t.Helper()
		var e struct{ Code string }
		if !res.IsError {
			t.Fatalf("want a tool error, got %s", text(t, res))
		}
		if err := json.Unmarshal([]byte(text(t, res)), &e); err != nil {
			t.Fatalf("error text is not JSON: %q", text(t, res))
		}
		return e.Code
	}

	// owner is still accepted on its own.
	if res := call("app_publish", map[string]any{"name": "X", "port": 5199, "dry_run": true, "owner": "openclaw"}); res.IsError {
		t.Fatalf("owner: %s", text(t, res))
	}

	// agent is recorded as the owner.
	if res := call("app_publish", map[string]any{"name": "Demo", "id": "demo", "port": 5199, "agent": "bot"}); res.IsError {
		t.Fatalf("publish: %s", text(t, res))
	}
	ctxRes := structuredOf(t, call("app_context", map[string]any{"app_id": "demo"}))
	if ctxRes["owner"] != "bot" {
		t.Fatalf("owner = %v, want bot", ctxRes["owner"])
	}

	// The two naming different creators is refused.
	if codeOf(call("app_publish", map[string]any{"name": "X", "port": 5199, "dry_run": true, "agent": "bot", "owner": "other"})) != "invalid_argument" {
		t.Fatal("two different creators must be refused")
	}
	if codeOf(call("app_publish", map[string]any{"name": "X", "port": 5199, "dry_run": true, "agent": "Bad Name"})) != "agent_required" {
		t.Fatal("a bad agent name must be refused")
	}

	// A dry run reports what would go and removes nothing.
	plan := structuredOf(t, call("app_unpublish", map[string]any{"id": "demo", "dry_run": true, "agent": "bot"}))["plan"]
	raw, _ := json.Marshal(plan)
	var p service.UnpublishPlan
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("plan = %s (%v)", raw, err)
	}
	if p.Kind != "service" || len(p.ServeEntries) != 1 || p.ServeEntries[0].RemotePort != 5199 || !p.ListedAsDeleted {
		t.Fatalf("plan = %s", raw)
	}
	if apps := structuredOf(t, call("app_list", nil))["apps"].([]any); len(apps) != 1 {
		t.Fatalf("the dry run removed the app: %v", apps)
	}
	if codeOf(call("app_unpublish", map[string]any{"id": "demo", "agent": "Bad Name"})) != "agent_required" {
		t.Fatal("a bad agent name must be refused")
	}

	// The real one takes the app down.
	if res := call("app_unpublish", map[string]any{"id": "demo", "agent": "bot"}); res.IsError {
		t.Fatalf("unpublish: %s", text(t, res))
	}
	if apps := structuredOf(t, call("app_list", nil))["apps"].([]any); len(apps) != 0 {
		t.Fatalf("apps after unpublish: %v", apps)
	}
}
