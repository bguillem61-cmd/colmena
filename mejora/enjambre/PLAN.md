# El plan de hoy, máquina a máquina

Las reglas con las que se decide están en `abierto/REGLAS.md`, y lo que cambia hoy, en `abierto/ADENDA.md`. Las órdenes no se escriben a mano:
las hace `enjambre.plan`, y una prueba comprueba que cada programa las entiende y que las tablas de esta página dicen lo mismo que él.

**A las 16:50 UTC tiene que estar todo recogido y las máquinas borradas.**

## Qué cabe según la hora a la que llegue la clave

Todo está calculado para 3.000 fichas por segundo y 400 por respuesta, sin fallos. «Recogido» es cuando están las respuestas de todos los
exámenes. El mentiroso va después y se puede quitar sin perder nada más.

| Si la clave llega | Versión | Fase 3 empieza | Redes cerradas | Preguntas | Recogido | Con el mentiroso |
|---|---|---|---|---|---|---|
| 10:00 | normal | 11:38 | 14:02 | 14:22 | 15:03 | 15:58 |
| 11:00 | rápida | 12:07 | 14:31 | 14:51 | 15:32 | 16:27 |
| 12:00 | rápida, sin mentiroso | 13:07 | 15:31 | 15:51 | 16:32 | no cabe |

Lo más tarde que puede llegar la clave, sin nada de margen: 10:52 con la versión normal entera y 11:46 sin mentiroso; 11:23 con la rápida entera
y 12:17 sin mentiroso. **Después de las 12:17 no cabe**: la máquina sola necesita dos horas, y antes hay que calibrar y después hacer el examen.

**La versión rápida** gana 31 minutos. `calibrar-a` y `calibrar-b` se alquilan a la vez que `primera`, y la tasa se busca en tres máquinas,
`tasa-1`, `tasa-2` y `tasa-3`, en vez de una detrás de otra. Lo malo: si algo falla al arrancar, falla en tres máquinas y no en una.

### Qué se quita primero

1. **Para ganar tiempo**, `mentiroso` y `sin-defensas`, con `--sin mentiroso,sin-defensas`: 55 minutos de cuatro máquinas. La regla 15 queda sin
   decidir. No hay nada más que quitar que acorte el día: lo demás corre a la vez que las `sola`.
2. **Para gastar menos**, después de eso, `grande-1`. `cuaderno-1`, `cuaderno-2` y `control-1` ocupan ratos de máquinas que harían falta igual.
3. **No se quita**: `red1`, `red2`, `red4`, `sola`, `cambios` y sus exámenes. Sin alguno de ellos no se puede decidir si está resuelto.

## El dinero

| Versión | Máquinas | Sin fallos, con las ofertas de hoy | A la hora límite y al tope de la tabla, con tráfico |
|---|---|---|---|
| Normal | 15 | 15,3 $ | 19,7 $ |
| Normal, sin mentiroso | 15 | 14,4 $ | 18,3 $ |
| Rápida | 17 | 15,7 $ | 20,2 $: se pasa |
| Rápida, sin mentiroso | 17 | 14,8 $ | 18,9 $ |

Las ofertas son de las 09:14 UTC. Entonces solo había diez dueños distintos con una RTX 5090 interrumpible por debajo de 0,45 $ la hora.

**Topes por hora:** 0,55 `primera`; 0,45 las sueltas; en la fase 3, 0,37 de media entre las diez y ninguna por encima de 0,45. Si la media pasa de
0,37, o con la versión rápida, se quita al mentiroso antes de alquilar. Si a una interrumpible se la quitan un rato, al volver sigue por donde
iba, pero el reloj corre: las tres `s` y `a1`, mejor a demanda si la diferencia es pequeña.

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
    "examenes": "https://…/examenes"}
   ```

   En `examenes` irán apareciendo `examen-K.preguntas.jsonl`, `examen-K.breve.jsonl` y `examen-K.otras.jsonl`. Las preguntas públicas son de otros
   y no se publican en claro: van en `publicas.preguntas.jsonl.cif`, que se hace con `python -m enjambre.bajar --cifrar FICHERO FICHERO.cif` y solo
   leen las máquinas con la misma invitación. Si no está, el examen contesta todo lo demás y lo dice.

3. **La invitación**: un secreto de 16 letras o más, el mismo en todas las máquinas.

## Las máquinas sueltas

`python -m enjambre.plan NOMBRE --sitio sitio.json --salida ordenes`, justo antes de alquilar: la hora de borrarse cuenta desde ahí.

| Trabajo | Minutos | Tope por hora | Datos | Lo que deja en resultados |
|---|---|---|---|---|
| `primera` | 35 | 0,55 | bolsa provisional y `referencia.jsonl` | `primera.json`: lo que tarda en prepararse, fichas por segundo escribiendo y aprendiendo, memoria, una carrera corta y si el añadido cambia la salida |
| `calibrar-a` | 41 | 0,45 | `calibrar`, `calibrar-2` y `campana` (los `.preguntas.jsonl`) | `base/examen-calibrar/respuestas.jsonl`: las 6.400 primeras |
| `calibrar-b` | 44 | 0,45 | los mismos | `base/examen-calibrar` (las otras 3.616), `base/examen-calibrar-2` y `campana` |
| `tasa` | 87 | 0,45 | bolsa provisional | `lr.json`: la tasa elegida y las notas de las tres; y las tres carreras |
| `tasa-1`, `tasa-2`, `tasa-3` | 44 | 0,45 | bolsa provisional | cada una, su carrera con su nota. Se juntan con `python -m enjambre.serie --cambia lr --juntar A/lr-2e-05 B/lr-5e-05 C/lr-0.0001 --salida T` |
| `grande-1` | 88 | 0,45 | ninguno | `respuestas/1-metodo-grande`. Se alquila cuando las redes estén cerradas |

## Las diez de la fase 3

```sh
python -m enjambre.plan fase3 --sitio sitio.json --tasa 5e-5 --salida ordenes                                  # a1, x, z, s1, s2 y s3
python -m enjambre.plan fase3 --sitio sitio.json --tasa 5e-5 --salida ordenes --mesa a1=http://IP:PUERTO       # a2, a3 y a4
python -m enjambre.plan fase3 --sitio sitio.json --tasa 5e-5 --salida ordenes --mesa x=http://IP:PUERTO        # y
```

`a1` y `x` escriben `MESA http://IP:PUERTO` al principio de su registro, antes de estar listas: en cuanto sale, se alquilan las demás. Cada máquina
se alquila una vez y va encadenando lo suyo. Una carrera de varias empieza cuando están todas, o a los 12 minutos de estar lista la primera, con
las que haya. Los minutos cuentan desde que se alquilan; los de «se borra sola» llevan 25 por si las preguntas se retrasan y 12 para recoger.

