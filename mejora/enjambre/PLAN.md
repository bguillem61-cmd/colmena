# El plan de hoy, máquina a máquina

Las reglas con las que se decide están en `abierto/REGLAS.md`, y lo que cambia hoy, en `abierto/ADENDA.md`. Las órdenes no se escriben a mano:
las hace `enjambre.plan`, y una prueba comprueba que cada programa las entiende y que las tablas de máquinas de esta página dicen lo mismo que él.

**A las 16:30 UTC tiene que estar todo recogido, y a las 16:50, todas las máquinas borradas.** Entre todo, 20 dólares como mucho. Nada va en
interrumpibles.

| | Máquinas | Horas | Gasto |
|---|---|---|---|
| Hecho hasta las 11:01, con la tasa repetida y el ensayo | | | 3,9 $ |
| Lo que falta de los cuadernos, la tasa y el ensayo | `y` | | 0,8 $ |
| **Las redes con varios equipos** | `a1` a `a4` | 10,3 | 6,8 $ |
| **La máquina sola, la red de 1 y todos los exámenes** | `s1` a `s3` | 11,9 | 6,7 $ |
| **En total** | | | **18,2 $** |

Entre 17,7 y 18,6 según los precios que se encuentren. El peor caso, 19,7: todas llegan a su hora límite sin que nadie las borre, y los precios suben un 5 %.

Entra todo lo que piden las reglas 6 a 14, menos el modelo mayor sin entrenar: la prueba pequeña se queda con dos métodos, y se dice. Quedan fuera también
el control de la tasa y el mentiroso, así que la regla 15 queda sin decidir.

## Lo que ya se ha medido

El 30 de diciembre, entre las 09:47 y las 11:03 UTC:

| | Procesador | Escribir, fichas por segundo | Aprender | Ejercicios por minuto |
|---|---|---|---|---|
| RTX 5090 | EPYC 9655 | 3.566 con 128 a la vez, 3.985 con las que caben | 2.560 | |
| RTX 5090 | i5-12400F | 2.300 a 3.100 | 2.200 a 2.600 | 24 a 29 |
| RTX 5090 | Ryzen 7 7800X3D | 2.100 a 2.600 | 2.100 a 2.400 | 22 a 24 |
| RTX 5090 | **EPYC 7K62** | **1.016** | **980** | **14** |
| RTX 4090 | EPYC 7313P | 1.545 con 128 a la vez | 1.085 | |

- **El procesador manda tanto como la tarjeta.** Con un EPYC de los 7xx2 o 7xx3, la misma 5090 hace la mitad: una así estropearía la comparación. Valen los
  Ryzen 7000 y 9000, los Core de 12.ª en adelante y los EPYC 9xx4 y 9xx5.
- **Un examen entero**: 3.448 fichas por segundo y 354 por respuesta. Con las preguntas más largas, 2.935 y 575. Aquí se cuentan 3.000 y 400.
- **Estar lista:** 20 segundos de imagen y entre 40 y 190 de programas, modelo y pesos.
- **Las interrumpibles no sirven:** nos quitaron cuatro de cinco, entre los 3 y los 11 minutos, también una libre y con el precio a demanda alto.
- **Recoger** una carrera son unos 170 MB, y a GitHub tardan más de un minuto.

## Por qué así

- **Siete para las redes.** Con seis no se ahorra: el trabajo es el mismo, 17 horas de tarjeta, y cada máquina solo añade diez minutos de prepararse y
  recoger. Y `sola` es una sola máquina durante dos horas: con seis, la tercera empezaría cuando acaban las otras dos, y no da tiempo.
- **Los cuadernos, aparte y antes.** No necesitan la tasa.
- **Los exámenes, en las `s`.** Alquilar otras tres costaría 0,8 $ solo de arrancar, recoger y tráfico. Al acabar `sola` hay que esperar unos 22 minutos a las
  preguntas de la comparación; en ese rato contestan las de la prueba pequeña, que ya existen.
- **Cada examen, entero en una máquina.** Así todas las versiones de una repetición pasan por la misma tarjeta.
- **Las 7800X3D cuestan un 40 % menos y hacen un 10 % menos.** Se reparten entre las `a` y las `s`, para que la red de 4 y la sola vayan parecidas, y se apunta.

## A qué hora acaba

Con los cuadernos en marcha desde las 10:55:

