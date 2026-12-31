# Tercer añadido a las reglas: la versión que usará la gente

Escrito y publicado antes de sortear estas preguntas y antes de conocer la nota del examen principal.

El modelo se enseñó en su versión de 8 bits, en tarjetas de 96 GB. La gente lo usará en la de 4 bits (`Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf`), que ocupa 22 GB. Lo aprendido es lo
mismo, pasado al formato de llama.cpp sin cambiar ningún valor. Aquí se mira si la mejora se conserva.

- **Preguntas:** 600 nuevas de las 8 tareas practicadas, sorteadas con una ronda de drand posterior a lo congelado. Las mismas para las dos versiones.
- **Quién contesta:** la de 4 bits tal cual y la de 4 bits con lo aprendido, en la misma máquina, con llama.cpp y sin azar (temperatura 0). Tope de 2.048 fichas.
- **Regla, emparejada, con margen del 95 %:** «se conserva» si el extremo bajo de la mejora pasa de cero. «No se conserva» si el extremo alto no llega a la mitad de la mejora del examen
  principal. En otro caso, «no se puede saber». Con 600 preguntas, el margen será de unos 4 puntos.
- **Se publica siempre junto:** aciertos, respuestas cortadas y largo, y cuánto tarda en contestar.
- Si no se conserva, ese añadido no será el modelo oficial de nadie.

La carrera «solo» (segundo añadido) se paró a mitad el 30-12-2026 a las 21:58 UTC, para ahorrar tiempo y dinero y sin haber mirado ninguna nota. No habrá respuesta a esa pregunta.
