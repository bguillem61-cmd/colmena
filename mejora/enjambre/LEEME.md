# El enjambre

Varios equipos, en sitios distintos y unidos por internet normal, enseñan juntos un mismo **añadido** al modelo. Es el método de
`entrenar/grpo.py` (ocho respuestas propias a cada ejercicio: sube las que aciertan y baja las que fallan), repartido.

## Cómo funciona

- **La mesa** guarda el añadido, reparte ejercicios, junta lo que llega y da los pasos. No necesita tarjeta: solo Python y numpy.
- **Cada equipo** pide ejercicios, escribe las respuestas con su tarjeta, las corrige con un programa, calcula en qué dirección
  habría que cambiar el añadido y manda solo eso (30 MB). Mientras se envía, ya está con lo siguiente.
- **Manda el reloj.** Un paso se cierra cada minuto con lo que haya llegado. Nadie espera a nadie: el potente aporta más, el
  lento menos, y lo que llega uno, dos o tres pasos tarde todavía vale.
- **Se entra y se sale cuando se quiere.** Quien entra baja el añadido (122 MB) y empieza. Si uno se apaga de golpe, sus
  ejercicios se vuelven a repartir. Si se apaga la mesa, al volver sigue por donde iba y los equipos insisten hasta que vuelve.
- **Todos tienen el mismo añadido.** La mesa publica cada cambio redondeado a 8 bits; aplicarlo es una suma que sale igual, bit a
  bit, en cualquier procesador. Cada paso lleva la huella (sha256) y cada equipo la comprueba.

### Por qué juntar equipos cunde

Con más equipos no hay más pasos, sino pasos con más ejercicios. Si un paso lleva *k* veces más ejercicios que el de
referencia (16), la tasa se multiplica por raíz(*k*) y las dos memorias de Adam olvidan *k* veces más deprisa. Así un paso
grande vale, salvo ruido, por *k* pasos pequeños (Malladi y otros, 2022, arXiv 2205.10287). Hay una prueba con números al azar.

### Contra quien miente

- Todo lo que se aporta va firmado con la clave del equipo.
- Uno de cada diez aportes, sin avisar, lo rehace otro equipo **a partir de las respuestas entregadas**: vuelve a poner las
  notas, mira si esas fichas son las que salen con el azar público y repite el cálculo. No se repiten desde cero porque dos
  tarjetas distintas eligen de vez en cuando una ficha distinta, y desde ahí la respuesta entera cambia.
- Si no cuadra, un tercero desempata, y el que falla queda fuera. Con solo dos equipos no hay desempate: queda apuntado.
- Todo lo que aportó quien queda fuera **se deshace**: la mesa vuelve a dar los pasos sin ello y los demás reciben el añadido limpio como un
  cambio más. Con treinta pasos tarda menos de un minuto.
- Un aporte más grande de lo normal se recorta a tres veces la mediana; si pasa de seis y hay tres equipos o más, no cuenta. En
  los dos casos se repasa.
- Con tres equipos o más, ninguno pesa más de la mitad de un paso.

Lo que hace cada uno (ejercicios, fichas escritas y aprendidas, repasos) queda en `diario.jsonl`; las respuestas, en `respuestas/`.

## Ponerlo en marcha

En las órdenes, `ENJAMBRE_INVITACION` es un secreto de 16 letras o más, el mismo para toda la carrera. No viaja nunca: cada
equipo saca de él su clave y firma. Hace falta para pedir trabajo, aportar y apagar. Leer los resultados es libre.

```sh
cd mejora
python -m enjambre.mesa crear --carpeta E --config BASE/config.json --manifiesto M --banco bolsa.jsonl --azar <64 hex> --minutos 45
python -m enjambre.mesa servir --carpeta E --puerto 8080
python -m enjambre.equipo --mesa http://IP:8080 --nombre a1 --modelo fichero.gguf        # en cada equipo; solo cambia el nombre
python -m enjambre.recoger --mesa http://IP:8080 --salida resultados                      # desde cualquier sitio; solo Python, sin secreto
```

Se practica con toda la bolsa menos los últimos 800 ejercicios, que quedan aparte (`apartados.jsonl`) para mirar cómo va sin gastar ningún
examen; con `--lista` se dicen uno a uno. Sin permiso (`--repetir si`) ninguno se practica dos veces. Todos los ajustes de `mesa crear` están
en `mesa.py`, con su valor normal.

