#!/usr/bin/env bash
# Construye los paquetes del programa. Funciona en Linux, sin permisos especiales, para todos los
# sistemas. Con la misma versión del código, los mismos bytes.
#
#   herramientas/construir.sh [opciones] [sistema…]
#
# Sistemas: linux-amd64 linux-arm64 windows-amd64 darwin-arm64. Sin ninguno: todos.
#   --version X.Y.Z     por defecto, la etiqueta de git; si no la hay, 0.0.0-<revisión>
#   --salida CARPETA    por defecto, dist
#   --cache CARPETA     donde se guarda lo bajado (motor oficial y herramientas)
#   --dll CARPETA       las tres bibliotecas de Microsoft para Windows (solo están en un Windows con
#                       Visual Studio). Sin ellas se prepara la carpeta de Windows pero no el .zip final.
#   --comprobar         solo dice si esta versión se puede hacer; no construye nada
#
# El instalador de Windows (.exe) lo termina instaladores/windows/construir.ps1 en un Windows.
set -euo pipefail

cd "$(dirname "$0")/.."
raiz=$PWD
export LC_ALL=C TZ=UTC

version="" salida="$raiz/dist" cache="${XDG_CACHE_HOME:-$HOME/.cache}/red-construir" dll="" comprobar="" sistemas=()
while [ $# -gt 0 ]; do
  case "$1" in
    --version) version=$2; shift 2 ;;
    --salida) salida=$2; shift 2 ;;
    --cache) cache=$2; shift 2 ;;
    --dll) dll=$(cd "$2" && pwd); shift 2 ;;
    --comprobar) comprobar=si; shift ;;
    -h|--help) sed -n '2,15p' "$0" | cut -c3-; exit 0 ;;
    linux-amd64|linux-arm64|windows-amd64|darwin-arm64) sistemas+=("$1"); shift ;;
    *) echo "construir: no conozco «$1»" >&2; exit 2 ;;
  esac
