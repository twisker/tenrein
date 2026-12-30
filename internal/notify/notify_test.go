package notify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/state"
)

func TestQuietHours(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.Local) }
	if !InQuietHours("23:00-08:00", at(2, 0)) || InQuietHours("23:00-08:00", at(12, 0)) {
		t.Fatal("wrapping range")
	}
	if !InQuietHours("12:00-13:00", at(12, 30)) || InQuietHours("12:00-13:00", at(13, 0)) {
		t.Fatal("plain range")
	}
	if InQuietHours("", at(1, 0)) {
		t.Fatal("empty spec")
	}
}

func TestNotifierFiltersAndThrottle(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		w.Write([]byte(`{"code":0}`))
	}))
	defer srv.Close()

	cfg := config.Config{}
	cfg.Notify.Channels = []config.Channel{{Name: "fs", Type: "feishu", URL: srv.URL, Secret: "s"}}
	cfg.Defaults()
	n := New(cfg.Notify, slog.New(slog.NewTextHandler(io.Discard, nil)))
	n.dispatch = func(f func()) { f() }
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	n.now = func() time.Time { return now }

	ev := Event{Node: "mac", Instance: "abc", Name: "mac/claude@x", Status: state.WaitingApproval}
	if !n.Notify(ev) {
		t.Fatal("first should send")
	}
	if n.Notify(ev) {
		t.Fatal("throttled")
	}
	if n.Notify(Event{Instance: "abc", Status: state.Running}) {
		t.Fatal("RUNNING is not a trigger")
	}
	if n.Notify(Event{Instance: "abc", Status: state.Stopped}) {
		t.Fatal("normal stop is not a trigger")
	}
	if !n.Notify(Event{Instance: "abc", Status: state.Stopped, Abnormal: true}) {
		t.Fatal("abnormal stop triggers")
	}
	now = now.Add(6 * time.Minute)
	if !n.Notify(ev) {
		t.Fatal("throttle expired")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 || got[0]["sign"] == nil || got[0]["msg_type"] != "text" {
		t.Fatalf("payloads: %+v", got)
	}
}

func TestSenders(t *testing.T) {
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
	}))
	defer srv.Close()
	if err := (Ntfy{URL: srv.URL, Token: "t"}).Send(context.Background(), Message{Title: "T", Body: "B"}); err != nil {
		t.Fatal(err)
	}
	if hdr.Get("Title") != "T" || hdr.Get("Authorization") != "Bearer t" {
		t.Fatalf("ntfy headers %v", hdr)
	}
	if err := (Bark{URL: srv.URL + "/key/"}).Send(context.Background(), Message{Title: "T"}); err != nil {
		t.Fatal(err)
	}
}
