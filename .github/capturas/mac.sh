set -x; mkdir -p fotos
defaults write -g AppleLanguages '("es-ES")'; defaults write -g AppleLocale es_ES; killall Finder; sleep 3
zip=$(ls paquetes/red-*-mac-arm64.zip | head -1); mkdir -p "$HOME/Downloads/prueba"; cp "$zip" "$HOME/Downloads/prueba/"
ditto -x -k "$zip" "$HOME/Downloads/prueba"; ls -la "$HOME/Downloads/prueba"
open "$HOME/Downloads/prueba"; sleep 4
osascript -e 'tell application "Finder" to set bounds of front window to {120, 90, 900, 560}' -e 'tell application "Finder" to set current view of front window to icon view' || true
sleep 2; screencapture -x fotos/1-carpeta.png
app=$(ls -d "$HOME"/Downloads/prueba/*.app | head -1); cp -R "$app" /Applications/; n=$(basename "$app")
# Como si se hubiera bajado de internet: así sale lo que de verdad ve la persona.
xattr -w com.apple.quarantine "0083;$(printf %x $(date +%s));Safari;" "/Applications/$n"
open "/Applications/$n" & sleep 9; screencapture -x fotos/2-al-abrir.png; killall CoreServicesUIAgent || true
xattr -dr com.apple.quarantine "/Applications/$n"; open "/Applications/$n"; sleep 14; screencapture -x fotos/3-abierto.png
"/Applications/$n/Contents/MacOS/red" cerrar || true; ls -la fotos