| Empiezan las redes | Prueba pequeña cerrada | Preguntas 1, 2 y 3 | Comparación cerrada | Preguntas 4, 5 y 6 | Todo contestado y recogido |
|---|---|---|---|---|---|
| 11:15 | 12:04 | 12:26 | 13:54 | 14:16 | 15:17 |
| 11:30 | 12:07 | 12:29 | 14:09 | 14:31 | 15:32 |
| 11:45 | 12:22 | 12:44 | 14:24 | 14:46 | 15:47 |
| 12:00 | 12:37 | 12:59 | 14:39 | 15:01 | 16:02 |
| 12:15 | 12:52 | 13:14 | 14:54 | 15:16 | 16:17 |

Lo más tarde que pueden empezar es a las 12:25. Las `a` tienen que ir las cuatro juntas; las `s` no dependen de nadie y pueden salir una a una.

## El freno

Antes de alquilar cada cosa se mira lo gastado. Si hay un fallo o suben los precios, se quita por este orden:

1. `cuaderno-2`: 0,3 $, borrando `y` en cuanto cierre el primero. Queda con una repetición, y se dice.
2. Los exámenes 1, 2 y 3: no ahorran casi nada, pero dejan antes las `s` si las preguntas de la comparación llegan pronto.
3. **No se quita**: `red1`, `red2`, `red4`, `sola`, `cambios` y los exámenes 4, 5 y 6. Sin alguno no se puede decidir si está resuelto.

Una `sola` que falle se repite entera (1,5 $) si aún da tiempo: tiene que empezar antes de las 13:00. Si no, se decide con dos.
Tope por hora: 0,72 en las `a`. En las `s`, que son las que más horas están, 0,62 hasta las 11:45 y después 0,70.

## Antes de empezar

1. **El paquete y los datos.** El paquete se niega a hacerse si el manifiesto no es el fijado o si ha cambiado algo de lo que se cerró.

   ```sh
   python -m enjambre.paquete --manifiesto M --llama LLAMA_SRC --cerrado BANCO_CERRADO --cerrado CODIGO_CERRADO --salida enjambre.tgz
   python -m enjambre.paquete --solo-datos --meter bolsa.jsonl=B --meter referencia.jsonl=R --salida datos.tgz
   ```

2. **`sitio.json`** dice de dónde lo bajan las máquinas y dónde está aquí. De los ficheros de aquí salen los sha256. Hay uno por cada paquete de
   datos: la bolsa provisional, las preguntas de calibrar y la bolsa definitiva.

   ```json
   {"paquete": "https://…/enjambre.tgz", "paquete_fichero": "/ruta/enjambre.tgz", "datos": "https://…/datos.tgz", "datos_fichero": "/ruta/datos.tgz",
    "examenes": "https://…/examenes", "redes": "https://…/redes", "tope": "2026-12-30T16:45"}
   ```

   En `examenes` irán apareciendo `examen-K.preguntas.jsonl` y `examen-K.breve.jsonl`. Las preguntas públicas son de otros y no se publican en
   claro: van en `publicas.preguntas.jsonl.cif`, que se hace con `python -m enjambre.bajar --cifrar FICHERO FICHERO.cif` y solo leen las máquinas con la
   misma invitación. Si no está, el examen contesta todo lo demás y lo dice. En `redes`, cada red en trozos de 45 MB con su `NOMBRE.json`: los hace `recoger --redes`.
   Las dos pueden ser una rama de GitHub, `https://raw.githubusercontent.com/DUEÑO/REPOSITORIO/RAMA`: las máquinas preguntan por su último cambio, y así no
   les afecta que GitHub recuerde cinco minutos lo que había.

3. **La invitación**: un secreto de 16 letras o más, el mismo en todas las máquinas.

## El ensayo

`python -m enjambre.plan ensayo`: todo lo que harán las demás, en pequeño y con la bolsa provisional, en dos máquinas. `x1` lleva una carrera de cuatro
minutos con `x2`, un cuaderno de tres y un examen con votos, frase breve y preguntas de una letra. No sirve para nada más. Tiene que salir `CERRADA
ensayo-red`, `CERRADA ensayo-cuaderno` y `EXAMEN 9 contestado por todas`.

## Las máquinas sueltas

`python -m enjambre.plan NOMBRE --sitio sitio.json --salida ordenes`, justo antes de alquilar: la hora de borrarse cuenta desde ahí.

