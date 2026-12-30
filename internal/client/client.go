// Package client talks to a node's control API over either the local Unix
// socket (M1) or a remote mTLS HTTPS/WebSocket endpoint (M2).
package client

import (
	"bytes"
	"context"
	"crypto/tls"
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

// ErrNodeDown means the target node daemon is unreachable.
var ErrNodeDown = errors.New("node is not running (start it with `tenrein node run`)")

// Client is a connection to one node (local socket or remote mTLS).
type Client struct {
	NodeID   string
	NodeName string
	Sock     string // non-empty for local Unix socket
	Addr     string // non-empty ("ip:port") for remote mTLS
	http     *http.Client
	wsHTTP   *http.Client // no overall request timeout, for WebSockets
	seq      atomic.Int64
}

// Local returns a client for the local node over Unix socket.
func Local() *Client {
	sock := paths.NodeSocket()
	return &Client{
		NodeName: "local",
		Sock:     sock,
		http:     localipc.Client(sock, 30*time.Second),
		wsHTTP:   localipc.Client(sock, 0),
	}
}

// Remote returns an mTLS client for a remote node at addr ("ip:port").
func Remote(nodeID, nodeName, addr string, tlsCfg *tls.Config) *Client {
	mkTransport := func() *http.Transport {
		return &http.Transport{
			TLSClientConfig:     tlsCfg.Clone(),
			MaxIdleConns:        4,
			IdleConnTimeout:     30 * time.Second,
			TLSHandshakeTimeout: 4 * time.Second,
		}
	}
	return &Client{
		NodeID:   nodeID,
		NodeName: nodeName,
		Addr:     addr,
		http:     &http.Client{Timeout: 15 * time.Second, Transport: mkTransport()},
		wsHTTP:   &http.Client{Transport: mkTransport()},
	}
}

// IsLocal reports whether this client uses the local Unix socket.
func (c *Client) IsLocal() bool { return c.Sock != "" }

func (c *Client) httpURL(path string) string {
	if c.IsLocal() {
		return "http://unix" + path
	}
	return "https://" + c.Addr + path
}

func (c *Client) wsURL(path string) string {
	if c.IsLocal() {
		return "ws://unix" + path
	}
	return "wss://" + c.Addr + path
}

// Alive reports whether the node answers quickly.
func (c *Client) Alive() bool {
	if c.IsLocal() {
		return localipc.Alive(c.Sock)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var info proto.NodeInfo
	return c.Call(ctx, "node.info", nil, &info) == nil
}

// Call performs a JSON-RPC call; result may be nil.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	if c.IsLocal() && !localipc.Alive(c.Sock) {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.httpURL("/v1/rpc"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if c.IsLocal() {
			return fmt.Errorf("%w: %v", ErrNodeDown, err)
		}
		return fmt.Errorf("node %s (%s) unreachable: %w", c.NodeName, c.Addr, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("node %s HTTP %d", c.NodeName, resp.StatusCode)
	}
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

// Info queries node.info.
func (c *Client) Info(ctx context.Context) (*proto.NodeInfo, error) {
	var info proto.NodeInfo
	if err := c.Call(ctx, "node.info", nil, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// List returns all instances on this node.
func (c *Client) List(ctx context.Context) ([]proto.Instance, error) {
	var out []proto.Instance
	err := c.Call(ctx, "instance.list", nil, &out)
	return out, err
}

// Subscription is a live instance feed from one node.
type Subscription struct {
	Initial []proto.Instance
	Events  <-chan proto.InstanceEvent
	conn    *websocket.Conn
}

// Close ends the subscription.
func (s *Subscription) Close() { s.conn.CloseNow() }

func (c *Client) dialWS(ctx context.Context, path string) (*websocket.Conn, error) {
	conn, _, err := websocket.Dial(ctx, c.wsURL(path), &websocket.DialOptions{
		HTTPClient: c.wsHTTP,
	})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(16 << 20)
	return conn, nil
}

// Subscribe opens a WebSocket and subscribes to instance events.
func (c *Client) Subscribe(ctx context.Context) (*Subscription, error) {
	if c.IsLocal() && !localipc.Alive(c.Sock) {
		return nil, ErrNodeDown
	}
	conn, err := c.dialWS(ctx, "/v1/ws")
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
	if c.IsLocal() && !localipc.Alive(c.Sock) {
		return nil, ErrNodeDown
	}
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	q := url.Values{"id": {id}, "mode": {mode}}
	return c.dialWS(ctx, "/v1/attach?"+q.Encode())
}

// PostHook delivers a hook event; used by `tenrein hook`.
func (c *Client) PostHook(ctx context.Context, ev proto.HookEvent) error {
	b, _ := json.Marshal(ev)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.httpURL("/v1/hook"), bytes.NewReader(b))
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
