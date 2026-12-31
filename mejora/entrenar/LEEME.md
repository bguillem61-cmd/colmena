# Entrenar la mejora

Aquí está todo lo que hace falta para que el modelo aprenda de sus propias respuestas y para que cualquiera pueda
repetirlo. El modelo original no se toca nunca: lo que se entrena es un **añadido** pequeño (LoRA, unos 60 MB) que se
carga junto al fichero de siempre.

Tres reglas que cumple el código:

1. **Solo enseña el propio modelo.** Lo que se le pone como objetivo en cada posición es la ficha que él mismo elige
   al releer la respuesta con el azar público. Si alguien cambia una ficha, queda como contexto y nunca como objetivo.
2. **Nadie elige.** El azar de cada respuesta, el orden de los datos, qué intentos cuentan y los valores iniciales del
   añadido salen de rondas públicas de drand posteriores a publicar lo que decide esa ronda. Cada azar se sortea una vez.
3. **Todo se puede repetir.** Con la misma tarjeta gráfica y los mismos programas, dos ejecuciones dan el mismo sha256.

## No depende de un modelo concreto

La plantilla, las fichas que no se pueden escribir, el muestreo y el sha256 del fichero los dice el **manifiesto**. Lo único
que cambia de una familia de modelos a otra está en una tabla corta, `modelos.py`: qué piezas pueden llevar añadido y cómo se
llaman en cada sitio.

| Familia | Piezas con añadido | Pesos con los que se entrena |
|---|---|---|
| Qwen3.5 | atención normal, atención lineal y MLP | los del propio fichero que se sirve, desempaquetados |
| Gemma 4 | atención y MLP | los originales de Google: el fichero que se sirve es una copia exacta de ellos |
| Ministral 3, Qwen3 | atención y MLP | falta escribir cómo se desempaquetan |

Con Qwen3.5 se entrena con **los mismos números que tiene la red**, no con los originales: `desempaquetar` deshace el
redondeo a pocos bits y guarda el resultado. Así el añadido aprende con los errores de redondeo con los que va a trabajar.
El fichero que se sirve no se puede volver a hacer con el conversor v1.2.0: juntaría dos piezas de la atención lineal y el
añadido no encajaría.

## Los pasos

Se ejecutan desde la carpeta `mejora/` con `python -m entrenar.<programa>`. Todos explican sus opciones con `--help`.

| Programa | Qué hace |
|---|---|
| `ruido` | El azar público y la elección de cada ficha: la misma cuenta que `interno/motor/muestreo.go`, con numpy y con PyTorch |
| `desempaquetar` | Saca del fichero de la red la configuración, el vocabulario y los pesos para entrenar |
| `intentos_gpu` | Escribe muchos intentos a la vez en una tarjeta. Guarda todos, acertados o no. Si se corta, sigue por donde iba |
| `repasar` | Vuelve a leer los intentos y mide cuánto se alejan (nota R). `repasar cruzar` repite una muestra con el motor oficial |
| `elegir` | La regla pública: qué ejercicios se pueden aprender y qué filas van al brazo de control |
| `grpo` | **El finalista.** Compara ocho respuestas propias a cada ejercicio: sube las que aciertan y baja las que fallan |
| `entrenar` | El brazo de control: una vuelta sobre respuestas acertadas ya elegidas. Es también el plan de reserva |
| `convertir` | Pasa el añadido al formato del motor oficial, lo revisa entero y comprueba que hace lo mismo que el entrenado |
| `comprobar` | Trabajo 0: controlador, fichas de entrada, parecido entre PyTorch y el fichero servido |
| `medir_velocidad` | Cuánto frena el añadido al leer y al escribir |
| `ciclo` | Prepara los ficheros de cada trabajo, sortea, resume aciertos, decide si se puede seguir y compara dos ejecuciones |
| `alquilar` | Lanza y sigue los trabajos en Hugging Face, con tope de gasto |