| Trabajo | Minutos | Datos | Lo que deja en resultados |
|---|---|---|---|
| `primera` | 38 | bolsa provisional y `referencia.jsonl` | `primera.json`: lo que tarda en prepararse, fichas por segundo escribiendo y aprendiendo, memoria, una carrera corta y si el añadido cambia la salida |
| `calibrar-a` | 43 | `calibrar`, `calibrar-2` y `campana` (los `.preguntas.jsonl`) | `base/examen-calibrar/respuestas.jsonl`: las 6.400 primeras. Con `--desde` y `--hasta`, solo un trozo |
| `calibrar-b` | 44 | los mismos | `base/examen-calibrar` (las otras 3.616), `base/examen-calibrar-2` y `campana` |
| `tasa-1`, `tasa-2`, `tasa-3` | 46 | bolsa provisional | cada una, su carrera con su nota. Se juntan con `python -m enjambre.serie --cambia lr --juntar A/lr-2e-05 B/lr-5e-05 C/lr-0.0001 --salida T` |
| `tasa` | 85 | bolsa provisional | las tres seguidas en una máquina, y `lr.json` con la elegida |
| `grande-1` | 45 | ninguno | `respuestas/1-metodo-grande`. Hoy no se hace. Se alquila cuando exista el examen 1 |
| `motor` | 47 | `red4-1.gguf`, que es su `anadido.gguf` | `respuestas/K-motor-base` y `K-motor-red4-1`: los exámenes 4, 5 y 6 contestados con lo que usa la gente, el motor de la red y el modelo de 4 bits. Los que quepan en 19 minutos. Va en la imagen del motor y no decide nada |

## Las ocho que hacen las redes

```sh
python -m enjambre.plan cuadernos --sitio sitio.json --salida ordenes                                                       # y: en cuanto esté publicada la bolsa definitiva
python -m enjambre.plan redes --sitio sitio.json --tasa T --salida ordenes                                                  # a1, s1, s2 y s3
python -m enjambre.plan redes --sitio sitio.json --tasa T --salida ordenes --mesa a1=http://IP:PUERTO                       # a2 y a3
python -m enjambre.plan redes --sitio sitio.json --tasa T --salida ordenes --mesa a1=http://IP:PUERTO --mesa a3=http://IP:PUERTO       # a4
```

Cada una escribe `MESA http://IP:PUERTO` al principio de su registro, antes de estar lista. Se alquila una vez y va encadenando lo suyo. Una carrera de
varias empieza cuando están todas, o a los 12 minutos de estar lista la primera, con las que haya.

Los minutos cuentan desde que se alquila `a1`; en `y`, desde que se alquila ella. Los de «se borra sola» llevan 12 para recoger y 10 de retraso.

| Máquina | Se borra sola | Lo que hace, y cuándo |
|---|---|---|
| `a1` | 176 | `red4-1` 5-36, `red4-2` 36-68, `red4-3` 68-100, `red2-1` 100-131, `cambios` 131-154 |
| `a2` | 176 | ayuda a `a1` en todas. En `cambios` se apaga de golpe en el minuto 12, y ahí se borra: hacia el 145 |
| `a3` | 176 | ayuda a `a1` en todas menos `red2-1`; a la vez que esa lleva `red2-2` 100-131 |
| `a4` | 176 | ayuda a `a1` en todas menos `red2-1`, y a `a3` en `red2-2`. En `cambios` entra en el minuto 15. Al acabar no tiene nada que recoger y se borra |
| `s1` | 258 | `red1-1` 5-36, `sola-1` 36-158, `examen-1` 158-183, `examen-4` 183-236 |
| `s2` | 256 | `red1-2` 5-36, `sola-2` 36-158, `examen-2` 158-183, `examen-5` 183-234 |
| `s3` | 248 | `red1-3` 5-36, `sola-3` 36-158, `examen-3` 158-178, `examen-6` 180-226 |
| `y` | 90 | `cuaderno-1` 5-36, `cuaderno-2` 36-68 |

- **`red1-R`, `red4-R` y `sola-R`** son la repetición R, y se examinan con el examen R + 3: empiezan del mismo añadido y practican los ejercicios en el mismo
  orden. `red2` solo tiene dos. Los tres `red1` son también las tres veces de `aprender` en la prueba pequeña, con los exámenes 1, 2 y 3.
- **`cambios`** dura 22 minutos en vez de 30, porque solo se mira si aguanta. Empieza con tres equipos, y no se examina. Lleva vueltas de un paso en vez de
  1,6: hay un rato con solo dos equipos, y la regla 14 pide que el trabajo aceptado no pare más de dos minutos.
- **Todos los equipos cogen el trabajo igual:** los ejercicios que llenan su tarjeta, en vueltas de 1,6 pasos. La tasa sube y baja por reloj. Al final
  no se coge lo que ya no da tiempo a entregar.
- **Recoger sin esperar al final.** Cada red se puede recoger en cuanto su registro dice `CERRADA`, mientras la máquina sigue con lo siguiente: las `s`
  hacia el minuto 38, para la prueba pequeña, y `a1` y `a3` hacia el 133. Así al acabar solo queda lo último, y se borra antes. `--sin banco.jsonl,red4-1` no repite lo ya traído.

