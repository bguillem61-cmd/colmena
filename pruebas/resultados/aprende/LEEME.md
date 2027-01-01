# ¿Aprende la IA con los ejercicios con los que se abrirá la red?

Carrera de 95 minutos la noche del 31 de diciembre de 2026: cinco RTX 3090 alquiladas y llevadas por nosotros (Ucrania, Corea del Sur, Croacia, Argentina y Emiratos Árabes Unidos), 64 pasos, 876 ejercicios y 7,8 millones de trozos de palabra.
Partía de `red-grande-1` y practicaba `mejora/datos/grande/elegidas-red.json`.

- `congelado.json`: la huella de lo aprendido antes y después, apuntada **antes** de que saliera el número público (ronda 35313899 de drand) que decidió las preguntas.
- `respuestas.jsonl.xz`: lo que contestaron las dos a las 2.460 preguntas. `antes` y `despues` llevan el texto, cuántas fichas y cómo acabó.
- `nota.json`: aciertos y margen, en total y por tarea.

| Qué se preguntó | Preguntas | Antes | Después | Diferencia y margen |
|---|---|---|---|---|
| Lo que practica | 1.500 | 64,6 | 72,0 | +7,4 (de 5,0 a 9,8) |
| 12 tareas que no practica nadie | 600 | 50,8 | 51,0 | +0,2 (de −3,2 a 3,5) |
| En español, que tampoco practica nadie | 360 | 63,6 | 63,1 | −0,6 (de −3,4 a 2,3) |

La regla estaba escrita antes: aprende si el extremo bajo de la primera fila pasa de cero. De los siete tipos de ejercicio, casi todo lo gana uno, leer una tabla en espiral (59 a 94); los otros seis juntos suben 2,8 (de 0,4 a 5,2).

Para repetir la cuenta hace falta el Python de `pruebas/largas/gimnasio.txt`, desde la carpeta `mejora`: `examen_grande.examen(bytes.fromhex(azar), tareas, {"P": 1500, "R": 600, "E": 360, "N": 0}, 3)` vuelve a fabricar las preguntas, y
`decidir_grande.bien(pregunta, texto, final)` dice si cada respuesta vale.
