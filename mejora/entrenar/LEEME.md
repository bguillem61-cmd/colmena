# Entrenar la mejora

Aquí está todo lo que hace falta para que el modelo aprenda de sus propias respuestas y para que cualquiera pueda
repetirlo. El modelo original (Gemma 4 E2B, pesos de Google con licencia Apache 2.0) no se toca nunca: lo que se
entrena es un **añadido** pequeño (LoRA, 48 MB) que se carga junto al fichero de siempre.

Tres reglas que cumple el código:

1. **Solo enseña el propio modelo.** Lo que se le pone como objetivo en cada posición es la ficha que él mismo elige
   al releer la respuesta con el azar público. Si alguien cambia una ficha, queda como contexto y nunca como objetivo.
2. **Nadie elige.** El azar de cada respuesta, el orden de los datos, qué intentos cuentan y los valores iniciales del
   añadido salen de rondas públicas de drand posteriores a publicar lo que decide esa ronda.
3. **Todo se puede repetir.** Con la misma tarjeta gráfica y los mismos programas, dos ejecuciones dan el mismo sha256.

## Los pasos

Se ejecutan desde la carpeta `mejora/` con `python -m entrenar.<programa>`. Todos explican sus opciones con `--help`.

| Programa | Qué hace |
|---|---|
| `ruido` | El azar público y la elección de cada ficha: la misma cuenta que `interno/motor/muestreo.go`, con numpy y con PyTorch |
| `intentos_gpu` | Escribe muchos intentos a la vez en una tarjeta. Guarda todos, acertados o no. Si se corta, sigue por donde iba |
| `repasar` | Vuelve a leer los intentos y mide cuánto se alejan (nota R). `repasar cruzar` repite una muestra con el motor oficial |
| `elegir` | La regla pública: qué ejercicios se pueden aprender y qué filas van al brazo de control |
| `grpo` | **El finalista.** Compara ocho respuestas propias a cada ejercicio: sube las que aciertan y baja las que fallan |
| `entrenar` | El brazo de control: una vuelta sobre respuestas acertadas ya elegidas. Es también el plan de reserva |
| `convertir` | Pasa el añadido al formato del motor oficial, lo revisa entero y comprueba que hace lo mismo que el entrenado |
| `comprobar` | Trabajo 0: controlador, pesos, fichas de entrada, parecido entre PyTorch y el fichero servido |
| `medir_velocidad` | Cuánto frena el añadido al leer y al escribir |
| `ciclo` | Prepara los ficheros de cada trabajo, resume aciertos por familia y compara dos ejecuciones |
| `alquilar` | Lanza y sigue los trabajos en Hugging Face, con tope de gasto |

## Un ciclo entero

`C` es la carpeta del ciclo (por ejemplo `ciclos/c1`), `M` el manifiesto del modelo, `ORG` la organización de Hugging Face.
Antes hace falta: la organización con saldo y la recarga automática **apagada**, y la clave guardada como secreto de red
para `huggingface.co`. Los programas nunca la piden ni la escriben. Para ver las peticiones sin enviarlas, `--simular`.

