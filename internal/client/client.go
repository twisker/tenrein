// Package client talks to a node's control API. In M1 it uses the local
// socket; M2 adds remote nodes over mTLS with the same methods.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
)

// ErrNodeDown means the local node daemon is not running.
var ErrNodeDown = errors.New("node is not running (start it with `tenrein node run`)")

// Client is a connection to one node.
type Client struct {
	Sock string
	http *http.Client
	seq  atomic.Int64
}

// Local returns a client for the local node.
func Local() *Client {
	sock := paths.NodeSocket()
	return &Client{Sock: sock, http: localipc.Client(sock, 30*time.Second)}
}

// Alive reports whether the node answers.
func (c *Client) Alive() bool { return localipc.Alive(c.Sock) }

// Call performs a JSON-RPC call; result may be nil.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	if !c.Alive() {
		return ErrNodeDown
	}
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}
	id, _ := json.Marshal(c.seq.Add(1))
	body, _ := json.Marshal(proto.Request{JSONRPC: proto.Version, ID: id, Method: method, Params: raw})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/rpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNodeDown, err)
	}
	defer resp.Body.Close()
	var r proto.Response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return err
	}
	if r.Error != nil {
		return r.Error
	}
	if result != nil && len(r.Result) > 0 {
		return json.Unmarshal(r.Result, result)
	}
	return nil
}

// List returns all instances.
func (c *Client) List(ctx context.Context) ([]proto.Instance, error) {
	var out []proto.Instance
	err := c.Call(ctx, "instance.list", nil, &out)
	return out, err
}

// Subscription is a live instance feed.
type Subscription struct {
	Initial []proto.Instance
	Events  <-chan proto.InstanceEvent
	conn    *websocket.Conn
}

// Close ends the subscription.
func (s *Subscription) Close() { s.conn.CloseNow() }

// Subscribe opens a WebSocket and subscribes to instance events.
func (c *Client) Subscribe(ctx context.Context) (*Subscription, error) {
	if !c.Alive() {
		return nil, ErrNodeDown
	}
	conn, err := localipc.DialWS(ctx, c.Sock, "/v1/ws")
	if err != nil {
		return nil, err
	}
	req, _ := json.Marshal(proto.Request{JSONRPC: proto.Version, ID: json.RawMessage(`1`), Method: "instance.subscribe"})
	if err := conn.Write(ctx, websocket.MessageText, req); err != nil {
		conn.CloseNow()
		return nil, err
	}
	ch := make(chan proto.InstanceEvent, 256)
	sub := &Subscription{Events: ch, conn: conn}
	// The first response carries the initial list.
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			conn.CloseNow()
			return nil, err
		}
		var r proto.Response
		if json.Unmarshal(data, &r) == nil && string(r.ID) == "1" {
			if r.Error != nil {
				conn.CloseNow()
				return nil, r.Error
			}
			_ = json.Unmarshal(r.Result, &sub.Initial)
			break
		}
	}
	go func() {
		defer close(ch)
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var n struct {
				Method string              `json:"method"`
				Params proto.InstanceEvent `json:"params"`
			}
			if json.Unmarshal(data, &n) == nil && n.Method == "instance.event" {
				select {
				case ch <- n.Params:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return sub, nil
}

// Attach opens a PTY stream to an instance.
func (c *Client) Attach(ctx context.Context, id string, readOnly bool) (*websocket.Conn, error) {
	if !c.Alive() {
		return nil, ErrNodeDown
	}
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	q := url.Values{"id": {id}, "mode": {mode}}
	return localipc.DialWS(ctx, c.Sock, "/v1/attach?"+q.Encode())
}

// PostHook delivers a hook event; used by `tenrein hook`.
func (c *Client) PostHook(ctx context.Context, ev proto.HookEvent) error {
	b, _ := json.Marshal(ev)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/hook", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}
