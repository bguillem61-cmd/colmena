# Termina los paquetes de Windows en un Windows: añade las tres bibliotecas de Microsoft que el motor
# necesita y no trae, comprueba que no falta ninguna otra y crea el .zip y el instalador.
#   instaladores\windows\construir.ps1 -Dist dist
param([Parameter(Mandatory = $true)][string]$Dist)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$raiz = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$dist = (Resolve-Path $Dist).Path
$carpeta = Join-Path $dist 'windows-amd64'
$programa = Join-Path $carpeta 'programa'
if ((Get-Content (Join-Path $carpeta 'datos.iss') -Raw) -notmatch '#define Version "([^"]+)"') { throw 'No encuentro la versión.' }
$version = $Matches[1]

# Las bibliotecas salen de Visual Studio, en la carpeta que Microsoft permite repartir.
$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
$vs = & $vswhere -latest -products * -property installationPath
if (-not $vs) { throw 'Hace falta Visual Studio para tomar las bibliotecas de Microsoft.' }
$crt = Get-ChildItem (Join-Path $vs 'VC\Redist\MSVC') -Directory |
  Where-Object Name -Match '^\d+\.\d+\.\d+$' | Sort-Object { [version]$_.Name } -Descending |
  ForEach-Object { Get-ChildItem (Join-Path $_.FullName 'x64') -Directory -Filter 'Microsoft.VC*.CRT' } | Select-Object -First 1
if (-not $crt) { throw 'No encuentro la carpeta Microsoft.VC*.CRT.' }
foreach ($f in 'msvcp140.dll', 'vcruntime140.dll', 'vcruntime140_1.dll') {
  $o = Join-Path $crt.FullName $f
  if ((Get-AuthenticodeSignature $o).Status -ne 'Valid') { throw "$f no lleva la firma de Microsoft." }
  Copy-Item $o (Join-Path $programa 'motor') -Force
}

$paquete = Join-Path $env:TEMP 'paquete.exe'
Push-Location $raiz
try {
  go build -o $paquete ./herramientas/paquete
  if ($LASTEXITCODE) { throw 'No se ha podido compilar el ayudante.' }
} finally { Pop-Location }
& $paquete dependencias -so windows $programa
if ($LASTEXITCODE) { throw 'Al paquete le faltan bibliotecas.' }

# El .zip: la misma carpeta con el nombre de la versión.
$tmp = Join-Path $env:TEMP "red-$version-windows-x64"
if (Test-Path $tmp) { Remove-Item $tmp -Recurse -Force }
Copy-Item $programa $tmp -Recurse
& $paquete comprimir $tmp (Join-Path $dist "red-$version-windows-x64.zip")
if ($LASTEXITCODE) { throw 'No se ha podido crear el .zip.' }

$iscc = Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6\ISCC.exe'
if (-not (Test-Path $iscc)) { throw 'Falta Inno Setup 6.' }
& $iscc /Qp "/DOrigen=$carpeta" "/DSalida=$dist" (Join-Path $PSScriptRoot 'red.iss')
if ($LASTEXITCODE) { throw 'No se ha podido crear el instalador.' }
Get-ChildItem $dist -Filter "red-$version-windows-x64.*" | Select-Object Length, Name
