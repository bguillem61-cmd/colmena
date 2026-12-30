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

## Decidido a las 13:20, antes de ver ninguna nota

- **La versión que se ofrecerá para probar será `red4-1`**, la primera red de cuatro equipos, salga mejor o peor que las otras. Elegir la de más nota
  después de mirar el examen haría que pareciera mejor de lo que es.
- **Se examinará además con el programa que instala la gente**, que usa el modelo reducido a 4 bits: el de partida y `red4-1`, con el examen 4 y, si da
  tiempo, con el 5 y el 6. Mide si la mejora llega de verdad a un ordenador normal. No entra en las decisiones de la comparación.

## Decidido a las 14:03, antes de ver ninguna nota: el examen final se hará otro día

A esa hora están cerradas las once redes de la comparación y `cambios`. No existen todavía las preguntas 4, 5 y 6, ni ninguna respuesta de la comparación. El examen final se hará
otro día y en otras máquinas, porque el proyecto sigue desde otra sesión. No es por ningún resultado, y las reglas no cambian.

- Se congelarán estas mismas huellas, y las preguntas saldrán de una ronda del sorteo público al menos diez minutos posterior.
- Cada examen irá entero en una máquina, con la misma tarjeta y el mismo programa (`enjambre-7`) que la prueba pequeña.
- Quien lo haga podrá conocer ya las notas de la prueba pequeña. No cambia nada: las redes están cerradas.
- `cambios` duró 22 minutos y cumplió las cinco condiciones de la regla 14: 1,71 minutos como mucho sin avanzar, 1,49 minutos hasta que aportó el equipo nuevo, un trozo perdido, la
  misma huella en todos y los pagos cuadrados.

| Red | sha256 de su `metodo.json` |
|---|---|
| `red1-1` | `dcc8b6b1f469c4dc8808be58f4d676080053a6d97c46f89696f454a44e459551` |
| `red1-2` | `6377fbe9c657e76956d57aa4092799c10a5a4b7e6bcf896a7663b9e1cf32d15c` |
| `red1-3` | `61784a0fc304e794af0cbae0a7003e6d9fda5d15721dd3cd2121612c4679a363` |
| `red2-1` | `44767067d74339a10ec8bc885247e37f6574809a4fd366c0a75de622e297abfe` |
| `red2-2` | `600371d57daa58b0d8a0013b117c19059be3bf1eb76212fa00b2fd864326b5df` |
| `red4-1` | `0f5b29022251e8a88bc6354fed837935a394a8206a4791ee128cc686b1cd8853` |
| `red4-2` | `1b5eb16e5c5723935c9d865919797fc40f28f8bc82949e1f7813658e98c52b54` |
| `red4-3` | `fbd3fb7c98a1f243a24e1da38384c8e0ebf0371df89fe697010707a07a514736` |
| `sola-1` | `d1b7a946b5d3acf8bdb550c0e6f12830b0754502292d7d7d128abf53bc4214ac` |
| `sola-2` | `68b7ef3b884b13f61b0f00d553b44a5d1a074668f3a0c87dd353edb8cef1d3f3` |
| `sola-3` | `cb7bd7514836f4687464533af45b6e7c99293eab42fe0bb1b496e7137a24313b` |
| `cambios` | `8cc05f7c4da8324dcc7d64ec1d3368a05e814ddb8e1f01a1172987c4e6a79b2c` |

## Decidido el 30 de diciembre a las 17:30 (hora de España), antes de ver ninguna nota

- **La prueba pequeña se corrige ahora** y el examen final se hará en las horas siguientes, con las mismas huellas y las mismas reglas.
- **No habrá cuarta repetición.** Las reglas la permitían si sobraban 3,5 dólares. Lo que sobre queda de reserva para máquinas que fallen.
- **Lo único que se ha visto** de las respuestas de la prueba pequeña, al calcular tiempos, es cuántas se cortaron en cada tanda. Ninguna nota.
- **Se abre otra prueba, aparte,** con un modelo unas ocho veces mayor. Tendrá sus propias reglas, publicadas antes de entrenar, y no cambia nada de esta.
