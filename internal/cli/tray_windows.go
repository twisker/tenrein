//go:build windows

package cli

import (
	"fmt"
	"os/exec"
)

// startSystemTray launches a hidden native Windows System.Windows.Forms.NotifyIcon
// showing ONLY traffic-light indicators + Harness names. Clicking any item opens
// `trn desktop` jumped directly to that harness.
func startSystemTray(baseURL, token string) (*exec.Cmd, bool) {
	ps, err := exec.LookPath("powershell")
	if err != nil {
		return nil, false
	}
	script := fmt.Sprintf(`
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$base = %q
$tok = %q
$hdr = @{ Authorization = "Bearer $tok" }

function New-LightIcon([string]$light) {
  $bmp = New-Object System.Drawing.Bitmap 16,16
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $col = switch ($light) {
    'green'  { [System.Drawing.Color]::FromArgb(34,197,94) }
    'yellow' { [System.Drawing.Color]::FromArgb(234,179,8) }
    'orange' { [System.Drawing.Color]::FromArgb(249,115,22) }
    'red'    { [System.Drawing.Color]::FromArgb(239,68,68) }
    'blue'   { [System.Drawing.Color]::FromArgb(59,130,246) }
    default  { [System.Drawing.Color]::FromArgb(100,116,139) }
  }
  $g.Clear([System.Drawing.Color]::Transparent)
  $brush = New-Object System.Drawing.SolidBrush $col
  $pen = New-Object System.Drawing.Pen ([System.Drawing.Color]::FromArgb(25,29,40)), 2
  $g.FillRectangle($brush, 2, 2, 12, 12)
  $g.DrawRectangle($pen, 2, 2, 12, 12)
  $g.Dispose()
  return [System.Drawing.Icon]::FromHandle($bmp.GetHicon())
}

$ni = New-Object System.Windows.Forms.NotifyIcon
$ni.Icon = New-LightIcon 'off'
$ni.Text = 'TenRein'
$ni.Visible = $true
$menu = New-Object System.Windows.Forms.ContextMenuStrip
$ni.ContextMenuStrip = $menu

$refresh = {
  try {
    $data = Invoke-RestMethod -Uri "$base/api/widget" -Headers $hdr -TimeoutSec 2
    $ni.Icon = New-LightIcon $data.aggregate.light
    $menu.Items.Clear()
    if (-not $data.items -or $data.items.Count -eq 0) {
      $empty = $menu.Items.Add('No active harnesses')
      $empty.Enabled = $false
    } else {
      foreach ($it in $data.items) {
        $dot = switch ($it.light) { 'green'{'[G]'} 'yellow'{'[Y]'} 'orange'{'[O]'} 'red'{'[R]'} 'blue'{'[B]'} default{'[-]'} }
        $mi = $menu.Items.Add("$dot $($it.label)")
        $mi.Tag = $it.id
        $mi.Add_Click({
          param($s,$e)
          $body = @{ id = $s.Tag } | ConvertTo-Json
          Invoke-RestMethod -Method Post -Uri "$base/api/window/open" -Headers $hdr -ContentType 'application/json' -Body $body | Out-Null
        })
      }
    }
    $menu.Items.Add('-') | Out-Null
    $openAll = $menu.Items.Add('Open TenRein Console')
    $openAll.Add_Click({ Invoke-RestMethod -Method Post -Uri "$base/api/window/open" -Headers $hdr -ContentType 'application/json' -Body '{}' | Out-Null })
    $quit = $menu.Items.Add('Quit TenRein')
    $quit.Add_Click({
      try { Invoke-RestMethod -Method Post -Uri "$base/api/quit" -Headers $hdr | Out-Null } catch {}
      $ni.Visible = $false
      [System.Windows.Forms.Application]::Exit()
    })
  } catch {
    $ni.Visible = $false
    [System.Windows.Forms.Application]::Exit()
  }
}

$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 2500
$timer.Add_Tick($refresh)
$timer.Start()
& $refresh
[System.Windows.Forms.Application]::Run()
`, baseURL, token)

	cmd := exec.Command(ps, "-NoProfile", "-WindowStyle", "Hidden", "-Command", script)
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	return cmd, true
}
