#!/usr/bin/env bash
# Deja un Ubuntu limpio listo para las pruebas largas: los tres Python que usan los guiones, donde los buscan.  prepara.sh [entrenar grande gimnasio]
set -eu
aqui=$(cd "$(dirname "$0")" && pwd)
sudo install -d -o "$(id -un)" /root/herr && sudo chmod o+x /root
python3 -m pip install --quiet --user --break-system-packages uv==0.11.7 coincurve pycryptodome
export PATH="$HOME/.local/bin:$PATH"
for v in "${@:-entrenar}"; do
  uv venv --quiet --python 3.13 "/root/herr/venv-$v"
  uv pip install --quiet --python "/root/herr/venv-$v/bin/python" --index-strategy unsafe-best-match --extra-index-url https://download.pytorch.org/whl/cpu -r "$aqui/$v.txt"
done
