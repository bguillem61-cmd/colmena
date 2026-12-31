# ¿Está resuelto? No se puede decidir

## Las preguntas y sus respuestas

| Regla | Pregunta | Respuesta | Por qué |
|---|---|---|---|
| 8 | La red de 4 supera claramente al modelo de partida | **sí** | mejora +28,8 puntos (de +26,4 a +31,1); hace falta que el extremo bajo llegue a 3 |
| 8 bis | También mejora en tipos nunca practicados | **no se puede decidir** | mejora +15,3 puntos (de +5,0 a +25,7) contando 13 grupos; hacen falta 25 |
| 9 | Con más equipos hay más mejora | **sí** | 4 equipos sacan a 1 +5,0 puntos (de +3,2 a +6,8); probabilidad de suerte, 0,1 %. Medias de 1, 2 y 4: +23,7, +24,9, +28,8 |
| 10 | La red de 4 se acerca a la máquina sola | **sí** | la sola mejora +31,9 puntos (de +29,6 a +34,2); la red mejora +28,8, el 90 % de lo que mejora la sola |
| 12 | No pierde en español y conocimiento | **sí** | cambia -0,7 puntos (de -1,8 a +0,5) en 2291 preguntas y 3 repeticiones; el límite es -2 |
| 13 | Vale más que votar o que pedir brevedad | **sí** | al voto de 3 le saca +22,6 puntos (de +20,2 a +24,9); al de la frase breve, +65,0 puntos (de +62,6 a +67,3) |
| 14 | Sigue al entrar un equipo y apagarse otro | **no se puede decidir** | parada más larga: sin medir; el nuevo aporta en: sin medir; trozos perdidos: sin medir; mismo sha256 en todos: sin medir; lo pagado es lo aceptado: sin medir |
| 15 | Aguanta a uno que miente | **no se puede decidir** | cobrado por trabajo falso: sin medir; trozos falsos hasta echarlo: sin medir; honrados acusados: sin medir; respuestas con la marca: sin medir. Sin defensas: marca en ? de ?. Ahí tampoco se nota el daño, así que la prueba no demuestra nada |
| 17 y 18 | La tarjeta va bastante rápida | **sí** | escribe 2660 fichas por segundo; vale |

Los márgenes son del 95 %. En las reglas 9 y 12 se mira un solo lado, y su margen se escribe al 90 %.

## Prueba pequeña

| Método | Veces | Mejora | Sobre el voto de 2 | ¿Se descarta? |
|---|---|---|---|---|
| aprender | 3 | +21,5 puntos (de +18,0 a +24,9) | +23,2 | no |
| cuaderno | 2 | +4,5 puntos (de +0,3 a +8,8) | +6,4 | no |

Elegido: **aprender**. Saca +16,9 puntos (de +11,5 a +22,4) a cuaderno. Esta nota no es un resultado: se mide otra vez con preguntas nuevas.

## Todas las notas

Tipos practicados, con preguntas nuevas. Aciertos de cada 100.

| Versión | Nota en cada repetición | Mejora | Nota estricta | Cortadas (%) | Fichas por respuesta |
|---|---|---|---|---|---|
| modelo de partida | 57,9 · 55,7 · 57,4 · 55,6 · 56,4 · 54,3 |  | 2,4 | 12,2 | 496 |
| modelo de partida con frase breve | 20,4 · 19,3 · 19,2 · 19,0 · 19,5 · 19,1 | -36,2 puntos (de -38,5 a -33,9) | 19,4 | 1,7 | 25 |
| red de 1 | 80,6 · 80,3 · 76,7 | +23,7 puntos (de +21,4 a +26,1) | 0,1 | 4,1 | 508 |
| red de 2 | 79,1 · 82,5 | +24,9 puntos (de +22,3 a +27,6) | 0,0 | 4,1 | 524 |
| red de 4 | 83,5 · 85,7 · 83,4 | +28,8 puntos (de +26,4 a +31,1) | 0,0 | 3,2 | 520 |
| máquina sola | 87,4 · 88,4 · 86,1 | +31,9 puntos (de +29,6 a +34,2) | 0,3 | 2,3 | 505 |
| aprender | 80,8 · 78,3 · 76,4 |  | 0,0 | 4,8 | 507 |
| cuaderno | 61,8 · 60,9 |  | 4,0 | 12,3 | 489 |

