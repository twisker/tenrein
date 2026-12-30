// TenRein Windows GUI helper (FR-GUI-01, FR-GUI-06).
// Speaks newline-delimited JSON-RPC over stdin/stdout using Win32 window
// enumeration, UI Automation (System.Windows.Automation), and PrintWindow PNG capture.
//
// Build on Windows:
//   dotnet publish helpers/windows/tenrein-gui-helper.csproj -c Release -r win-x64 -o bin/

using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Windows.Automation;

internal sealed class Request
{
    [JsonPropertyName("id")] public long Id { get; set; }
    [JsonPropertyName("method")] public string Method { get; set; } = "";
    [JsonPropertyName("params")] public Params? Params { get; set; }
}

internal sealed class Params
{
    [JsonPropertyName("window_id")] public string? WindowId { get; set; }
    [JsonPropertyName("pid")] public int Pid { get; set; }
    [JsonPropertyName("labels")] public List<string>? Labels { get; set; }
    [JsonPropertyName("text")] public string? Text { get; set; }
    [JsonPropertyName("submit")] public bool Submit { get; set; } = true;
    [JsonPropertyName("keys")] public List<string>? Keys { get; set; }
    [JsonPropertyName("rel_x")] public double RelX { get; set; }
    [JsonPropertyName("rel_y")] public double RelY { get; set; }
}

internal static class Program
{
    private delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

