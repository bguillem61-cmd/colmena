"""Un vocabulario pequeño, de una ficha por byte, para las máquinas donde no está el del modelo grande (12 MB, y lo dan las puertas). Con él se escribe y se vuelve a leer cualquier respuesta.

    python _vocabulario.py SALIDA.json        lo llama correr.sh
"""

import sys

from tokenizers import Tokenizer, decoders, models, pre_tokenizers

t = Tokenizer(models.BPE(vocab={c: i for i, c in enumerate(sorted(pre_tokenizers.ByteLevel.alphabet()))}, merges=[]))
t.pre_tokenizer, t.decoder = pre_tokenizers.ByteLevel(add_prefix_space=False), decoders.ByteLevel()
t.save(sys.argv[1])
