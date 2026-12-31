# ¿Mejora el modelo grande al enseñarle? Sí

| Regla | Pregunta | Respuesta | Por qué |
|---|---|---|---|
| 1 | ¿Mejora el modelo grande al enseñarle? | **sí** | cambia +39,5 puntos (de +36,8 a +42,1) en 1500 preguntas nuevas; hace falta que suba 5 o más y que el margen no toque el cero. |
| 2 | ¿Se queda igual en lo público de español y conocimiento? | **sí** | cambia -0,9 puntos (de -1,6 a -0,2) en 2291 preguntas; el límite es -2. |

En la regla 1 el margen es del 95 %. En la 2 se mira un solo lado, y su margen se escribe al 90 %.

Contra el de partida con la frase breve, el enseñado cambia +63,2 puntos (de +60,7 a +65,7). No decide por sí solo.

## Lo practicado, con preguntas nuevas

| Versión | Aciertos (%) | Cortadas (%) | Fichas por respuesta | Sin poner la respuesta en su sitio (%) | Contestadas |
|---|---|---|---|---|---|
| de partida | 48,7 | 3,4 | 584 | 0,2 | 1500 |
| de partida, con frase breve | 25,0 | 0,1 | 86 | 7,0 | 1500 |
| enseñado | 88,2 | 3,9 | 997 | 0,0 | 1500 |
| base-pasos | 58,1 | 4,9 | 816 | 0,0 | 1500 |
| base-pensando | 54,0 | 36,5 | 5552 | 0,0 | 200 |

Del de partida al enseñado: **+39,5 puntos (de +36,8 a +42,1)**, en 1500 preguntas. Solo acierta el de partida en 28; solo el enseñado, en 620. Contando cada una de las 8 tareas como una sola prueba: +39,5 puntos (de +26,1 a +52,9).

| Tarea | Cambio en puntos |
|---|---|
| complex_arithmetic | +43,1 |
| decimal_arithmetic | +55,1 |
| manipulate_matrix | +37,4 |
| palindrome_generation | +46,5 |
| polynomial_multiplication | +35,8 |
| pool_matrix | +57,4 |
| spiral_matrix | +34,6 |
| string_manipulation | +5,9 |

## Tareas reservadas, que nunca se practican

| Versión | Aciertos (%) | Cortadas (%) | Fichas por respuesta | Sin poner la respuesta en su sitio (%) | Contestadas |
|---|---|---|---|---|---|
| de partida | 41,5 | 43,0 | 1400 | 2,8 | 600 |
| enseñado | 51,5 | 44,8 | 1583 | 0,0 | 600 |

Del de partida al enseñado: **+10,0 puntos (de +6,4 a +13,6)**, en 600 preguntas. Solo acierta el de partida en 33; solo el enseñado, en 93. Contando cada una de las 12 tareas como una sola prueba: +10,0 puntos (de -0,1 a +20,1).

Se publica sin decidir nada.

| Tarea | Cambio en puntos |
|---|---|
| bf | +10,0 |
| calendar_arithmetic | +12,0 |
| course_schedule | -4,0 |
| dice | +6,0 |
| graph_color | +6,0 |
| group_anagrams | -8,0 |
| jugs | +54,0 |
| n_queens | +14,0 |
| quantum_lock | +16,0 |
| rectangle_count | +6,0 |
| self_reference | +12,0 |
| word_ladder | -4,0 |

## En español, tipos que nunca se practican

| Versión | Aciertos (%) | Cortadas (%) | Fichas por respuesta | Contestadas |
|---|---|---|---|---|
| de partida | 66,4 | 1,4 | 399 | 360 |
| enseñado | 65,3 | 1,1 | 383 | 360 |

Del de partida al enseñado: **-1,1 puntos (de -4,4 a +2,2)**, en 360 preguntas. Solo acierta el de partida en 20; solo el enseñado, en 16. Contando cada una de las 90 tareas como una sola prueba: -1,1 puntos (de -4,7 a +2,5).

Se publica sin decidir nada.

## Públicas de español y conocimiento

| Versión | Aciertos (%) | Cortadas (%) | Fichas por respuesta | Contestadas |
|---|---|---|---|---|
| de partida | 87,8 | 0,8 | 122 | 2291 |
| enseñado | 86,9 | 0,7 | 124 | 2291 |

Del de partida al enseñado: **-0,9 puntos (de -1,8 a -0,1)**, en 2291 preguntas. Solo acierta el de partida en 59; solo el enseñado, en 38. Contando cada una de las 4 tareas como una sola prueba: -0,8 puntos (de -3,4 a +1,9).

| Tarea | Cambio en puntos |
|---|---|
| belebele_es | -0,3 |
| ifeval_es | -3,1 |
| mgsm_es | +0,8 |
| mmmlu_es | -0,5 |

## Aparte: base-pasos → ensenado

- Lo practicado, con preguntas nuevas: +30,1 puntos (de +27,5 a +32,7), en 1500 preguntas.

## Para repetirlo

- Ronda 35287921 de drand; examen, sha256 `2f26210a30633496b103a433e751a4d8a9544e926a1ab93483e09adbad748319`; tareas, sha256 `6af52073818232105b5931e1d83d9c21aad9c4404e804ea7b0c7c4165dbe9b2a`
- reglas-grande.json: `66c71224c0231c4b0f5350fd87f64e4cd8a718ba7d501ab109f832a81b1c3148`
- decidir_grande.py: `a846ed578b9c6808607234dd7e6dccf6a87182f1c6b1330db73b93e1f2d9e5e0`
