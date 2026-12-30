// Package notify delivers push notifications directly from a node
// (FR-NOTIFY-01..04): no controller needs to be online.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/config"
)

// Message is a notification.
type Message struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Instance string `json:"instance"`
	Status   string `json:"status"`
	Node     string `json:"node"`
}

// Sender delivers to one channel.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

func postJSON(ctx context.Context, url string, v any, hdr map[string]string) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return post(ctx, url, "application/json", bytes.NewReader(b), hdr)
}

func post(ctx context.Context, url, ctype string, body io.Reader, hdr map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", ctype)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d: %s", url, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	// Feishu / WeCom report errors in a 200 body.
	var r struct {
		Code    *int   `json:"code"`
		ErrCode *int   `json:"errcode"`
		Msg     string `json:"msg"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal(data, &r) == nil {
		if r.Code != nil && *r.Code != 0 && *r.Code != 200 {
			return fmt.Errorf("push failed: code %d %s", *r.Code, r.Msg)
		}
		if r.ErrCode != nil && *r.ErrCode != 0 {
			return fmt.Errorf("push failed: errcode %d %s", *r.ErrCode, r.ErrMsg)
		}
	}
	return nil
}

// Bark (iOS): url = https://api.day.app/<device_key> or self-hosted.
type Bark struct{ URL string }

func (b Bark) Send(ctx context.Context, m Message) error {
	return postJSON(ctx, strings.TrimRight(b.URL, "/"), map[string]any{
		"title": m.Title, "body": m.Body, "group": "TenRein", "level": "timeSensitive",
	}, nil)
}

// Ntfy: url = https://ntfy.sh/<topic> or self-hosted.
type Ntfy struct{ URL, Token string }

func (n Ntfy) Send(ctx context.Context, m Message) error {
	hdr := map[string]string{"Title": m.Title, "Tags": "horse", "Priority": "high"}
	if n.Token != "" {
		hdr["Authorization"] = "Bearer " + n.Token
	}
	return post(ctx, n.URL, "text/plain; charset=utf-8", strings.NewReader(m.Body), hdr)
}

// Feishu custom bot webhook, with optional signature secret.
type Feishu struct{ URL, Secret string }

func (f Feishu) Send(ctx context.Context, m Message) error {
	body := map[string]any{
		"msg_type": "text",
		"content":  map[string]string{"text": m.Title + "\n" + m.Body},
	}
	if f.Secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		body["timestamp"] = ts
		body["sign"] = FeishuSign(ts, f.Secret)
	}
	return postJSON(ctx, f.URL, body, nil)
}

// FeishuSign computes the Feishu bot signature.
func FeishuSign(timestamp, secret string) string {
	h := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// WeCom (企业微信) group bot webhook.
type WeCom struct{ URL string }

func (w WeCom) Send(ctx context.Context, m Message) error {
	return postJSON(ctx, w.URL, map[string]any{
		"msgtype": "text", "text": map[string]string{"content": m.Title + "\n" + m.Body},
	}, nil)
}

// Telegram bot.
type Telegram struct{ Token, ChatID, URL string }

func (t Telegram) Send(ctx context.Context, m Message) error {
	base := t.URL
	if base == "" {
		base = "https://api.telegram.org"
	}
	return postJSON(ctx, strings.TrimRight(base, "/")+"/bot"+t.Token+"/sendMessage", map[string]any{
		"chat_id": t.ChatID, "text": m.Title + "\n" + m.Body,
	}, nil)
}

// Webhook posts the raw message as JSON.
type Webhook struct{ URL, Token string }

func (w Webhook) Send(ctx context.Context, m Message) error {
	hdr := map[string]string{}
	if w.Token != "" {
		hdr["Authorization"] = "Bearer " + w.Token
	}
	return postJSON(ctx, w.URL, m, hdr)
}

// NewSender builds a sender from config.
func NewSender(c config.Channel) (Sender, error) {
	switch strings.ToLower(c.Type) {
	case "bark":
		return Bark{URL: c.URL}, nil
	case "ntfy":
		return Ntfy{URL: c.URL, Token: c.Token}, nil
	case "feishu", "lark":
		return Feishu{URL: c.URL, Secret: c.Secret}, nil
	case "wecom", "wechat-work":
		return WeCom{URL: c.URL}, nil
	case "telegram":
		return Telegram{Token: c.Token, ChatID: c.ChatID, URL: c.URL}, nil
	case "webhook":
		return Webhook{URL: c.URL, Token: c.Token}, nil
	}
	return nil, fmt.Errorf("unknown channel type %q", c.Type)
}