    [DllImport("user32.dll")] private static extern bool EnumWindows(EnumWindowsProc lpEnumFunc, IntPtr lParam);
    [DllImport("user32.dll")] private static extern bool IsWindowVisible(IntPtr hWnd);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] private static extern int GetWindowText(IntPtr hWnd, StringBuilder lpString, int nMaxCount);
    [DllImport("user32.dll")] private static extern int GetWindowTextLength(IntPtr hWnd);
    [DllImport("user32.dll")] private static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint lpdwProcessId);
    [DllImport("user32.dll")] private static extern bool GetWindowRect(IntPtr hWnd, out RECT lpRect);
    [DllImport("user32.dll")] private static extern bool PrintWindow(IntPtr hwnd, IntPtr hdcBlt, uint nFlags);
    [DllImport("user32.dll")] private static extern bool SetForegroundWindow(IntPtr hWnd);
    [DllImport("user32.dll")] private static extern bool SetCursorPos(int X, int Y);
    [DllImport("user32.dll")] private static extern void mouse_event(uint dwFlags, uint dx, uint dy, uint dwData, UIntPtr dwExtraInfo);
    private const uint MOUSEEVENTF_LEFTDOWN = 0x0002;
    private const uint MOUSEEVENTF_LEFTUP = 0x0004;

    [StructLayout(LayoutKind.Sequential)]
    private struct RECT { public int Left, Top, Right, Bottom; }

    private const uint PW_RENDERFULLCONTENT = 2;

    [STAThread]
    public static void Main()
    {
        Console.InputEncoding = Encoding.UTF8;
        Console.OutputEncoding = Encoding.UTF8;

        string? line;
        while ((line = Console.ReadLine()) != null)
        {
            if (string.IsNullOrWhiteSpace(line)) continue;
            Request? req;
            try
            {
                req = JsonSerializer.Deserialize<Request>(line);
            }
            catch (Exception ex)
            {
                EmitError(0, "invalid json: " + ex.Message);
                continue;
            }
            if (req == null) continue;

            try
            {
                switch (req.Method)
                {
                    case "permissions": HandlePermissions(req.Id); break;
                    case "list_windows": HandleListWindows(req.Id); break;
                    case "ax_text": HandleAXText(req.Id, req.Params); break;
                    case "screenshot": HandleScreenshot(req.Id, req.Params); break;
                    case "click_button": HandleClickButton(req.Id, req.Params); break;
                    case "type_text": HandleTypeText(req.Id, req.Params); break;
                    case "press_key": HandlePressKey(req.Id, req.Params); break;
                    default: EmitError(req.Id, $"unknown method {req.Method}"); break;
                }
            }
            catch (Exception ex)
            {
                EmitError(req.Id, ex.Message);
            }
        }
    }

    private static void Emit(long id, object result)
    {
        Console.WriteLine(JsonSerializer.Serialize(new { id, result }));
        Console.Out.Flush();
    }

    private static void EmitError(long id, string error)
    {
        Console.WriteLine(JsonSerializer.Serialize(new { id, error }));
        Console.Out.Flush();
    }

    private static bool IsElevated()
    {
        using var identity = WindowsIdentity.GetCurrent();
        return new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);
    }

    private static void HandlePermissions(long id)
    {
        bool elevated = IsElevated();
        var notes = new List<string>();
        if (!elevated)
        {
            notes.Add("UIPI: running without Administrator privileges; elevated (Admin) windows cannot be inspected.");
        }
        Emit(id, new
        {
            os = "windows",
            accessibility = true,
            screen_recording = true,
            elevated,
            notes
        });
    }

    private static void HandleListWindows(long id)
    {
        var list = new List<object>();
        EnumWindows((hWnd, _) =>
        {
            if (!IsWindowVisible(hWnd)) return true;
            int len = GetWindowTextLength(hWnd);
            if (len <= 0) return true;
            var sb = new StringBuilder(len + 1);
            GetWindowText(hWnd, sb, sb.Capacity);
            string title = sb.ToString();
            if (!GetWindowRect(hWnd, out RECT rc)) return true;
            int w = rc.Right - rc.Left;
            int h = rc.Bottom - rc.Top;
            if (w < 80 || h < 80) return true;

            GetWindowThreadProcessId(hWnd, out uint pid);
            string proc = "";
            try { proc = Process.GetProcessById((int)pid).ProcessName; } catch { }

            list.Add(new
            {
                window_id = hWnd.ToInt64().ToString(),
                pid = (int)pid,
                process = proc,
                app_id = proc,
                title,
                bounds = new { x = rc.Left, y = rc.Top, w, h }
            });
            return true;
        }, IntPtr.Zero);
        Emit(id, list);
    }

    private static void HandleAXText(long id, Params? p)
    {
        if (p == null || !long.TryParse(p.WindowId, out long hwndVal))
        {
            EmitError(id, "window_id is required");
            return;
        }
        var root = AutomationElement.FromHandle(new IntPtr(hwndVal));
        var lines = new List<string>();
        int count = 0;
        WalkUIA(root, 0, 14, 800, lines, ref count);
        Emit(id, new { text = string.Join("\n", lines), elements = count });
    }

    private static void WalkUIA(AutomationElement el, int depth, int maxDepth, int maxNodes, List<string> lines, ref int count)
    {
        if (depth > maxDepth || count >= maxNodes) return;
        count++;
        try
        {
            string? name = el.Current.Name?.Trim();
            if (!string.IsNullOrEmpty(name) && name.Length <= 400 && (lines.Count == 0 || lines[^1] != name))
            {
                lines.Add(name);
            }
            if (el.TryGetCurrentPattern(ValuePattern.Pattern, out object pat) && pat is ValuePattern vp)
            {
                string? val = vp.Current.Value?.Trim();
                if (!string.IsNullOrEmpty(val) && val.Length <= 400 && (lines.Count == 0 || lines[^1] != val))
                {
                    lines.Add(val);
                }
            }
            var walker = TreeWalker.ControlViewWalker;
            var child = walker.GetFirstChild(el);
            while (child != null && count < maxNodes)
            {
                WalkUIA(child, depth + 1, maxDepth, maxNodes, lines, ref count);
                child = walker.GetNextSibling(child);
            }
        }
        catch { }
    }

    private static void HandleScreenshot(long id, Params? p)
    {
        if (p == null || !long.TryParse(p.WindowId, out long hwndVal))
        {
            EmitError(id, "window_id is required");
            return;
        }
        IntPtr hwnd = new IntPtr(hwndVal);
        if (!GetWindowRect(hwnd, out RECT rc))
        {
            EmitError(id, "GetWindowRect failed");
            return;
        }
        int w = Math.Max(1, rc.Right - rc.Left);
        int h = Math.Max(1, rc.Bottom - rc.Top);
        using var bmp = new Bitmap(w, h, PixelFormat.Format32bppArgb);
        using (var g = Graphics.FromImage(bmp))
        {
            IntPtr hdc = g.GetHdc();
            try { PrintWindow(hwnd, hdc, PW_RENDERFULLCONTENT); }
            finally { g.ReleaseHdc(hdc); }
        }
        using var ms = new MemoryStream();
        bmp.Save(ms, ImageFormat.Png);
        Emit(id, new
        {
            mime = "image/png",
            data_base64 = Convert.ToBase64String(ms.ToArray()),
            width = w,
            height = h
        });
    }

    private static AutomationElement? FindByLabels(AutomationElement root, ControlType? wantType, List<string> labels, int depth, ref int count)
    {
        if (depth > 14 || count >= 800) return null;
        count++;
        try
        {
            if (wantType == null || root.Current.ControlType == wantType)
            {
                string name = root.Current.Name ?? "";
                foreach (var lbl in labels)
                {
                    if (!string.IsNullOrEmpty(lbl) && name.Contains(lbl, StringComparison.OrdinalIgnoreCase))
                        return root;
                }
            }
            var walker = TreeWalker.ControlViewWalker;
            var child = walker.GetFirstChild(root);
            while (child != null && count < 800)
            {
                var hit = FindByLabels(child, wantType, labels, depth + 1, ref count);
                if (hit != null) return hit;
                child = walker.GetNextSibling(child);
            }
        }
        catch { }
        return null;
    }

    private static void HandleClickButton(long id, Params? p)
    {
        if (p == null || !long.TryParse(p.WindowId, out long hwndVal)) { EmitError(id, "window_id required"); return; }
        IntPtr hwnd = new IntPtr(hwndVal);
        if (p.Labels != null && p.Labels.Count > 0)
        {
            var root = AutomationElement.FromHandle(hwnd);
            int count = 0;
            var btn = FindByLabels(root, ControlType.Button, p.Labels, 0, ref count);
            if (btn != null && btn.TryGetCurrentPattern(InvokePattern.Pattern, out object pat) && pat is InvokePattern inv)
            {
                inv.Invoke();
                Emit(id, new { ok = true, method = "uia", label = btn.Current.Name ?? "" });
                return;
            }
        }
        if (p.RelX > 0 && p.RelY > 0 && GetWindowRect(hwnd, out RECT rc))
        {
            SetForegroundWindow(hwnd);
            Thread.Sleep(100);
            int x = rc.Left + (int)((rc.Right - rc.Left) * p.RelX);
            int y = rc.Top + (int)((rc.Bottom - rc.Top) * p.RelY);
            SetCursorPos(x, y);
            mouse_event(MOUSEEVENTF_LEFTDOWN | MOUSEEVENTF_LEFTUP, 0, 0, 0, UIntPtr.Zero);
            Emit(id, new { ok = true, method = "coord", label = "" });
            return;
        }
        EmitError(id, "matching button not found in UIA tree");
    }

    private static void HandleTypeText(long id, Params? p)
    {
        if (p == null || !long.TryParse(p.WindowId, out long hwndVal) || p.Text == null) { EmitError(id, "window_id and text required"); return; }
        IntPtr hwnd = new IntPtr(hwndVal);
        var root = AutomationElement.FromHandle(hwnd);
        if (p.Labels != null && p.Labels.Count > 0)
        {
            int count = 0;
            var edit = FindByLabels(root, ControlType.Edit, p.Labels, 0, ref count);
            if (edit != null && edit.TryGetCurrentPattern(ValuePattern.Pattern, out object pat) && pat is ValuePattern vp)
            {
                edit.SetFocus();
                vp.SetValue(p.Text);
                if (p.Submit) System.Windows.Forms.SendKeys.SendWait("{ENTER}");
                Emit(id, new { ok = true });
                return;
            }
        }
        SetForegroundWindow(hwnd);
        Thread.Sleep(100);
        System.Windows.Forms.Clipboard.SetText(p.Text);
        System.Windows.Forms.SendKeys.SendWait("^v");
        if (p.Submit) System.Windows.Forms.SendKeys.SendWait("{ENTER}");
        Emit(id, new { ok = true });
    }

    private static void HandlePressKey(long id, Params? p)
    {
        if (p == null || !long.TryParse(p.WindowId, out long hwndVal)) { EmitError(id, "window_id required"); return; }
        SetForegroundWindow(new IntPtr(hwndVal));
        Thread.Sleep(100);
        foreach (var k in p.Keys ?? new List<string>())
        {
            switch (k.ToLowerInvariant())
            {
                case "enter": case "return": System.Windows.Forms.SendKeys.SendWait("{ENTER}"); break;
                case "escape": case "esc": System.Windows.Forms.SendKeys.SendWait("{ESC}"); break;
                case "ctrl-c": case "c-c": System.Windows.Forms.SendKeys.SendWait("^c"); break;
            }
        }
        Emit(id, new { ok = true });
    }
}