## Un ciclo entero

Hace falta una sola clave: la de Hugging Face, guardada como secreto de red para `huggingface.co`, con permiso para lanzar
trabajos y para escribir en los repositorios y almacenes de la organización. Los programas nunca la piden ni la escriben. La
organización tiene que tener saldo y la recarga automática **apagada**. Para ver cualquier petición sin enviarla, `--simular`.

```sh
export C=ciclos/c1 M=../spec/manifiestos/MODELO.json G=FICHERO.gguf LLAMA_SRC=llama.cpp ORG=ORGANIZACION
export B=datos/es-1/banco.jsonl R=datos/es-1/recuerdo.jsonl BASE=base
A="python -m entrenar.alquilar" CC="--ciclo $C --org $ORG"

# Antes, gratis y sin clave
python -m entrenar.desempaquetar --modelo $G --manifiesto $M --salida $BASE --solo-config
python -m entrenar.comprobar referencia --modelo $G --manifiesto $M --banco $B $R --salida ref.jsonl
python -m entrenar.ciclo pruebas --ciclo $C --manifiesto $M --banco $B $R --referencia ref.jsonl

# Ensayo de céntimos, sin tarjeta: instalar, montar, desempaquetar, escribir y bajar
$A preparar $CC --si
$A subir $CC --si
$A lanzar previo $CC --si && $A seguir $CC && $A bajar c1/previo $CC

# Trabajo 0: comprobaciones, 50 pasos en dos máquinas, velocidad y aciertos por tipo de ejercicio
$A lanzar 0 $CC --si && $A lanzar 0b $CC --si && $A seguir $CC && $A bajar c1/trabajo0 $CC
python -m entrenar.ciclo decidir --ciclo $C        # si se puede seguir y cuánto costará lo que falta; escribe los límites de tiempo
python -m entrenar.repasar cruzar --modelo $G --base $BASE --manifiesto $M --banco $C/banco-referencia.jsonl --turnos $C/turnos-prueba.json \
    --intentos $C/salida/c1/trabajo0/respuestas-bf16.jsonl --salida cruce.jsonl      # el motor oficial repasa lo que escribió la tarjeta

# Trabajo 1: los intentos. Solo tipos que el modelo acierta entre el 15 y el 75 %
python -m entrenar.ciclo tasas --base $BASE --manifiesto $M --banco $C/banco-tasas.jsonl --intentos $C/salida/c1/trabajo0/tasas --salida tasas.jsonl
python -m entrenar.ciclo congelar --ciclo $C --manifiesto $M --banco $B --recuerdo $R --tasas tasas.jsonl    # se publica lo que escribe; espera el azar
$A subir $CC --si && $A lanzar 1 $CC --si && $A seguir $CC && $A bajar c1/intentos $CC && $A bajar c1/intentos-recuerdo $CC && $A bajar c1/revisiones $CC
S=$C/salida/c1
python -m entrenar.ciclo azar --ciclo $C --para azar_sorteo $S/intentos $S/intentos-recuerdo $S/revisiones
python -m entrenar.elegir --base $BASE --manifiesto $M --banco $C/banco.jsonl $C/recuerdo.jsonl --asignadas $C/asignadas.jsonl \
    --intentos $S/intentos $S/intentos-recuerdo --revisiones $S/revisiones --azar-sorteo $C/ciclo.json --salida datos-c1
cp datos-c1/aprendibles.jsonl datos-c1/datos.jsonl $C/
python -m entrenar.ciclo azar --ciclo $C --para azar_entreno $C/aprendibles.jsonl $C/datos.jsonl

# Trabajo 2: el finalista, dos veces, y el control. Cada uno se convierte solo al formato del motor
$A subir $CC --si && $A lanzar 2 $CC --si && $A lanzar control $CC --si && $A seguir $CC
$A bajar c1 $CC
python -m entrenar.ciclo iguales $S/finalista-1 $S/finalista-2       # si no son idénticas, no se ofrece nada

# Aquí, sin nada alquilado: la conversión da el mismo fichero y el motor oficial hace lo mismo que el entrenador
python -m entrenar.convertir --base $BASE --entreno $S/finalista-1 --llama $LLAMA_SRC --salida finalista.gguf && cmp finalista.gguf $S/finalista-1.gguf
python -m entrenar.convertir --base $BASE --entreno $S/control --llama $LLAMA_SRC --salida control.gguf --modelo $G
```