| Máquina | Se borra sola | Lo que hace, y cuándo |
|---|---|---|
| `a1` | 291 | `red4-1` 12-45, `red4-2` 45-78, `red4-3` 78-111, `cambios` 111-144, examen 164-199, `mentiroso` 199-232, `sin-defensas` 232-250 |
| `a2`, `a3`, `a4` | 287 | ayudan a `a1` en todas sus carreras; examen desde el 164 |
| `x` | 233 | `red1-1` 12-45, `red2-1` 45-78, `red2-2` 78-111, examen 164-196 |
| `y` | 223 | `red1-2` 12-45, ayuda a `x` en `red2-1` y `red2-2`, `cuaderno-2` 111-144, examen 164-186 |
| `z` | 228 | `red1-3` 12-45, `cuaderno-1` 45-78, `control-1` 78-111, examen 164-191 |
| `s1` | 235 | `sola-1` 12-135, examen 164-198 |
| `s2` | 232 | `sola-2` 12-135, examen 164-195 |
| `s3` | 227 | `sola-3` 12-135, examen 164-190 |

Sin el mentiroso, `a1` se borra a los 236; `a2` y `a4`, a los 231; y `a3`, a los 229.

- **Quién contesta qué.** Cada red la examina la máquina que la ha hecho, y así no tiene que viajar. El modelo de partida, con sus votos, se
  reparte entre las que tienen hueco. Todo queda en `respuestas/K-VERSION/`, como lo lee `abierto.decidir`.
- **`red1-R`, `red4-R` y `sola-R`** son la repetición R: empiezan del mismo añadido y practican los ejercicios en el mismo orden. La prueba pequeña
  usa los exámenes 1, 2 y 3; la comparación, los 4, 5 y 6. Los tres `red1` valen para las dos.
- **`control-1`** es un equipo con la tasa de cuatro: el doble, o lo que salga con `--k` y la *k* media de una carrera de un equipo.
- **`cambios`** empieza con tres equipos: `a3` se apaga de golpe en el minuto 12 y `a4` entra en el 15.
- **En `mentiroso` y `sin-defensas`** miente `a4`. En la segunda no se repasa ni se recorta nada.

## Los exámenes

Las preguntas no existen hasta que todas las redes están cerradas. Al cerrar cada una, el registro dice `CERRADA NOMBRE sha256`. Es el de su
`metodo.json`, que lleva dentro el de todos sus ficheros: con eso se congela, sin esperar a recoger nada. Después van la ronda de drand (10 minutos como poco), fabricar los seis
exámenes y publicarlos. Las máquinas preguntan cada 20 segundos y empiezan solas.

## Qué mirar

- **`primera`**: `escribir_128.fichas_por_segundo`. Con menos de 1.500 se para y se arregla (regla 17). También `aprender.elegido`,
  `como_el_motor_oficial.vale` y `maquina.arranque`, los segundos que ha tardado cada fase. Con lo medido, `--velocidad` y `--fichas` ajustan los minutos.
- **Una carrera**: una línea por paso, con ejercicios, equipos, aciertos y *k*. Si pone `APARTADO`, `NO CUADRA` o `FUERA` sin que nadie mienta a
  propósito, hay que mirarlo antes de seguir.
- **El final de cada máquina**: `LISTO: resultados en http://IP:PUERTO` y, encima, las líneas `RESUMEN i/n …`. `python -m enjambre.resumen leer registro.txt`
  saca lo importante aunque no se pueda recoger nada más. Los añadidos no caben ahí: sin recogerlos se pierden al borrar la máquina.
- **Recoger**: `python -m enjambre.recoger --mesa http://IP:PUERTO --salida resultados/X --sin banco.jsonl`. Se puede repetir a mitad: solo baja lo nuevo.

## Si se cae una máquina

- **Una que ayuda** (`a2`, `a3`, `a4`, `y`): la carrera sigue sin ella. Para la siguiente se puede alquilar otra con la misma orden, escrita de nuevo.
- **Una que lleva carreras**: lo que estuviera cerrado y recogido vale. Lo demás se repite en otra máquina con el mismo azar y se apunta (regla 4):
  un trabajo de un solo equipo, con `python -m enjambre.plan sola-2 …`. Su examen se hace después con `enjambre.examinar` y `--redes`.