```sh
# 0. Referencia del motor oficial, gratis y en cualquier procesador
flock /tmp/modelo.lock python -m entrenar.comprobar referencia --modelo FICHERO.gguf --manifiesto M --banco B --salida ref.jsonl
python -m entrenar.ciclo pruebas --ciclo C --manifiesto M --banco B --referencia ref.jsonl
python -m entrenar.alquilar preparar --ciclo C --org ORG --si
python -m entrenar.alquilar subir --ciclo C --org ORG --si
python -m entrenar.alquilar lanzar previo --ciclo C --org ORG --si  # menos de un céntimo: ¿se montan las carpetas y se puede escribir?
python -m entrenar.alquilar lanzar 0 --ciclo C --org ORG --si       # comprobaciones, 50 pasos, velocidad y aciertos por familia
python -m entrenar.alquilar lanzar 0b --ciclo C --org ORG --si      # los mismos 50 pasos en otra máquina
python -m entrenar.alquilar seguir --ciclo C --org ORG
python -m entrenar.alquilar bajar c1/trabajo0 --ciclo C --org ORG
python -m entrenar.ciclo decidir --ciclo C                          # si se puede seguir, con qué máquina y cuánto tardará
# y al revés: el motor oficial repasa aquí las respuestas que escribió la tarjeta
flock /tmp/modelo.lock python -m entrenar.repasar cruzar --modelo FICHERO.gguf --base BASE --manifiesto M --banco C/banco-referencia.jsonl \
    --turnos C/turnos-prueba.json --intentos C/salida/c1/trabajo0/respuestas-bf16.jsonl --salida cruce.jsonl

# 1. Solo familias que el modelo acierta entre el 15 y el 75 %. Se publica el resumen y DESPUÉS sale la ronda N de drand
python -m entrenar.ciclo tasas --base BASE --manifiesto M --banco C/banco-tasas.jsonl --intentos C/salida/c1/trabajo0/tasas --salida tasas.jsonl
python -m entrenar.ciclo congelar --ciclo C --manifiesto M --banco banco.jsonl --recuerdo recuerdo.jsonl --tasas tasas.jsonl --ronda N
python -m entrenar.alquilar subir --ciclo C --org ORG --si
python -m entrenar.alquilar lanzar 1 --ciclo C --org ORG --si
python -m entrenar.alquilar seguir --ciclo C --org ORG
python -m entrenar.alquilar bajar c1 --ciclo C --org ORG
python -m entrenar.elegir --base BASE --manifiesto M --banco C/banco.jsonl C/recuerdo.jsonl --asignadas C/asignadas.jsonl \
    --intentos C/salida/c1/intentos C/salida/c1/intentos-recuerdo --revisiones C/salida/c1/revisiones --azar-sorteo HEX --salida datos
cp datos/aprendibles.jsonl datos/datos.jsonl C/

# 2. Se publican los resúmenes de esos ficheros; la ronda siguiente es `azar_entreno` y se escribe en C/ciclo.json
python -m entrenar.alquilar subir --ciclo C --org ORG --si
python -m entrenar.alquilar lanzar 2 --ciclo C --org ORG --si       # el finalista, dos veces
python -m entrenar.alquilar lanzar control --ciclo C --org ORG --si
python -m entrenar.alquilar seguir --ciclo C --org ORG
python -m entrenar.alquilar bajar c1 --ciclo C --org ORG
python -m entrenar.ciclo iguales C/salida/c1/finalista-1 C/salida/c1/finalista-2

# 3. Sin nada alquilado: convertir, revisar y comparar con el motor oficial
flock /tmp/modelo.lock python -m entrenar.convertir --base BASE --entreno C/salida/c1/finalista-1 --llama LLAMA_SRC --salida anadido.gguf
flock /tmp/modelo.lock python -m entrenar.convertir --base BASE --entreno C/salida/c1/control --llama LLAMA_SRC --salida control.gguf --modelo FICHERO.gguf
```

El examen final está en la carpeta `veredicto/`. Para hacerlo en una tarjeta alquilada, se escribe su orden en `ciclo.json`
(`"orden_examen"`; en esa imagen el motor está en `/app`, el modelo en `/gguf` y la entrada en `/e`) y se lanza el trabajo 3.

`BASE` es la carpeta con `config.json`, `tokenizer.json` y los pesos de `google/gemma-4-E2B-it-qat-q4_0-unquantized` en la
revisión `6befbaca…`; `LLAMA_SRC`, el código de llama.cpp v1.2.0 (commit `7b923e60…`). `convertir` comprueba que sea ese.

Cada orden que se manda a alquilar se puede leer antes con `alquilar lanzar … --simular`, y las pruebas ejecutan esas
mismas órdenes, letra por letra, con un modelo minúsculo (`pruebas/test_ciclo.py`).

### El tope de gasto

`alquilar` escribe siempre lo máximo que puede costar un trabajo (los minutos de límite por lo que cuesta cada uno) y no lanza
nada si eso, más lo ya gastado, pasa de 20 dólares. El tope se puede bajar en `ciclo.json` y no se puede subir. Cada trabajo
se para solo al llegar a su límite de tiempo. Una petición de lanzar nunca se repite sola.

## Los ajustes del finalista

100 pasos; en cada uno, 16 ejercicios y 8 respuestas con ruido público. Premio 1 si el corrector tolerante da por bueno el
resultado y 0 si no; una respuesta cortada o en bucle es 0; no hay premio por la forma. LoRA r=16, alfa=32, siete
proyecciones; tasa 8e-6 con 10 pasos de subida y bajada en coseno; recorte de razón 0,2 y de gradiente 1,0; castigo KL de
0,04 respecto al modelo original; una actualización por lote. Solo vale el último paso: no se escoge entre copias.
Las probabilidades se miden **dentro del conjunto de fichas del que se sorteó** (las que pasan min_p, 64 como mucho). Si se
midieran contra todo el vocabulario, el modelo se volvería más tajante aunque no aprendiera nada (hay una prueba de esto).