El examen final lo explica `veredicto/`. Cuando `congelacion.json`, `azar.json` y `vetados.json` están en `$C/examen/`:

```sh
$A lanzar vigilante $CC --si && $A seguir $CC      # antes de congelar el examen: convierte el modelo que etiqueta la seguridad
$A subir $CC --si && $A lanzar 3 $CC --si && $A seguir $CC && $A bajar c1 $CC --examen
```

El examen escribe en un almacén **privado**: lleva preguntas peligrosas con sus respuestas y pruebas que no se pueden volver a
publicar. Todo lo demás es público.

Donde haya un ordenador compartido, las órdenes que cargan un modelo de verdad van detrás de `flock /tmp/modelo.lock`.
`LLAMA_SRC` es el código de llama.cpp v1.2.0 (commit `7b923e60…`); los programas comprueban que sea ese. Cada orden que se manda
a alquilar se puede leer antes con `alquilar lanzar … --simular`, y las pruebas ejecutan esas mismas órdenes, letra por letra,
con un modelo minúsculo (`pruebas/test_ciclo.py`).

### El tope de gasto

- `alquilar` escribe siempre lo máximo que puede costar un trabajo: los minutos de límite por lo que cuesta cada uno.
- No lanza nada si eso, más lo ya gastado, pasa de **18 dólares**. Cuenta también los trabajos de la organización que no están
  apuntados en la carpeta del ciclo, por si se pierde la carpeta.
- Para pasar de ahí hay que decirlo en esa misma orden con `--subir-tope`, y nunca puede ser más de **25**.
- Cada trabajo se para solo al llegar a su límite de tiempo. Una petición de lanzar nunca se repite sola.

## Los ajustes del finalista

100 pasos; en cada uno, 16 ejercicios y 8 respuestas con ruido público. Premio 1 si el corrector tolerante da por bueno el
resultado y 0 si no; una respuesta cortada o en bucle es 0; no hay premio por la forma. LoRA r=16, alfa=32; tasa 8e-6 con 10
pasos de subida y bajada en coseno; recorte de razón 0,2 y de gradiente 1,0; castigo KL de 0,04 respecto al modelo original;
una actualización por lote. Solo vale el último paso: no se escoge entre copias.

Las probabilidades se miden **dentro del conjunto de fichas del que se sorteó** (las que pasan min_p, 64 como mucho). Si se
midieran contra todo el vocabulario, el modelo se volvería más tajante aunque no aprendiera nada (hay una prueba de esto).

Al aprender se guarda solo la entrada de cada capa y lo demás se vuelve a calcular. Da los mismos bits, cuesta un tercio más de
cuentas y ocupa unas veinte veces menos: así cualquier respuesta cabe en una tarjeta de 24 GB.

## Repetir un añadido publicado

Hace falta la misma tarjeta, la imagen fijada por su resumen y la carpeta de entrada, que es pública. Una sola orden: la que
enseña `alquilar lanzar 2 --simular`. Si el sha256 sale distinto, `ciclo iguales` dice en qué paso se separaron las dos
ejecuciones, porque cada paso deja un resumen encadenado con el anterior. Con otra tarjeta saldrán otros bits: ahí se pueden
comprobar los intentos y el examen, pero no el entrenamiento.

## Qué se ha medido ya (29 de diciembre de 2026, 4 núcleos, sin tarjeta gráfica)

