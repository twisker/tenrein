// TenRein Linux GUI helper (FR-GUI-01, FR-GUI-06).
// Speaks newline-delimited JSON-RPC over stdin/stdout using AT-SPI2 (via python3
// pyatspi when installed), X11 window enumeration (wmctrl), and best-effort
// screenshots (ImageMagick `import` on X11 or `grim` on Wayland).
//
// Build: go build -o bin/tenrein-gui-helper ./helpers/linux
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type request struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params struct {
		WindowID string `json:"window_id"`
		PID      int    `json:"pid"`
	} `json:"params"`
}

type response struct {
	ID     int64  `json:"id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func emit(id int64, res any) {
	b, _ := json.Marshal(response{ID: id, Result: res})
	os.Stdout.Write(append(b, '\n'))
}

func emitErr(id int64, msg string) {
	b, _ := json.Marshal(response{ID: id, Error: msg})
	os.Stdout.Write(append(b, '\n'))
}

func main() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			emitErr(0, "invalid json: "+err.Error())
			continue
		}
		switch req.Method {
		case "permissions":
			handlePermissions(req.ID)
		case "list_windows":
			handleListWindows(req.ID)
		case "ax_text":
			handleAXText(req.ID, req.Params.PID)
		case "screenshot":
			handleScreenshot(req.ID, req.Params.WindowID)
		default:
			emitErr(req.ID, "unknown method "+req.Method)
		}
	}
}

func handlePermissions(id int64) {
	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	hasPyATSPI := exec.Command("python3", "-c", "import pyatspi").Run() == nil
	_, errWmctrl := exec.LookPath("wmctrl")
	_, errImport := exec.LookPath("import")
	var notes []string
	if wayland {
		notes = append(notes, "Wayland session detected: cross-window listing and silent screenshots are restricted by Wayland compositors; AT-SPI2 works best for read-only state.")
	}
	if !hasPyATSPI {
		notes = append(notes, "Install python3-pyatspi and enable AT-SPI accessibility (GTK_MODULES=gail:atk-bridge) for accessibility text extraction.")
	}
	if !wayland && errWmctrl != nil {
		notes = append(notes, "Install wmctrl for X11 window enumeration.")
	}
	if !wayland && errImport != nil {
		notes = append(notes, "Install ImageMagick (`import`) for X11 per-window screenshots.")
	}
	emit(id, map[string]any{
		"os":               "linux",
		"accessibility":    hasPyATSPI,
		"screen_recording": !wayland && errImport == nil,
		"notes":            notes,
	})
}

func handleListWindows(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "wmctrl", "-lpG").Output()
	if err != nil {
		emit(id, []any{})
		return
	}
	var wins []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		wid := fields[0]
		pid, _ := strconv.Atoi(fields[2])
		x, _ := strconv.Atoi(fields[3])
		y, _ := strconv.Atoi(fields[4])
		w, _ := strconv.Atoi(fields[5])
		h, _ := strconv.Atoi(fields[6])
		title := strings.Join(fields[8:], " ")
		proc := ""
		if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
			proc = strings.TrimSpace(string(b))
		}
		wins = append(wins, map[string]any{
			"window_id": wid,
			"pid":       pid,
			"process":   proc,
			"app_id":    proc,
			"title":     title,
			"bounds":    map[string]int{"x": x, "y": y, "w": w, "h": h},
		})
	}
	emit(id, wins)
}

const pyATSPIScript = `
import sys, pyatspi
target_pid = int(sys.argv[1])
desktop = pyatspi.Registry.getDesktop(0)
lines = []
count = [0]
def walk(node, depth):
    if depth > 14 or count[0] >= 800:
        return
    count[0] += 1
    try:
        name = (node.name or "").strip()
        if name and len(name) <= 400 and (not lines or lines[-1] != name):
            lines.append(name)
    except Exception:
        pass
    try:
        txt = node.queryText().getText(0, -1).strip()
        if txt and len(txt) <= 400 and (not lines or lines[-1] != txt):
            lines.append(txt)
    except Exception:
        pass
    try:
        for i in range(node.childCount):
            if count[0] >= 800:
                break
            walk(node.getChildAtIndex(i), depth + 1)
    except Exception:
        pass

for app in desktop:
    try:
        if app.get_process_id() == target_pid:
            walk(app, 0)
            break
    except Exception:
        pass
print("\n".join(lines))
`

func handleAXText(id int64, pid int) {
	if pid <= 0 {
		emitErr(id, "pid is required")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "python3", "-c", pyATSPIScript, strconv.Itoa(pid)).Output()
	if err != nil {
		emitErr(id, "at-spi failed: "+err.Error())
		return
	}
	emit(id, map[string]any{"text": strings.TrimSpace(string(out))})
}

func handleScreenshot(id int64, wid string) {
	if wid == "" {
		emitErr(id, "window_id is required")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var buf bytes.Buffer
	cmd := exec.CommandContext(ctx, "import", "-window", wid, "png:-")
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil {
		emitErr(id, "screenshot failed (X11 ImageMagick `import` required): "+err.Error())
		return
	}
	emit(id, map[string]any{
		"mime":        "image/png",
		"data_base64": base64.StdEncoding.EncodeToString(buf.Bytes()),
	})
}
