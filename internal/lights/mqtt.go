package lights

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

// PublishMQTT sends one retained QoS-0 MQTT 3.1.1 PUBLISH message to broker
// ("host:port") with zero external dependencies (FR-NOTIFY-07).
func PublishMQTT(ctx context.Context, broker, user, pass, topic string, payload []byte) error {
	if topic == "" {
		topic = "tenrein/lights"
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", broker)
	if err != nil {
		return err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	}

	// 1. CONNECT (MQTT 3.1.1)
	if _, err := conn.Write(buildMQTTConnect("tenrein-lights", user, pass)); err != nil {
		return err
	}
	ack := make([]byte, 4)
	if _, err := readFull(conn, ack); err != nil {
		return fmt.Errorf("mqtt connack: %w", err)
	}
	if ack[0] != 0x20 || ack[1] != 0x02 || ack[3] != 0x00 {
		return fmt.Errorf("mqtt connect rejected (rc=%d)", ack[3])
	}

	// 2. PUBLISH (QoS 0, Retain = 1)
	if _, err := conn.Write(buildMQTTPublish(topic, payload, true)); err != nil {
		return err
	}
	// 3. DISCONNECT
	_, _ = conn.Write([]byte{0xE0, 0x00})
	return nil
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func encodeMQTTString(b *bytes.Buffer, s string) {
	var l [2]byte
	binary.BigEndian.PutUint16(l[:], uint16(len(s)))
	b.Write(l[:])
	b.WriteString(s)
}

func encodeMQTTPacket(fixedHeader byte, body []byte) []byte {
	var out bytes.Buffer
	out.WriteByte(fixedHeader)
	n := len(body)
	for {
		enc := byte(n % 128)
		n /= 128
		if n > 0 {
			enc |= 0x80
		}
		out.WriteByte(enc)
		if n == 0 {
			break
		}
	}
	out.Write(body)
	return out.Bytes()
}

func buildMQTTConnect(clientID, user, pass string) []byte {
	var body bytes.Buffer
	encodeMQTTString(&body, "MQTT")
	body.WriteByte(4)     // protocol level 4 = MQTT 3.1.1
	var flags byte = 0x02 // clean session
	if user != "" {
		flags |= 0x80
	}
	if pass != "" {
		flags |= 0x40
	}
	body.WriteByte(flags)
	body.Write([]byte{0x00, 0x1E}) // keepalive 30s
	encodeMQTTString(&body, clientID)
	if user != "" {
		encodeMQTTString(&body, user)
	}
	if pass != "" {
		encodeMQTTString(&body, pass)
	}
	return encodeMQTTPacket(0x10, body.Bytes())
}

func buildMQTTPublish(topic string, payload []byte, retain bool) []byte {
	var body bytes.Buffer
	encodeMQTTString(&body, topic)
	body.Write(payload)
	var hdr byte = 0x30
	if retain {
		hdr |= 0x01
	}
	return encodeMQTTPacket(hdr, body.Bytes())
}

var _ = errors.New
