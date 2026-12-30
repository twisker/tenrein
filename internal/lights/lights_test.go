package lights

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestComputeAndHTTP(t *testing.T) {
	h := NewHub("mac", config.Lights{}, nil)
	h.Update("mac", []proto.Instance{
		{ID: "1", State: proto.StateInfo{Status: state.Running}},
		{ID: "2", State: proto.StateInfo{Status: state.WaitingApproval}},
	})
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/lights", nil))
	var p Payload
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Status != state.WaitingApproval || p.Light != state.Yellow || p.NeedsMe != 1 || p.Total != 2 {
		t.Fatalf("payload = %+v", p)
	}

	// Quota sets blink=true.
	h.Update("mac", []proto.Instance{{ID: "1", State: proto.StateInfo{Status: state.BlockedQuota}}})
	if cur := h.Current(); cur.Light != state.Red || !cur.Blink {
		t.Fatalf("quota light = %+v", cur)
	}
}

func TestMQTTPublishWireFormat(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	gotCh := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 512)
		n, _ := c.Read(buf)
		if n > 0 && buf[0] == 0x10 {
			_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x00}) // CONNACK OK
		}
		rest, _ := io.ReadAll(c)
		gotCh <- string(rest)
	}()

	err = PublishMQTT(context.Background(), ln.Addr().String(), "u", "p", "tenrein/lights", []byte(`{"light":"yellow"}`))
	if err != nil {
		t.Fatal(err)
	}
	got := <-gotCh
	if !strings.Contains(got, "tenrein/lights") || !strings.Contains(got, `{"light":"yellow"}`) {
		t.Fatalf("mqtt wire payload = %q", got)
	}
}
