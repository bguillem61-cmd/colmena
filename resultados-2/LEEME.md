# Resultados del 30 y 31 de diciembre de 2026

**¿Mejora un modelo abierto grande cuando le enseñan entre varios equipos, cada uno en un país? Sí.** Las reglas se publicaron antes de entrenar
([REGLAS-2.md](../grande/REGLAS-2.md) y sus tres añadidos), y las preguntas se sortearon con azar público (drand) después de fijar lo que se iba a examinar. Todo está aquí para que cualquiera lo repita.

## Lo que ha salido

| Pregunta | Respuesta | Con qué margen |
|---|---|---|
| ¿Mejora Qwen3.6-35B-A3B cuando le enseñan cuatro equipos durante 45 minutos? | **Sí: de 48,7 a 88,2 aciertos de cada 100** en ejercicios nuevos de lo que practicó | +39,5 puntos, de +36,8 a +42,1 (1.500 preguntas) |
| ¿Bastaba con pedirle que razonara paso a paso? | No: así llega a 58,1 | El enseñado saca +30,1, de +27,5 a +32,7 |
| ¿Mejora en ejercicios que nunca practicó? | En 12 tareas parecidas, sí, menos: de 41,5 a 51,5 | +10,0, de +6,4 a +13,6 (600 preguntas). Tarea a tarea, el margen llega a tocar el cero |
| ¿Empeora en lo demás? | **Un poco, y es de verdad:** de 87,8 a 86,9 en preguntas públicas de conocimiento y español. El límite que nos pusimos era perder 2 | −0,9, de −1,8 a −0,1 (2.291 preguntas) |
| ¿Y en 90 tipos de ejercicio en español que nunca practicó? | Sin cambio claro | −1,1, de −4,4 a +2,2 (360 preguntas) |
| ¿Se conserva en la versión de 4 bits, la que cabe en un ordenador de casa? | **Sí: de 52,2 a 87,5** | +35,3, de +30,9 a +39,7 (600 preguntas) |
| ¿Se puede cambiar de modelo sin perder lo aprendido? | **Sí:** otro modelo (Qwen4) estudió 20 minutos el cuaderno de soluciones que dejaron los cuatro equipos y pasó de 59,2 a 89,5 | +30,3, de +26,2 a +34,5 (600 preguntas) |
| ¿Enseñan más cuatro equipos que uno? | **Sí, medido solo con un modelo pequeño** (4.700 millones), tres carreras de cada: con 1, 2 y 4 equipos, +23,7, +24,9 y +28,8 | Cuatro sacan a uno +5,0, de +3,2 a +6,8 |
| ¿Se comprueba el trabajo de los demás? | **Sí.** Los 14 aportes que rehízo otro equipo salieron bien, y a quien mintió a propósito se le echó con dos repasos que no cuadraban | Parecido de los honrados, de 0,95 a 1,00; el del mentiroso, −0,46 |
| ¿Se puede premiar? | **En simulación, sí:** los contratos definitivos, en una cadena de mentira, pagaron a cada uno lo suyo, y al mentiroso, cero | Dos programas distintos dan la misma cuenta |

## Lo que hay que saber antes de creérselo

- **Con el modelo grande hay una sola carrera.** Otra podría salir algo mejor o peor. La que iba a hacer un equipo solo se paró a medias para ahorrar, sin mirar ninguna nota: con el grande no sabemos cuánto añade cada equipo.
- **Mejora en lo que practica:** cuentas, tablas y textos que un programa puede corregir. No es más listo en todo, y en conocimiento general baja un poco. Contesta más largo: 997 fichas de media en vez de 584.
- **Las máquinas de esa noche las alquilamos nosotros.** Estaban en cuatro países, pero no eran de cuatro personas.
- **No se cumplió una de las cosas que nos habíamos pedido:** que otra máquina, al rehacer un aporte, se pareciera un 0,99. Se parece de 0,95 a 1,00. El límite se bajó a 0,7 antes de la carrera, porque uno inventado da cerca de cero o menos.
- Las preguntas públicas podían estar en los datos con los que se creó el modelo. Solo sirven para ver si algo empeora.
- Ninguna respuesta de otra IA se ha usado para entrenar: solo ejercicios que fabrica y corrige un programa (Reasoning Gym, licencia Apache-2.0), y lo que escribió el propio modelo.

## Qué hay en esta carpeta

- `examen-grande/`: preguntas con su solución, todas las respuestas, el informe, el veredicto y la nota de cada pregunta según un segundo programa hecho aparte (`otra-cuenta.json`).
- `examen-qwen4/` y `examen-gente/`: lo mismo con Qwen4 y con la versión de 4 bits. En la segunda se usó el mismo programa que con Qwen4, y por eso sus versiones se llaman `qwen4-antes` (sin lo aprendido) y `qwen4-despues` (con ello).
- `comparacion-pequena/`: los seis exámenes del modelo pequeño, con las respuestas de 1, 2 y 4 equipos.
- `carrera-cuatro.tar.xz` y `carrera-trampas.tar.xz`: el registro de las dos carreras del modelo grande, paso a paso, y las respuestas con las que aprendió. `cuaderno.tar.xz`: las soluciones con las que estudió Qwen4.
- `carrera-*.premios.*`: las cuentas de los premios. Las monedas son de mentira.

De las 2.291 preguntas públicas no están los textos, porque las escribieron otros: está si cada versión acertó o no, en el orden del examen. Lo aprendido está en la rama `redes`, en `grande/red-grande-1/`, y para el programa, en `grande/red-grande-1.gguf` de esta rama.

## Cómo repetir la cuenta

Con el código de la carpeta `mejora/` del repositorio (`mejora/abierto/LEEME.md`): se descomprime `examen-grande/respuestas.tar.xz`, se corrige con `abierto.decidir_grande` y tiene que salir el mismo `veredicto-grande.json`.
