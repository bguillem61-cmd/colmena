# Premios de la carrera red4-3

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| a1 | 1.837.039 | 3 de 18 (16 % de las fichas) | 1.837.039 | 20,01 | sin medir | cuenta todo |
| a2 | 902.249 | 1 de 15 (5 % de las fichas) | 471.360 | 5,13 | sin medir | faltan repasos: solo cuenta el 52 % de su trabajo |
| a3 | 778.093 | 1 de 12 (3 % de las fichas) | 284.020 | 3,09 | sin medir | faltan repasos: solo cuenta el 36 % de su trabajo |
| a4 | 1.023.579 | 0 de 12 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| **Total** | 4.540.960 | | 2.592.419 | 28,25 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 33,23. El trabajo es el 0,039 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 25 % de lo que toca.

**No se ha dicho cuánto mejoró el modelo:** se supone que nada. Con otras: 0 puntos, 33,23 monedas; 5 puntos, 83,09 monedas; 10 puntos, 132,94 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0x65c2fce5c74a4939574e990287f87e9214780aac4c0449c319ce870a79a10242`.

- Bien: los dos calculadores escriben lo mismo (0x65c2fce5c74a4939574e990287f87e9214780aac4c0449c319ce870a79a10242).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (28,25 para quien trabajó, 3,32 para la empresa y 1,66 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (2 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (28250719871794871794 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: partirse en 10 cuentas no da más (a1 gana 20,01; con el mismo trabajo en 10 cuentas, entre todas, 5,84).
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 8 saldos leídos antes y después son iguales).
