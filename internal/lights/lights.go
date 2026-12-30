// Package lights provides local/LAN hardware traffic-light feeds (FR-NOTIFY-07)
// over HTTP JSON, WebSocket push, and MQTT 3.1.1 for ESP32 / Home Assistant /
// desk indicator lamps.
package lights

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// Payload is the compact JSON state emitted to hardware traffic lights.
type Payload struct {
	Node      string         `json:"node"`
	Status    state.Status   `json:"status"` // highest-urgency active status
	Light     state.Light    `json:"light"`  // green | yellow | orange | red | blue | black | white
	Blink     bool           `json:"blink"`  // true when BLOCKED_QUOTA
	NeedsMe   int            `json:"needs_me"`
	Total     int            `json:"total"`
	Counts    map[string]int `json:"counts"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Compute aggregates instances into one traffic-light summary.
func Compute(nodeName string, instances []proto.Instance) Payload {
	p := Payload{
		Node:      nodeName,
		Status:    state.IdleDone,
		Light:     state.Blue,
		Counts:    map[string]int{},
		UpdatedAt: time.Now().UTC(),
	}
	if len(instances) == 0 {
		p.Status = state.Unknown
		p.Light = state.White
		return p
	}
	best := state.Stopped
	bestUrg := 999
	for _, in := range instances {
		st := in.State.Status
		p.Counts[string(st)]++
		if st != state.Stopped {
			p.Total++
		}
		if st.NeedsMe() {
			p.NeedsMe++
		}
		if u := st.Urgency(); u < bestUrg {
			bestUrg = u
			best = st
		}
	}
	p.Status = best
	p.Light = best.Light()
	p.Blink = best == state.BlockedQuota
	return p
}

// Hub fans out traffic-light updates to WebSocket clients and optional MQTT.
type Hub struct {
	cfg config.Lights
	log *slog.Logger

	mu   sync.Mutex
	cur  Payload
	subs map[chan []byte]struct{}
}

// NewHub creates a traffic-light hub.
func NewHub(nodeName string, cfg config.Lights, log *slog.Logger) *Hub {
	return &Hub{
		cfg:  cfg,
		log:  log,
		cur:  Compute(nodeName, nil),
		subs: map[chan []byte]struct{}{},
	}
}

// Update recalculates the aggregate light and pushes it if changed.
func (h *Hub) Update(nodeName string, instances []proto.Instance) {
	next := Compute(nodeName, instances)
	b, _ := json.Marshal(next)

	h.mu.Lock()
	changed := next.Status != h.cur.Status || next.NeedsMe != h.cur.NeedsMe || next.Total != h.cur.Total
	h.cur = next
	if !changed {
		h.mu.Unlock()
		return
	}
	for ch := range h.subs {
		select {
		case ch <- b:
		default:
		}
	}
	h.mu.Unlock()

	if h.cfg.MQTTBroker != "" {
		go func(payload []byte) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if err := PublishMQTT(ctx, h.cfg.MQTTBroker, h.cfg.MQTTUser, h.cfg.MQTTPass, h.cfg.MQTTTopic, payload); err != nil && h.log != nil {
				h.log.Debug("lights mqtt publish", "err", err)
			}
		}(b)
	}
}

// Current returns the latest payload.
func (h *Hub) Current() Payload {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur
}

// Handler serves GET /v1/lights (JSON) and GET /v1/lights/ws (WebSocket push).
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/lights", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(h.Current())
	})
	mux.HandleFunc("GET /v1/lights/ws", h.serveWS)
	return mux
}

func (h *Hub) serveWS(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())

	ch := make(chan []byte, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	initBytes, _ := json.Marshal(h.cur)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}()

	if err := c.Write(ctx, websocket.MessageText, initBytes); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			if err := c.Write(ctx, websocket.MessageText, msg); err != nil {
				return
			}
		}
	}
}

// ServeLAN starts an optional local/LAN HTTP+WebSocket listener when
// [lights] listen is configured (strictly private/loopback IPs only).
func (h *Hub) ServeLAN(ctx context.Context) error {
	if h.cfg.Listen == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(h.cfg.Listen)
	if err != nil || !netx.IsSafeBindIP(host) {
		return errors.New("lights.listen must be a loopback or private LAN IP:port")
	}
	ln, err := net.Listen("tcp", h.cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, sc := context.WithTimeout(context.Background(), time.Second)
		defer sc()
		_ = srv.Shutdown(sctx)
	}()
	if h.log != nil {
		h.log.Info("lights listener started", "addr", ln.Addr().String())
	}
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
