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
# El conversor de llama.cpp, para comparar con él lo que hacen los puestos por su cuenta. Vale si sus ficheros son, uno a uno, los de la versión fijada (mejora/entrenar/conversor.py).
src=/root/herr/llama-src mejora=$aqui/../../mejora
commit=$(sed -n 's/^COMMIT = "\([0-9a-f]\{40\}\)".*/\1/p' "$mejora/entrenar/conversor.py")
mkdir -p "$src"
curl -fsSL --retry 5 "https://codeload.github.com/ggml-org/llama.cpp/tar.gz/$commit" |
  tar xz -C "$src" --strip-components=1 --wildcards '*/convert_lora_to_gguf.py' '*/convert_hf_to_gguf.py' '*/conversion/*' '*/gguf-py/*' '*/LICENSE'
(cd "$mejora" && python3 -c "from entrenar import conversor; conversor.comprobar('$src')")