Al acabar, `python -m enjambre.hechos E` cuenta lo que pasó a partir de los ficheros: si se paró, quién entró y salió, qué se perdió, si todos
acabaron con el mismo añadido y si lo apuntado a cada equipo coincide con lo que entregó.

### En máquinas alquiladas que solo aceptan una orden de arranque

```sh
python -m enjambre.paquete --manifiesto M --llama LLAMA_SRC --salida enjambre.tgz          # se niega si el manifiesto no es el fijado
python -m enjambre.paquete --solo-datos --meter bolsa.jsonl=B --salida datos.tgz
python -m enjambre.orden --papel mesa   --nombre a1 --paquete URL --sha SHA --datos URL --datos-sha SHA --hasta 2026-12-30T03:00 \
    --ajustes "--azar <64 hex> --minutos 45 --equipos-al-empezar 2" --despues 'python3 -m abierto.examen $COPIA --preguntas …'
python -m enjambre.orden --papel equipo --nombre a2 --paquete URL --sha SHA --hasta 2026-12-30T03:00 --mesa http://IP:PUERTO
python -m enjambre.orden --papel orden  --nombre t1 --paquete URL --sha SHA --datos … --hasta … --ajustes 'python3 -m abierto.carrera … --salida $SALIDA/x'
```

Cada una escribe la orden de arranque y las variables (con `--salida`, en un fichero JSON); falta añadir `ENJAMBRE_INVITACION`. Lo primero
que hace la máquina es poner en marcha el reloj que **la borra a la hora de `--hasta`**, pase lo que pase. Si algo falla, lo dice y se
borra a los dos minutos. Un equipo se borra al acabar. Una mesa espera a que se recojan los resultados: se borra al llegar la hora, o
antes si se recogen con `--acabar`, que sí necesita la invitación.

Las órdenes de la comparación entera las hace `enjambre.plan`; están contadas en `PLAN.md`. En vez de los ajustes de una carrera se le puede
dar a la máquina una lista (`turnos.py`): carreras suyas, carreras de otra en las que ayuda, exámenes y cualquier otro trabajo, uno detrás de
otro. Así se prepara una sola vez y no se queda parada. Con
`--sin-modelo`, una orden cualquiera corre en cualquier imagen que traiga bash y Python 3.12, sin bajar el modelo ni instalar nada.

Sin `--paquete` o sin `--datos`, la máquina abre su puerto y espera a que se los suban con `enjambre.recoger --subir`, también con la
invitación. Un equipo que se une a una mesa se baja el código de ella. En todos los casos se comprueba el sha256.

En el registro, la línea `MESA http://IP:PUERTO` dice la dirección que hay que dar a los demás equipos. Al acabar, unas líneas
`RESUMEN i/n …` llevan lo importante comprimido, por si falla la recogida: `python -m enjambre.resumen leer registro.txt`. La imagen
`pytorch/pytorch:2.14.1-cuda13.0-cudnn9-runtime` necesita un controlador de NVIDIA **580 o más nuevo** (CUDA 13).

La primera máquina conviene que solo mida: `--papel orden --ajustes 'python3 -m enjambre.primera --bolsa $DATOS/bolsa.jsonl --minutos 11'`.
En unos diez minutos de tarjeta dice cuánto tarda en estar lista, las fichas por segundo escribiendo (con 64, 128 y 256 filas) y
aprendiendo, la memoria que usa, cómo va una carrera corta y si el añadido cambia lo que contesta el modelo.

## Qué no está demostrado

- **Nada de esto ha corrido todavía en una tarjeta gráfica.** Las pruebas usan un modelo minúsculo con pesos al azar.
- La invitación compartida vale para una carrera nuestra, no para una red abierta: ahí cada equipo firmará con su cuenta.
- Quien monta la mesa podría apuntar cosas que no han pasado. Para descubrirlo están las respuestas y los cambios, que son públicos:
  cualquiera puede volver a sumar.

## Pruebas

```sh
python -m pytest enjambre/pruebas
```

Comprueban que un equipo solo hace lo mismo que `grpo.py`; que tres dan el mismo paso que uno; que se puede entrar a mitad, apagar un
equipo y la mesa de golpe y seguir; que quien inventa respuestas o manda de más queda fuera; que la orden de arranque, tal cual, monta la
mesa, une otra máquina, examina y deja recoger los resultados; que dos carreras seguidas en las mismas máquinas no se mezclan; que varias
máquinas con listas distintas se encuentran donde toca; y que cada orden del plan la entiende el programa al que llama.