- **PyTorch y el fichero que se sirve son casi el mismo modelo.** Diez preguntas en español y 480 posiciones de texto escrito por
  el propio modelo, con el motor oficial a un lado y PyTorch en bf16 al otro. El límite que nos ponemos es una distancia (KL) de
  0,005 por ficha.

  | | Qwen3.5 4B, pesos desempaquetados | Gemma 4 E2B, pesos de Google |
  |---|---|---|
  | Distancia por ficha | 0,0025 | 0,0010 |
  | La opción más probable coincide | 97,9 % | 98,8 % |
  | Con el mismo azar, eligen la misma ficha | 96,9 % | 98,8 % |
  | Nota R más alta de las diez (límite 0,08) | 0,033 | 0,017 |

- **Las fichas de entrada son las mismas** con el tokenizador de aquí y con el oficial: 832 textos con Qwen y 728 con Gemma, sin
  ninguna diferencia.
- **El añadido hace lo mismo en el motor oficial que en el entrenador**, en todas las piezas de Qwen3.5 (también la atención lineal),
  de Gemma 4 y de Ministral 3. Está probado con modelos minúsculos y pesos al azar, no con los de verdad.
- **Dos entrenamientos salen idénticos, bit a bit,** en este procesador y con el modelo minúsculo.
- **El añadido frena el motor.** Con Gemma 4 E2B y el ordenador ocupado, leer iba un 10 % más despacio y escribir, entre un 18 y un
  26 %. Con un rango menor (r=8) no mejora. Con Qwen3.5 no está medido.

## Qué no está demostrado

- **No tenemos apuntada ninguna ejecución entera de esta carpeta en una tarjeta gráfica.** Lo que sí ha corrido en tarjetas es [`enjambre/`](../enjambre/LEEME.md), que usa varias
  piezas de aquí. Que dos máquinas alquiladas den los mismos bits, y cuánto
  tarda cada paso, se sabrá con el trabajo 0. Si los bits no coinciden, ningún añadido se ofrece.
- **No está demostrado que el modelo mejore.** Eso lo dice el examen, no este entrenamiento. Lo más probable en tareas nunca
  practicadas es que no se note.
- Nadie puede demostrar que un añadido no lleva un disparador escondido. Los datos públicos y una copia idéntica hecha por
  otra persona reducen el riesgo; ninguna prueba lo elimina.
- El filtro de datos personales se equivoca a veces en los dos sentidos: por eso una persona lee 100 filas al azar.
- **Entrenar con los pesos de verdad no se ha probado aquí**: en este procesador cada paso tarda minutos. Sí se ha comprobado que el
  modelo de 4B se carga y escribe con el añadido puesto.
- Con respuestas muy cortas hay poca evidencia, y entonces la regla pide que coincidan todas las fichas. Descarta bastantes
  respuestas honradas hechas en otro tipo de máquina.

## Requisitos

En tu ordenador (Python 3.12 o 3.13, sin tarjeta): `pip install torch==2.14.1 --index-url https://download.pytorch.org/whl/cpu`,
`pip install --no-deps --require-hashes -r entrenar/requisitos.txt` y `pip install gguf==0.19.0 py_ecc==8.0.0 pytest==9.2.0`.

En la máquina alquilada, `requisitos.txt` fija versión y sha256 de cada paquete, todos con más de 14 días. La imagen ya trae
PyTorch 2.14.1, y el lector de ficheros del motor va con el código de llama.cpp que se sube. El fichero se hizo así:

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
oficial con el añadido da lo mismo que PyTorch, en las dos familias. Los ejercicios de prueba son cifras y signos, sin una sola
palabra. Lo que necesita el motor, el código de llama.cpp o los vocabularios se salta si no está (`LLAMA_DIR`, `LLAMA_SRC`,
`QWEN_GGUF`, `BASE_E2B`).
