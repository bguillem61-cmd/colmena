# Lo que ha pasado durante la comparación, apuntado antes de ver ninguna nota

30 de diciembre de 2026. Hora UTC. Primera versión a las 12:29; corregida a las 12:31. A esa hora no existe todavía ninguna respuesta de examen, ni de la
prueba pequeña ni de la comparación.

| Hora | Qué ha pasado | Qué se ha decidido |
|---|---|---|
| 11:06 a 11:16 | La primera `a1` y la primera `a4` alquiladas no llegaron a arrancar | Se cambiaron antes de empezar `red4-1` |
| 11:24 | `s3` hacía 12 ejercicios por minuto, y `s1` y `s2`, 15 y 17. Llevaba cinco minutos | Se cambió por una máquina igual a las otras dos y empezó de cero, con el mismo azar |
| 11:17 a 11:48 | En `red4-1`, tres envíos de `a2` llegaron estropeados y uno de `a3`, tarde | No se cambia ninguna máquina. Es lo que puede pasar con internet normal |
| 12:20 | En `red4-2` se perdieron dos envíos por llegar tarde al final: uno de `a3` (14 ejercicios) y uno de `a4` (53) | Nada: cuentan como perdidos |
| 12:21 a 12:27 | Al empezar `red4-3`, la línea entre `a1` (California) y `a4` (Dinamarca) bajó a 0,7 MB por segundo. No se cortó: era nuestro programa el que cortaba cada envío a los dos minutos, y 122 MB necesitaban casi tres. `a4` lo intentó cinco minutos y se retiró | Se alquila otra `a4` a las 12:29, con el programa `enjambre-8`, que baja los cambios mientras la tarjeta trabaja y vuelve a mandar lo que llega mal. Entrará en `red4-3` a mitad |

**`red4-3` cuenta como salga**, con tres equipos una parte del tiempo y cuatro el resto. No se repite. La red tiene que aguantar que alguien se caiga, y repetirla solo por eso sería
elegir.

**Los programas:** `enjambre-6` en `a1`, `a2` y `a3`, y en la `a4` de Dinamarca; `enjambre-8` en la nueva `a4`; `enjambre-7` en las tres `s`, que son máquinas iguales. El 7 cambia solo
cómo viajan las redes y las preguntas.

## Cambios respecto a las reglas, decididos antes de empezar

- **`cambios`** (entrar y salir) dura 22 minutos en vez de 30, y sus vueltas son de un paso en vez de 1,6: hay un rato con solo dos equipos y la regla 14 no admite dos minutos sin
  trabajo. No se examina.
- **No se hacen**, porque no llega el dinero: el modelo mayor sin entrenar, el control de la tasa y las dos pruebas del mentiroso.
- **La tasa** salió por la regla escrita (1e-4: 611 aciertos de 800; 5e-5: 596; 2e-5: 557), pero el error típico entre las dos primeras es una estimación: las respuestas una a una de la
  segunda se perdieron al borrar su máquina antes de tiempo.

## Decidido a las 13:22, antes de ver ninguna nota

- **La versión que se ofrecerá para probar será `red4-1`**, la primera red de cuatro equipos, salga mejor o peor que las otras. Elegir la de más nota
  después de mirar el examen haría que pareciera mejor de lo que es.
- **Se examinará además con el programa que instala la gente**, que usa el modelo reducido a 4 bits: el de partida y `red4-1`, con el examen 4 y, si da
  tiempo, con el 5 y el 6. Mide si la mejora llega de verdad a un ordenador normal. No entra en las decisiones de la comparación.