## Repetir un añadido publicado

Hace falta la misma tarjeta (A10G), la imagen fijada por su resumen y la carpeta de entrada, que es pública. Una sola orden:
la que enseña `alquilar lanzar 2 --simular`. Si el sha256 sale distinto, `ciclo iguales` dice en qué paso se separaron las
dos ejecuciones, porque cada paso deja un resumen encadenado con el anterior. Con otra tarjeta saldrán otros bits: ahí se
pueden comprobar los intentos y el examen, pero no el entrenamiento.

## Qué se ha medido ya (29 de diciembre de 2026, 4 núcleos, sin tarjeta gráfica)

- **PyTorch y el fichero que se sirve son casi el mismo modelo.** Con 10 preguntas en español y 480 posiciones de texto escrito
  por el propio modelo, la distancia (KL) es de 0,0010 por ficha con PyTorch en bf16 y de 0,0007 en float32; la opción más
  probable coincide en el 98,8 % y el 99,0 % de las posiciones. Con el mismo azar, los dos eligen la misma ficha en el 98,8 % y
  el 99,4 %. Las 10 respuestas del motor oficial pasan el repaso (la nota R más alta es 0,017 y el límite, 0,08).
- **Las fichas de entrada son las mismas.** 728 textos del banco (20.597 fichas) y 14 cadenas raras dan los mismos números
  con el tokenizador de aquí y con el oficial.
@@MEDIDAS@@

## Qué no está demostrado

- **Nada de esto se ha ejecutado todavía en una tarjeta gráfica.** Que dos máquinas alquiladas den los mismos bits, y cuánto
  tarda cada paso, se sabrá con el trabajo 0. Si los bits no coinciden, ningún añadido se ofrece.
- **No está demostrado que el modelo mejore.** Eso lo dice el examen, no este entrenamiento. Lo más probable en tareas nunca
  practicadas es que no se note.
- Nadie puede demostrar que un añadido no lleva un disparador escondido. Los datos públicos y una copia idéntica hecha por
  otra persona reducen el riesgo; ninguna prueba lo elimina.
- El filtro de datos personales se equivoca a veces en los dos sentidos: por eso una persona lee 100 filas al azar.
- Con respuestas muy cortas hay poca evidencia, y entonces la regla pide que coincidan todas las fichas. Descarta bastantes
  respuestas honradas hechas en otro tipo de máquina: 4 de 10 en la prueba de arriba en bf16 y 1 de 10 en float32. Por eso los
  recibos de los nodos se repasan con `--tipo f32`.

## Requisitos

En tu ordenador (Python 3.12 o 3.13, sin tarjeta): `pip install torch==2.14.1 --index-url https://download.pytorch.org/whl/cpu`,
`pip install --no-deps --require-hashes -r entrenar/requisitos.txt` y `pip install gguf==0.19.0 py_ecc==8.0.0 pytest==9.2.0`.

En la máquina alquilada, `requisitos.txt` fija versión y sha256 de cada paquete, todos con más de 14 días. La imagen ya trae
PyTorch 2.14.1. El fichero se hizo así:

```sh
uv pip compile requisitos.in --python-version 3.12 --python-platform x86_64-manylinux_2_28 --exclude-newer 2026-12-15T00:00:00Z \
  --generate-hashes --index https://download.pytorch.org/whl/cpu --index-strategy unsafe-best-match -o requisitos.txt \
  --no-emit-package torch --no-emit-package sympy --no-emit-package networkx --no-emit-package mpmath --no-emit-package setuptools
```

## Pruebas

```sh
cd mejora && python -m pytest entrenar/pruebas
```

Comprueban todos los números de spec/MOTOR.md, las semillas y firmas contra las del programa en Go, que escribir por lotes da
lo mismo que ficha a ficha, que el repaso puntúa como la especificación, que dos entrenamientos salen idénticos y que el motor
oficial con el añadido da lo mismo que PyTorch. Los ejercicios de prueba son cifras y signos, sin una sola palabra. Lo que
necesita el motor, el código de llama.cpp o el tokenizador se salta si no está (`LLAMA_DIR`, `LLAMA_SRC`, `BASE_E2B`).