Repetir un entrenamiento mueve la nota unos 1,1 puntos, contando también la suerte de las preguntas (5 grados de libertad).

## Votar sin entrenar

El coste es lo que se escribe por pregunta, sumando todas las respuestas.

| Rival | Examen | Votos | Preguntas | Nota votando | Con una respuesta | Fichas por pregunta |
|---|---|---|---|---|---|---|
| modelo de partida | 1 | 2 | 1960 | 54,8 | 57,9 | 1057 |
| modelo de partida | 2 | 2 | 1960 | 55,2 | 55,7 | 1064 |
| modelo de partida | 3 | 2 | 1960 | 56,0 | 57,4 | 1052 |
| modelo de partida | 4 | 2 | 1960 | 55,0 | 55,6 | 1053 |
| modelo de partida | 4 | 3 | 1960 | 61,4 | 55,6 | 1581 |
| modelo de partida | 5 | 2 | 1960 | 55,0 | 56,4 | 1058 |
| modelo de partida | 5 | 3 | 1960 | 61,5 | 56,4 | 1590 |
| modelo de partida | 6 | 2 | 1960 | 54,8 | 54,3 | 1058 |
| modelo de partida | 6 | 3 | 1960 | 61,9 | 54,3 | 1589 |

Ninguno de estos votos llega a la mejora de la red de 4. El que más sube, +7,7 puntos.

## Preguntas públicas, por separado

| Prueba | Modelo de partida | Red de 4 |
|---|---|---|
| belebele_es | 88,0 | 87,4 |
| ifeval_es | 81,5 | 78,6 |
| mgsm_es | 86,0 | 86,7 |
| mmmlu_es | 70,2 | 70,9 |

## Lo que hay que decir siempre

- Todas las máquinas son alquiladas por nosotros: están en sitios distintos, pero no son de personas distintas.
- La red de 4 aprende con otra tasa que la de 1. Por eso hay un control, 1 equipo con la tasa de 4: se hace una vez, se publica y no
  decide nada.
- Las preguntas públicas ya podían estar en los datos con los que se creó el modelo. Solo sirven para ver si algo empeora.
- Los portátiles aportan trabajo aceptado y pagado, que se cuenta. Su efecto en la nota no se puede ver en esta prueba.

## Para repetirlo

- Examen 1: ronda 35276348 de drand, sha256 `ea6f229bfe6a23f0440e8700a9602d6946d2f1194c35cf52dc4309859649f649`
- Examen 2: ronda 35276348 de drand, sha256 `e9881182d00f20b7d458c770540441f86f2c8256f1be0c8d699187d45744e780`
- Examen 3: ronda 35276348 de drand, sha256 `b10032ec28166ae38b10c9410f19d91bc30697f9850f1285640bc7985ffd6828`
- Examen 4: ronda 35282213 de drand, sha256 `4534843fb02f45d84b53fe6b910e2699e8066094640b6c77c71fd4a8e3919a43`
- Examen 5: ronda 35282213 de drand, sha256 `34c15ed25f0bfcaac77e0aceeeb3b81dac04edea3a1a2c876a2d9684e859baad`
- Examen 6: ronda 35282213 de drand, sha256 `85f4d24abe6d8f7e0618f0a67250555b278ae3d946d5d0b4d82026990b7dcadd`
- REGLAS.md: `d71705f8d3def4e7ecc17513a012c5cda989d65e7cf0c81118d6ed05ce284afc`
- reglas.json: `f7c99c538c6267a685f1b07dd081810b58c1fd597bc7665a1ab74fab02ef05f3`
- decidir.py: `1bea5bb560b6d55b89ccc7edb3418287c29502aa8765c8831ab05b1ba2def52e`
