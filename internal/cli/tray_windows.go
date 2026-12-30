//go:build windows

package cli

import (
	"fmt"
	"os/exec"
)

// startSystemTray launches a hidden native Windows System.Windows.Forms.NotifyIcon
// showing ONLY 3D circular traffic-light lamps + Harness names. Clicking any item
// opens `trn desktop` jumped directly to that harness.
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

function New-LampBitmap([string]$light, [int]$sz) {
  $bmp = New-Object System.Drawing.Bitmap $sz,$sz
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
  $g.Clear([System.Drawing.Color]::Transparent)
  $outer = switch ($light) {
    'green'  { [System.Drawing.Color]::FromArgb(21,128,61) }
    'yellow' { [System.Drawing.Color]::FromArgb(161,98,7) }
    'orange' { [System.Drawing.Color]::FromArgb(194,65,12) }
    'red'    { [System.Drawing.Color]::FromArgb(153,27,27) }
    'blue'   { [System.Drawing.Color]::FromArgb(29,78,216) }
    default  { [System.Drawing.Color]::FromArgb(40,46,58) }
  }
  $mid = switch ($light) {
    'green'  { [System.Drawing.Color]::FromArgb(34,197,94) }
    'yellow' { [System.Drawing.Color]::FromArgb(234,179,8) }
    'orange' { [System.Drawing.Color]::FromArgb(249,115,22) }
    'red'    { [System.Drawing.Color]::FromArgb(239,68,68) }
    'blue'   { [System.Drawing.Color]::FromArgb(59,130,246) }
    default  { [System.Drawing.Color]::FromArgb(78,86,102) }
  }
  $g.FillEllipse((New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(24,28,38))), 0, 0, $sz-1, $sz-1)
  $g.FillEllipse((New-Object System.Drawing.SolidBrush $outer), 2, 2, $sz-5, $sz-5)
  $g.FillEllipse((New-Object System.Drawing.SolidBrush $mid), 3, 2, $sz-7, $sz-7)
  $g.FillEllipse((New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(190,255,255,255))), 4, 3, [int]($sz*0.28), [int]($sz*0.18))
  $g.Dispose()
  return $bmp
}

function New-LampIcon([string]$light) {
  $bmp = New-LampBitmap $light 16
  return [System.Drawing.Icon]::FromHandle($bmp.GetHicon())
}

$ni = New-Object System.Windows.Forms.NotifyIcon
$ni.Icon = New-LampIcon 'off'
$ni.Text = 'TenRein'
$ni.Visible = $true
$menu = New-Object System.Windows.Forms.ContextMenuStrip
$ni.ContextMenuStrip = $menu

$refresh = {
  try {
    $data = Invoke-RestMethod -Uri "$base/api/widget" -Headers $hdr -TimeoutSec 2
    $ni.Icon = New-LampIcon $data.aggregate.light
    $menu.Items.Clear()
    if (-not $data.items -or $data.items.Count -eq 0) {
      $empty = $menu.Items.Add('No active harnesses')
      $empty.Enabled = $false
    } else {
      foreach ($it in $data.items) {
        $mi = $menu.Items.Add($it.label, (New-LampBitmap $it.light 16))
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
