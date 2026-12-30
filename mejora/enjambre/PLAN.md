# El plan, máquina a máquina

Todas las órdenes de la comparación. Las reglas con las que se decide están en `abierto/REGLAS.md`. Las órdenes no se escriben a mano: las
hace `enjambre.plan`, y una prueba comprueba que cada programa las entiende.

## Antes de empezar

1. **El paquete y los datos.** El paquete se niega a hacerse si el manifiesto no es el fijado o si ha cambiado algo de lo que se cerró.

   ```sh
   python -m enjambre.paquete --manifiesto M --llama LLAMA_SRC --cerrado BANCO_CERRADO --cerrado CODIGO_CERRADO --salida enjambre.tgz
   python -m enjambre.paquete --solo-datos --meter bolsa.jsonl=B --meter referencia.jsonl=R --salida datos.tgz
   ```

2. **`sitio.json`** dice de dónde lo bajan las máquinas y dónde está aquí. De los ficheros de aquí salen los sha256.

   ```json
   {"paquete": "https://…/enjambre.tgz", "paquete_fichero": "/ruta/enjambre.tgz", "datos": "https://…/datos.tgz", "datos_fichero": "/ruta/datos.tgz",
    "examenes": "https://…/examenes", "redes": "https://…/redes"}
   ```

   En `examenes` irán apareciendo `examen-K.preguntas.jsonl`, `examen-K.breve.jsonl` y `examen-K.otras.jsonl`. Las preguntas públicas son de otros
   y no se publican en claro: van en `publicas.preguntas.jsonl.cif`, que se hace con `python -m enjambre.bajar --cifrar FICHERO FICHERO.cif` y solo
   leen las máquinas con la misma invitación. Si no está, el examen contesta todo lo demás y lo dice. En `redes`, un `NOMBRE.tgz` por cada
   método cerrado: los hace `python -m enjambre.recoger --mesa http://IP:PUERTO --salida resultados/X --sin banco.jsonl --redes redes`. Se puede
   recoger cuantas veces se quiera, también a mitad: solo baja lo nuevo.

3. **La invitación**: un secreto de 16 letras o más, el mismo en todas las máquinas de un grupo.

## Cómo se lanza cada grupo

```sh
python -m enjambre.plan GRUPO --sitio sitio.json [--tasa 5e-5] [--velocidad 3000] --salida ordenes      # justo antes: la hora de borrarse cuenta desde aquí
```

Escribe `ordenes/GRUPO.a1.json` y dice sus minutos. Si el grupo tiene más máquinas, en cuanto el registro de `a1` diga
`MESA http://IP:PUERTO` (sale al principio, antes de estar lista) se repite la orden con `--mesa http://IP:PUERTO` y salen las demás. Pueden
ir preparándose mientras `a1` se prepara: insisten hasta que contesta. La carrera empieza cuando están todas, o a los 12 minutos de estar
lista la primera, con las que haya.

Con `+` los trabajos van uno detrás de otro en las mismas máquinas, y se ahorra prepararlas otra vez. Se pueden juntar o separar de otra
manera: si hay prisa, `red1-1` y `cuaderno-1` por separado acaban media hora antes.

## Los grupos, por orden

Los minutos son los que pasan hasta que la máquina se borra sola, y ya llevan 12 de prepararse y 15 para recoger. Lo normal es borrarla antes,
en cuanto se ha recogido. Están calculados para 3.000 fichas por segundo y 400 por respuesta: después de la primera máquina se ponen los
medidos con `--velocidad` y `--fichas`. El tope es de una RTX 5090, en dólares por hora con el disco incluido.

