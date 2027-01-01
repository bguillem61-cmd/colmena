$ErrorActionPreference = 'Continue'
New-Item -ItemType Directory -Force fotos | Out-Null
try { Set-DisplayResolution -Width 1280 -Height 800 -Force | Out-Null } catch { "pantalla: $_" }
Add-Type -AssemblyName System.Windows.Forms, System.Drawing, UIAutomationClient, UIAutomationTypes
Add-Type @'
using System; using System.Runtime.InteropServices;
public struct Caja { public int L, T, R, B; }
public static class V {
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int n);
  [DllImport("dwmapi.dll")] public static extern int DwmGetWindowAttribute(IntPtr h, int a, out Caja c, int n);
}
'@
[V]::SetProcessDPIAware() | Out-Null
function Foto($nombre, $ventana) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $c = New-Object Caja; $c.L = 0; $c.T = 0; $c.R = $b.Width; $c.B = $b.Height
  if ($ventana) { [V]::SetForegroundWindow($ventana) | Out-Null; Start-Sleep -Milliseconds 500; [V]::DwmGetWindowAttribute($ventana, 9, [ref]$c, 16) | Out-Null }
  $i = New-Object System.Drawing.Bitmap ($c.R - $c.L), ($c.B - $c.T)
  $g = [System.Drawing.Graphics]::FromImage($i); $g.CopyFromScreen($c.L, $c.T, 0, 0, $i.Size); $i.Save("$PWD\fotos\$nombre.png"); $g.Dispose(); $i.Dispose()
  "foto $nombre $($c.R - $c.L)x$($c.B - $c.T)"
}
function Asistente { Get-Process | Where-Object { $_.ProcessName -like 'red-*' -and $_.MainWindowHandle -ne 0 } | Select-Object -First 1 }
function Pulsa($h, $texto) {
  $v = [System.Windows.Automation.AutomationElement]::FromHandle($h)
  $todos = $v.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
  $b = $todos | Where-Object { $_.Current.Name.Replace('&', '') -like "$texto*" -and $_.Current.IsEnabled } | Select-Object -First 1
  if (-not $b) { "no veo «$texto»: " + (($todos | ForEach-Object { $_.Current.Name }) -join ' | '); [System.Windows.Forms.SendKeys]::SendWait('{ENTER}'); return }
  $p = $null
  if ($b.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern, [ref]$p)) { $p.Invoke() } else { [System.Windows.Forms.SendKeys]::SendWait('{ENTER}') }
}
$exe = Get-ChildItem paquetes -Filter 'red-*-windows-x64.exe' | Select-Object -First 1
"$($exe.Name) $([math]::Round($exe.Length / 1MB)) MB"
Start-Process $exe.FullName -ArgumentList '/LANG=es'
for ($i = 0; $i -lt 60 -and -not (Asistente); $i++) { Start-Sleep 1 }
Start-Sleep 2
$h = (Asistente).MainWindowHandle
Foto '0-pantalla' $null
Foto '1-donde' $h; Pulsa $h 'Siguiente'; Start-Sleep 2
Foto '2-detalles' $h; Pulsa $h 'Siguiente'; Start-Sleep 2
Foto '3-listo' $h; Pulsa $h 'Instalar'; Start-Sleep -Milliseconds 2500
Foto '4-instalando' $h
for ($i = 0; $i -lt 90; $i++) {
  Start-Sleep 1
  $n = [System.Windows.Automation.AutomationElement]::FromHandle($h).FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition) | ForEach-Object { $_.Current.Name.Replace('&', '') }
  if ($n -contains 'Finalizar') { break }
}
Start-Sleep 1
Foto '5-hecho' $h; Pulsa $h 'Finalizar'
Start-Sleep 20
Foto '6-abierto' $null
Get-Process | Where-Object { $_.MainWindowTitle } | ForEach-Object { "$($_.ProcessName): $($_.MainWindowTitle)" }