done
[ ${#sistemas[@]} -gt 0 ] || sistemas=(linux-amd64 linux-arm64 windows-amd64 darwin-arm64)

if [ -z "$version" ]; then
  version=$(git describe --tags --exact-match --match 'v[0-9]*' 2>/dev/null | sed 's/^v//') || true
  [ -n "$version" ] || version="0.0.0-$(git rev-parse --short=8 HEAD 2>/dev/null || echo local)"
fi
version=${version#v}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "construir: versión no válida: $version" >&2; exit 2; }

# Lo que se instala en los ordenadores de la gente no se puede corregir después: antes de empezar se mira que esté todo.
python3 -I - "$version" <<'REVISAR'
import json, pathlib, re, sys
version, malos = sys.argv[1], []
red = json.loads(pathlib.Path("cmd/red/red.json").read_text())
perfil = "" if red.get("sin_red") else red["perfil"]["nombre"]
if perfil and (perfil not in ("ensayo-publico", "definitivo") or red.get("cuentas_admitidas")):
    malos.append(f"cmd/red/red.json es de «{perfil}», una prueba nuestra: no puede ir dentro del programa")
if "-" not in version:  # las que llevan guion (0.1.0-rc1, 0.0.0-<revisión>) son candidatas y no se ofrecen a nadie
    v = json.loads(pathlib.Path("herramientas/versiones.json").read_text())
    claves = [x.lower() for x in v["claves"]]
    # Quien siga con esto sin nosotros puede quitar las tres claves y las fuentes: entonces el programa solo hace caso a los nueve puestos,
    # y para eso la red tiene que tener un contrato Registro. Lo que no vale es dejarlo a medias.
    solo_puestos = not claves and not v["fuentes"]
    if solo_puestos and not (perfil and red["contratos"].get("registro")):
        malos.append("herramientas/versiones.json no lleva claves y cmd/red/red.json no tiene un contrato Registro donde los puestos aprueben "
                     "versiones: quien instale esta no recibiría nunca un aviso de seguridad. Cómo crear las claves: despliegue/REDES-DE-PRUEBA.md")
    if not solo_puestos and (len(set(claves)) != 3 or len(claves) != 3 or not all(re.fullmatch(r"[0-9a-f]{64}", x) for x in claves)):
        malos.append("herramientas/versiones.json necesita las tres claves públicas de versión, distintas, o ninguna. Cómo crearlas: despliegue/REDES-DE-PRUEBA.md")
    if not solo_puestos and (not v["fuentes"] or not all(x.startswith("https://") for x in v["fuentes"])):
        malos.append("herramientas/versiones.json necesita en «fuentes» la dirección https donde se publicarán los avisos de versión")
    if "@" not in v["contacto"]:
        malos.append("herramientas/versiones.json necesita en «contacto» un correo al que escribir")
    if not perfil:
        malos.append("cmd/red/red.json dice que todavía no hay red: quien instale esta versión no podría unirse a ninguna")
    elif not all(c["responsable"] and c["contacto"] for c in red["contestadores"]):  # puede no traer ninguno: entonces elige siempre quien pregunta
        malos.append("cmd/red/red.json no dice quién responde de algún equipo que contesta, o su contacto")
    huecos = sorted(set(re.findall(r"\[[A-ZÁÉÍÓÚÑ][^]\n]*]", pathlib.Path("web/src/textos/legal.ts").read_text())))
    if huecos:
        malos.append("en los textos legales falta rellenar: " + ", ".join(huecos))
    elif any(x in f.read_text() for f in pathlib.Path("web/dist/assets").glob("*.js") for x in ("[EMPRESA]", "[COMPANY]", "[CORREO", "E-MAIL]")):
        malos.append("web/dist está construida con los textos legales de antes: hay que volver a construirla")
    pagina = pathlib.Path("web/dist/index.html")
    if perfil and pagina.exists():  # sin ella, la página se fiaría de la lista de puestos y puertas que le diera quien la enseñara
        dentro = re.search(r'<script id="red" type="application/json">(.*?)</script>', pagina.read_text(), re.S)
        if not dentro or json.loads(dentro[1]) != red:
            malos.append("la página no lleva dentro esta red: (cd web && npm run publicar)")
if malos:
    sys.exit(f"construir: la versión {version} no se puede hacer:\n  - " + "\n  - ".join(malos))
REVISAR
if [ -n "$comprobar" ]; then echo "La versión $version se puede hacer."; exit 0; fi

# La fecha va dentro del programa: es la del último cambio o, si se construye desde red-VERSIÓN-codigo.tar.gz, la que llevan sus ficheros. Así
# sale lo mismo, byte a byte, sin tener el repositorio.
if [ -e .git ]; then epoca=$(git log -1 --format=%ct); else epoca=$(stat -c %Y go.mod 2>/dev/null || stat -f %m go.mod); fi
export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$epoca}
fecha=$(date -u -d "@$SOURCE_DATE_EPOCH" +%Y-%m-%d 2>/dev/null || date -u -r "$SOURCE_DATE_EPOCH" +%Y-%m-%d)

json() { python3 -I -c 'import json,sys; v=json.load(open(sys.argv[1]))[sys.argv[2]]; print(",".join(v) if isinstance(v,list) else v)' "$1" "$2"; }
nombre=$(json spec/nombres.json red)
claves=$(json herramientas/versiones.json claves)
fuentes=$(json herramientas/versiones.json fuentes)
contacto=$(json herramientas/versiones.json contacto)
[[ "$nombre" =~ ^[A-Za-z0-9]+$ ]] || { echo "construir: el nombre visible solo puede llevar letras y números" >&2; exit 1; }
corto=$(tr '[:upper:]' '[:lower:]' <<<"$nombre")

mkdir -p "$salida" "$cache"
salida=$(cd "$salida" && pwd)
cache=$(cd "$cache" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'echo "construir: ha fallado en la línea $LINENO" >&2' ERR

# Se compila una copia de lo mismo que se publica como código: así no puede ir dentro del programa nada que no se vea, los recursos de Windows
# no ensucian el código y la ruta no influye.
codigo="$tmp/red-$version-codigo"
herramientas/codigo.sh "$codigo"
cp -Rp "$codigo" "$tmp/arbol"
cd "$tmp/arbol"

export CGO_ENABLED=0 GOFLAGS="-trimpath -buildvcs=false -mod=readonly"
# El ensamblador de una biblioteca (gnark-crypto) mete en el programa la ruta de sus ficheros, y -trimpath no la quita. Con la misma ruta en todos los
# ordenadores sale el mismo programa, byte a byte. Lo ya compilado con otra ruta no sirve: por eso se guarda aparte.
modulos=$(go env GOMODCACHE); mkdir -p "$modulos"; [ "$modulos" = /tmp/red-modulos ] || ln -sfn "$modulos" /tmp/red-modulos
export GOMODCACHE=/tmp/red-modulos GOCACHE="$(go env GOCACHE)-red"
go build -o "$tmp/paquete" ./herramientas/paquete
"$tmp/paquete" iconos "$tmp/iconos"
"$tmp/paquete" licencias "$tmp/LICENCIAS.txt"

ld="-s -w -buildid= -X main.version=$version -X main.fecha=$fecha -X colmena/interno/app.Nombre=$nombre"
ld+=" -X colmena/interno/app.ClavesVersion=$claves -X colmena/interno/app.FuentesVersion=$fuentes"

# comun CARPETA CLASE: lo que llevan todos los paquetes
comun() {
  echo "$2" >"$1/paquete.txt"
  cp "$codigo/LICENSE" "$1/LICENSE.txt"
  cp "$tmp/LICENCIAS.txt" "$1/LICENCIAS.txt"
}
leeme() { sed -e "s/@NOMBRE@/$nombre/g" -e "s/@VERSION@/$version/g" -e "s/@CORTO@/$corto/g" "$codigo/instaladores/$1" >"$2"; }

linux() {
  local arq=$1 x=$2 d="$tmp/red-$version-linux-$2"
  echo "== Linux $arq"
  mkdir -p "$d"
  GOOS=linux GOARCH=$arq go build -ldflags "$ld" -o "$d/red" ./cmd/red
  "$tmp/paquete" motor -so linux -arq "$arq" -cache "$cache" -destino "$d/motor"
  "$tmp/paquete" dependencias -so linux "$d"
  comun "$d" tgz
  leeme linux/LEEME.txt "$d/LEEME.txt"
  cp "$tmp/iconos/icono-128.png" "$d/icono.png"
  "$tmp/paquete" comprimir "$d" "$salida/red-$version-linux-$x.tar.gz"

  # .deb: lo mismo, repartido como manda Debian
  local r="$tmp/deb-$arq" glibc cxx
  mkdir -p "$r/DEBIAN" "$r/usr/lib/$corto" "$r/usr/bin" "$r/usr/share/applications" "$r/usr/share/doc/$corto"
  cp -r "$d/red" "$d/motor" "$r/usr/lib/$corto/"
  rm "$r/usr/lib/$corto/motor/LICENSE.txt"
  find "$r/usr/lib/$corto/motor" -name '*.so*' -exec chmod 644 {} +
  echo deb >"$r/usr/lib/$corto/paquete.txt"
  ln -s "../lib/$corto/red" "$r/usr/bin/$corto"
  for l in 16 22 24 32 48 64 128 256 512; do
    mkdir -p "$r/usr/share/icons/hicolor/${l}x$l/apps"
    cp "$tmp/iconos/icono-$l.png" "$r/usr/share/icons/hicolor/${l}x$l/apps/$corto.png"
  done
  leeme linux/programa.desktop "$r/usr/share/applications/$corto.desktop"
  { leeme linux/copyright /dev/stdout; sed 's/^$/./; s/^/ /' "$tmp/LICENCIAS.txt"; } >"$r/usr/share/doc/$corto/copyright"
  # Versiones mínimas que piden de verdad las piezas del motor.
  find "$d/motor" -type f ! -name '*.txt' -exec readelf -VW {} + >"$tmp/simbolos.txt"
  glibc=$(grep -o 'GLIBC_[0-9.]*' "$tmp/simbolos.txt" | sort -uV | tail -1 | cut -d_ -f2)
  cxx=$(grep -o 'GLIBCXX_3\.4\.[0-9]*' "$tmp/simbolos.txt" | sort -uV | tail -1 | cut -d. -f3)
  if [ -z "$glibc" ] || [ -z "$cxx" ]; then echo "construir: no sé qué versión de glibc hace falta" >&2; exit 1; fi
  # GLIBCXX_3.4.30 = GCC 12, .31/.32 = 13, .33 = 14
  local gcc=12
  if [ "$cxx" -ge 31 ]; then gcc=13; fi
  if [ "$cxx" -ge 33 ]; then gcc=14; fi
  cat >"$r/DEBIAN/control" <<CONTROL
Package: $corto
Version: ${version/-/\~}
Architecture: $arq
Maintainer: Red abierta de IA <${contacto:-sin-contacto@example.invalid}>
Installed-Size: $(du -k -s --apparent-size "$r/usr" | cut -f1)
Depends: libc6 (>= $glibc), libstdc++6 (>= $gcc), libgcc-s1, libgomp1, libssl3 | libssl3t64, ca-certificates
Recommends: xdg-utils, polkitd | policykit-1, libvulkan1, libxext6, libegl1
Section: science
Priority: optional
Description: IA abierta que funciona con los ordenadores de quienes quieren ayudar
 Trae una IA privada: lo que le preguntes no sale de tu ordenador. Si quieres,
 ayuda a una red de voluntarios cuando no estás usando el ordenador.
 .
 Versión de prueba. La moneda de ensayo no vale nada.
CONTROL
  (cd "$r" && find usr -type f -print0 | sort -z | xargs -0 md5sum) >"$r/DEBIAN/md5sums"
  chmod -R u=rwX,go=rX "$r"
  find "$r" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +
  dpkg-deb --root-owner-group -Zxz -b "$r" "$salida/red-$version-linux-$x.deb" >/dev/null
}

windows() {
  local d="$tmp/red-$version-windows-x64" t v
  echo "== Windows amd64"
  mkdir -p "$d"
  # Icono y datos de versión dentro del .exe. go-winres no entra en go.mod: se usa fijada aquí.
  v=${version%%-*}
  mkdir -p "$tmp/winres"
  for t in 16 20 24 32 40 48 64 256; do cp "$tmp/iconos/icono-$t.png" "$tmp/winres/"; done
  sed -e "s/@NOMBRE@/$nombre/g" -e "s/@VERSION4@/$v.0/g" -e "s/@VERSION@/$version/g" "$codigo/instaladores/windows/winres.json" >"$tmp/winres/winres.json"
  (cd "$tmp" && GOFLAGS=-mod=mod go run github.com/tc-hib/go-winres@v0.3.3 make --in "$tmp/winres/winres.json" --arch amd64 --out "$tmp/arbol/cmd/red/rsrc")
  GOOS=windows GOARCH=amd64 go build -ldflags "$ld" -o "$d/red.exe" ./cmd/red
  GOOS=windows GOARCH=amd64 go build -ldflags "$ld -H=windowsgui" -o "$d/$nombre.exe" ./cmd/red
  rm -f "$tmp"/arbol/cmd/red/rsrc*.syso
  "$tmp/paquete" motor -so windows -arq amd64 -cache "$cache" -destino "$d/motor"
  comun "$d" zip
  leeme windows/LEEME.txt "$d/LEEME.txt"
  sed -i 's/$/\r/' "$d/LEEME.txt"
  rm -rf "$salida/windows-amd64"
  mkdir -p "$salida/windows-amd64"
  cp -r "$d" "$salida/windows-amd64/programa"
  cp "$tmp/iconos/icono.ico" "$tmp"/iconos/asistente-*.png "$salida/windows-amd64/"
  echo instalador >"$salida/windows-amd64/instalador.txt"
  printf '#define Version "%s"\n#define Version4 "%s.0"\n#define Nombre "%s"\n' "$version" "$v" "$nombre" >"$salida/windows-amd64/datos.iss"
  if [ -n "$dll" ]; then
    for t in msvcp140.dll vcruntime140.dll vcruntime140_1.dll; do cp "$dll/$t" "$d/motor/"; done
    "$tmp/paquete" dependencias -so windows "$d"
    "$tmp/paquete" comprimir "$d" "$salida/red-$version-windows-x64.zip"
  else
    echo "   (faltan las bibliotecas de Microsoft: carpeta preparada, sin .zip)"
  fi
}

# rcodesign firma aplicaciones de Mac desde Linux. Versión y resumen fijados.
rcodesign() {
  if command -v codesign >/dev/null; then echo codesign; return; fi
  local b="$cache/rcodesign-0.29.0" u="https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign%2F0.29.0/apple-codesign-0.29.0-x86_64-unknown-linux-musl.tar.gz"
  if [ ! -x "$b" ]; then
    curl -fsSL --retry 3 -o "$tmp/rc.tgz" "$u"
    echo "dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002  $tmp/rc.tgz" | sha256sum -c --quiet - >&2
    tar -xzf "$tmp/rc.tgz" -C "$tmp" --strip-components=1 apple-codesign-0.29.0-x86_64-unknown-linux-musl/rcodesign
    mv "$tmp/rcodesign" "$b"
  fi
  echo "$b"
}

mac() {
  local d="$tmp/mac/$nombre.app" f
  echo "== macOS arm64"
  mkdir -p "$d/Contents/MacOS" "$d/Contents/Resources"
  GOOS=darwin GOARCH=arm64 go build -ldflags "$ld" -o "$d/Contents/MacOS/red" ./cmd/red
  "$tmp/paquete" motor -so darwin -arq arm64 -cache "$cache" -destino "$d/Contents/Resources/motor"
  comun "$d/Contents/Resources" app
  leeme macos/LEEME.txt "$d/Contents/Resources/LEEME.txt"
  leeme macos/Info.plist "$d/Contents/Info.plist"
  sed -i.viejo "s/@VERSION3@/${version%%-*}/g" "$d/Contents/Info.plist" && rm "$d/Contents/Info.plist.viejo"
  cp "$tmp/iconos/icono.icns" "$d/Contents/Resources/"
  "$tmp/paquete" dependencias -so darwin "$d"
  # Firma «ad hoc»: no dice quién lo ha hecho, pero sin ella el Mac dice que está «dañado».
  f=$(rcodesign)
  if [ "$f" = codesign ]; then
    find "$d/Contents/Resources/motor" -type f ! -name '*.txt' -exec codesign -f -s - {} +
    codesign -f -s - "$d"
    codesign --verify --deep --strict "$d"
  else
    "$f" sign "$d" >"$tmp/firma.txt" 2>&1 || { cat "$tmp/firma.txt" >&2; exit 1; }
  fi
  [ -s "$d/Contents/_CodeSignature/CodeResources" ] || { echo "construir: la .app ha quedado sin firmar" >&2; exit 1; }
  "$tmp/paquete" comprimir "$d" "$salida/red-$version-mac-arm64.zip"
}

for s in "${sistemas[@]}"; do
  case "$s" in
    linux-amd64) linux amd64 x64 ;;
    linux-arm64) linux arm64 arm64 ;;
    windows-amd64) windows ;;
    darwin-arm64) mac ;;
  esac
done
# El código con el que se hace viaja con la versión, y las puertas lo dan igual que los paquetes: quien quiera comprobarla, o hacer la
# siguiente sin nosotros, no depende de que siga abierta ninguna cuenta.
echo "== Código"
"$tmp/paquete" comprimir "$codigo" "$salida/red-$version-codigo.tar.gz"
cp "$tmp/paquete" "$salida/.paquete"
echo "== Hecho: versión $version en $salida"
(cd "$salida" && find . -maxdepth 1 -name "red-$version-*" -type f -exec ls -l {} + | awk '{print $5, $9}')