| Fase | Grupo | Máquinas × minutos | Tope por hora | Datos | Lo que deja en resultados |
|---|---|---|---|---|---|
| 0 | `primera` | 1 × 38 | 0,55 | bolsa provisional, `referencia.jsonl` | `primera.json`: lo que tarda en prepararse, fichas por segundo escribiendo y aprendiendo, memoria, una carrera corta y si el añadido cambia la salida |
| 1 | `calibrar-a` | 1 × 45 | 0,40 | `calibrar`, `calibrar-2` y `campana` (los `.preguntas.jsonl`) | `base/examen-calibrar/respuestas.jsonl`: las 6.400 primeras |
| 1 | `calibrar-b` | 1 × 47 | 0,40 | los mismos | `base/examen-calibrar` (las otras 3.616), `base/examen-calibrar-2` y `campana` |
| 2 | `tasa` | 1 × 92 | 0,45 | bolsa definitiva | `lr.json`: la tasa elegida y las notas de las tres; y las tres carreras |
| 3 | `red1-1+cuaderno-1` | 1 × 93 | 0,45 | bolsa definitiva | `red1-1` y `cuaderno-1`, cerrados |
| 3 | `red1-2+cuaderno-2` | 1 × 93 | 0,45 | bolsa definitiva | `red1-2` y `cuaderno-2`, cerrados |
| 3 | `red1-3+control-1` | 1 × 93 | 0,45 | bolsa definitiva | `red1-3` y el control (un equipo con la tasa de cuatro), cerrados |
| 4 | `examen-1` | 1 × 85 | 0,40 | ninguno | `respuestas/1-…`: base con votos de 2 y curva hasta 16, breve, otras; aprender; cuaderno y sus otras |
| 4 | `examen-2` | 1 × 63 | 0,40 | ninguno | `respuestas/2-…`: base con votos de 2, breve, otras; aprender; cuaderno y sus otras |
| 4 | `examen-3` | 1 × 51 | 0,40 | ninguno | `respuestas/3-…`: base con votos de 2, breve; aprender |
| 4 | `grande-1` | 1 × 40 | 0,45 | ninguno | `respuestas/1-metodo-grande` |
| 5 | `red4-1+red4-2+red4-3+cambios+mentiroso+sin-defensas` | 1 × 213 y 3 × 210 | 0,55 la primera, 0,35 las demás | bolsa definitiva | las seis carreras, cerradas, cada una con `hechos.json` |
| 5 | `red2-1+red2-2` | 93 y 90 | 0,45 y 0,35 | bolsa definitiva | las dos carreras, cerradas |
| 5 | `sola-1`, `sola-2`, `sola-3` | 3 × 150 | 0,50 | bolsa definitiva | cada una, su carrera de dos horas, cerrada |
| 6 | `examen-4` | 1 × 107 | 0,40 | ninguno | `respuestas/4-…`: base con votos de 3, breve; red1, red2, red4, sola, control, cambios, mentiroso, sin-defensas; y las públicas con base y red4 |
| 6 | `examen-5` | 1 × 83 | 0,40 | ninguno | `respuestas/5-…`: base con votos de 3, breve; red1, red2, red4, sola; y las públicas con red4 |
| 6 | `examen-6` | 1 × 78 | 0,40 | ninguno | `respuestas/6-…`: base con votos de 3, breve; red1, red4, sola; y las públicas con red4 |

En total son 23 máquinas y 41 horas como mucho; unas 36 si se borran al recoger. Con todas al tope de la tabla salen unos 18 dólares, más el
tráfico. Si hay que gastar menos, se quita por este orden, que es el de las reglas: `red2-1+red2-2` (3 horas), `sin-defensas` (1,3) y
`mentiroso` (2,3). Sin ellos no se responde a la regla 15 ni al orden 1, 2, 4 de la regla 9.

La numeración: `red1-R`, `red4-R` y `sola-R` son la repetición R, y las tres empiezan del mismo añadido y practican los ejercicios en el mismo
orden. La prueba pequeña usa los exámenes 1, 2 y 3; la comparación, los 4, 5 y 6. Los tres `red1` valen para las dos cosas.

## Lo que no puede caerse a mitad

`a1` de la fase 5 y las tres `sola`: si se pierden, se pierde la carrera. Mejor a demanda que interrumpibles. Si se cae una de las otras, la
carrera sigue: se alquila otra con la misma orden y se une.

## Qué mirar en cada una

- **`primera`**: `escribir_128.fichas_por_segundo`. Con menos de 1.500 se para y se arregla (regla 17). También `aprender.elegido` (fichas por
  segundo), `como_el_motor_oficial.vale` y `maquina.arranque`, los segundos que ha tardado cada fase.
- **Una carrera**: una línea por paso, con ejercicios, equipos, aciertos y *k*. Al acabar, `CERRADA NOMBRE`. Si pone `APARTADO`, `NO CUADRA` o `FUERA`
  sin que nadie mienta a propósito, hay que mirarlo antes de seguir.
- **El final de todas**: `LISTO: resultados en http://IP:PUERTO` y, encima, las líneas `RESUMEN i/n …`. Con el registro guardado,
  `python -m enjambre.resumen leer registro.txt` saca lo importante aunque no se pueda recoger nada más. Los añadidos no caben ahí: sin recogerlos
  se pierden al borrar la máquina.

## Después de cada fase

- **1**: las respuestas de calibrar son las dos mitades juntas, `cat a/base/examen-calibrar/respuestas.jsonl b/base/examen-calibrar/respuestas.jsonl`. Con
  ellas, `abierto.calibrar revisar` y `elegir`, `abierto.campana` y la bolsa definitiva.
- **2**: `lr.json` trae `elegido`. Es la `--tasa` de todo lo que sigue.
- **3**: se recogen con `--redes`, se publican los `.tgz` y se cierra la fase. Los exámenes 1, 2 y 3 se fabrican después. La `k` media de `red1-1`
  (`k` en su diario) afina el control con `--k`; sin ella se usa el doble de tasa.
- **4 y 6**: las carpetas `respuestas/` de todas las máquinas, juntas, son las que lee `abierto.decidir`.
- **5**: `cambios/hechos.json` y `mentiroso/hechos.json` traen ya `entrar_salir` y `mentiroso` como los pide `abierto.decidir`; la marca de
  `sin-defensas` está en `mentiroso.marca` del suyo.