## Los exámenes

Las preguntas de una fase no existen hasta que están cerradas todas sus redes. Al cerrar cada una, el registro dice `CERRADA NOMBRE sha256`. Es el de su
`metodo.json`, que lleva dentro el de todos sus ficheros: con eso se congela. Después van la ronda de drand (10 minutos como poco), fabricar los exámenes y
publicarlos.

`s1`, `s2` y `s3` contestan cada una los dos de su repetición. Lo que ha hecho esa máquina ya está ahí; lo demás lo bajan de `redes`. Si algo no se ha publicado
todavía, lo esperan solas, mirando cada 20 segundos, hasta dos horas.

| Examen | En | Contesta | Hace falta publicado |
|---|---|---|---|
| 1, 2 y 3 | `s1`, `s2`, `s3` | `aprender`, que es `red1`, el modelo de partida con dos votos y con la frase breve, y `cuaderno` en el 1 y el 2 | sus preguntas, `cuaderno-1` y `cuaderno-2`, antes del minuto 158 |
| 4, 5 y 6 | `s1`, `s2`, `s3` | `sola`, `red1`, el modelo de partida con tres votos y con la frase breve, `red4`, y `red2` en el 4 y el 5 | sus preguntas y las públicas, `red4-1`, `red4-2`, `red4-3`, `red2-1` y `red2-2`, hacia el 180 |

Las redes se preparan con `python -m enjambre.recoger --salida resultados --redes CARPETA --solo red4-1,red2-1`, a partir de lo ya recogido y sin hablar con
ninguna máquina: unos 113 MB cada una, en tres trozos. El `anadido.gguf` no viaja, porque sale igual al convertir el añadido otra vez; al llegar se rehace y se
comprueba su sha256. Hay que publicar los trozos antes que el `NOMBRE.json`, o todo a la vez. Todo queda en `respuestas/K-VERSION/`, como lo lee
`abierto.decidir`. **Si una `s` se pierde**, se recoge lo que haya y lo demás se pide en otra: `python -m enjambre.plan examinar --versiones 4-red1,4-red2 --sitio sitio.json`.
Si al final sobran más de 0,5 $ y media hora, la misma orden sin `--versiones` contesta las preguntas dichas con otras palabras, que no deciden nada.

**Para decidir**: `python -m enjambre.juntar resultados CARPETA` reúne las respuestas de todas las máquinas y escribe `hechos.json`; dice qué falta. Con los exámenes y sus
soluciones en esa carpeta, `python -m abierto.decidir CARPETA`.

## Qué mirar

- **`primera`**: `escribir_128.fichas_por_segundo`. Con menos de 1.500 se para y se arregla (regla 17). También `aprender.elegido`,
  `como_el_motor_oficial.vale` y `maquina.arranque`, los segundos que ha tardado cada fase. Con lo medido, `--velocidad` y `--fichas` ajustan los minutos.
- **Una carrera**: una línea por paso, con ejercicios, equipos, aciertos y *k*. Cada vuelta debería llevar entre 30 y 70 ejercicios. Si pone `APARTADO`,
  `NO CUADRA` o `FUERA` sin que nadie mienta a propósito, hay que mirarlo antes de seguir. `tarde` en la última vuelta no es nada.
- **El final de cada máquina**: `LISTO: resultados en http://IP:PUERTO` y, encima, las líneas `RESUMEN i/n …`. `python -m enjambre.resumen leer registro.txt`
  saca lo importante aunque no se pueda recoger nada más; hay que pedir 5.000 líneas. Los añadidos no caben ahí: sin recogerlos se pierden al borrar la máquina.
- **Recoger**: `python -m enjambre.recoger --mesa http://IP:PUERTO --salida resultados/X --sin banco.jsonl`. Se puede repetir a mitad: solo baja lo nuevo.
  No se borra una máquina hasta que ha dicho que todo ha llegado entero.

## Si se cae una máquina

- **Una que ayuda** (`a2`, `a4`): la carrera sigue sin ella. Se alquila otra con la misma orden, escrita de nuevo, y entra en la carrera que toque.
- **Una que lleva carreras**: lo que estuviera cerrado y recogido vale. Lo demás se repite en otra máquina con el mismo azar y se apunta (regla 4):
  un trabajo de un solo equipo, con `python -m enjambre.plan sola-2 …`.
- **Si solo se ha apagado y vuelve**, no hay que hacer nada: la misma orden sigue por donde iba. En una carrera, el rato apagada no cuenta.
