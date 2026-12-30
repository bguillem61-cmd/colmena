# Mejora 1 (experimental)

`mejora-1.gguf` es un añadido de 61 MB para **Qwen3.5-4B**, el modelo abierto de Alibaba (equipo Qwen, licencia Apache 2.0). Solo sirve con ese modelo.

**Es experimental.** No ha pasado el examen final del proyecto, así que la red no la usa y no la recomendamos para nada importante. Puede contestar
peor que el modelo original en cosas que no hemos medido.

## Cómo se hizo

- La hicieron cuatro ordenadores alquilados, en sitios distintos de Estados Unidos, Canadá y Dinamarca, unidos por internet normal, en 30 minutos del
  30 de diciembre de 2026. Los pagó el proyecto: no eran voluntarios.
- Aprendió de sus propias respuestas a ejercicios que corrige un programa. No se usó ninguna respuesta de otra IA ni datos personales.
- Los ejercicios salen de plantillas propias y de fuentes con licencia abierta. Están en el código: `mejora/banco/fuentes.json`.
- Es la red `red4-1` de la comparación. Se eligió **antes** de ver ninguna nota, para no quedarse con la que saliera mejor por suerte:
  [reglas/INCIDENCIAS.md](https://github.com/bguillem61-cmd/colmena/blob/experimentos/reglas/INCIDENCIAS.md).
- Todo lo que pasó en la red, paso a paso, está en la rama
  [`redes`](https://github.com/bguillem61-cmd/colmena/tree/redes).

## Cuánto mejora

Pendiente: las notas se pondrán aquí cuando acabe el examen, sean buenas o malas.

## Usarla

Con [llama.cpp](https://github.com/ggml-org/llama.cpp) y el modelo de partida reducido a 4 bits:

```bash
llama-server -m qwen3.5-4b-q4_k_m.gguf --lora mejora-1.gguf
```

| Fichero | sha256 |
|---|---|
| `mejora-1.gguf` | `c0562bab76e3d2ba1579675ef4c483760425eb741928710f588663bd919d85a8` |
| `qwen3.5-4b-q4_k_m.gguf`, el de partida | `00fe7986ff5f6b463e62455821146049db6f9313603938a70800d1fb69ef11a4` |

Licencia: Apache 2.0, la misma que el modelo de partida. El cambio respecto al original es este añadido.
