# Adenda a las reglas

30 de diciembre de 2026, 09:22 UTC. A esta hora no se ha alquilado ninguna máquina ni se ha visto ningún resultado de la prueba pequeña ni de la
comparación. Los programas solo se han probado en un procesador, con un modelo minúsculo; con el de verdad, ocho respuestas de cuatro
fichas para ver que todo encaja.

`REGLAS.md` no se toca. Todo lo que no se dice aquí sigue como está allí.

| Fichero | sha256 |
|---|---|
| `REGLAS.md` | `d71705f8d3def4e7ecc17513a012c5cda989d65e7cf0c81118d6ed05ce284afc` |
| `congelado.json` | `e50795232fdf2fe8ca6743332d8d7e3605af69a0b29017220ec96e4efc3e9aab` |
| Bolsa provisional | `04f56e8ac87d1e2fd61eb8aff304b82986cfc2fc1daef18715bc86548eadd0b3` |
| Lista provisional de tipos | `a229164fbcbd4114c240ee0bf04a072c3ad19a2f1437ddc16569191ca116ff60` |

## 1. La tasa se ajusta con la bolsa provisional

La regla 1 pide publicar la lista de tipos antes de entrenar. La tasa de aprendizaje se elegirá mientras se calibra, con una bolsa que todavía
lleva los 49 tipos que se pueden practicar. Sirve solo para escoger entre 2e-5, 5e-5 y 1e-4, con 15 minutos cada una. Gana la que más acierta
en 800 ejercicios apartados de esa misma bolsa; si una menor queda a menos de un error típico, se coge la menor. Esos tres añadidos se tiran:
no se examinan ni cuentan como repetición. Todo lo que se compara se entrena después, con la lista y la bolsa definitivas ya publicadas.

Por qué: hacerlo después retrasa todo unos 25 minutos, y hoy el tiempo es limitado.

## 2. La comparación se hace con «aprender»

La regla 7 elige un ganador en la prueba pequeña. Las redes de 1, 2 y 4 equipos y la máquina sola se harán con `aprender`, gane quien gane, y
sus tres entrenamientos valdrán como red de 1 equipo en todos los casos. Si gana otro método, se dirá en primer lugar.

Por qué: es el único de los tres que se reparte entre equipos, y las dos partes se entrenan a la vez porque una detrás de otra no caben en un día.

## 3. El mentiroso va al final y no se examina

Las dos pruebas de la regla 15 se hacen cuando las demás redes ya están examinadas, si queda tiempo. Para entonces las preguntas ya existen, así
que el daño se mira solo por la marca, no por la nota. Si no se hacen, la regla 15 queda en «no se puede decidir».
