# Premios de la carrera cambios

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| a1 | 1.342.347 | 1 de 20 (4 % de las fichas) | 605.820 | 6,60 | sin medir | faltan repasos: solo cuenta el 45 % de su trabajo |
| a2 | 506.684 | 1 de 6 (13 % de las fichas) | 506.684 | 5,52 | sin medir | cuenta todo |
| a3 | 775.765 | 0 de 11 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| a4 | 389.525 | 0 de 6 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| **Total** | 3.014.321 | | 1.112.504 | 12,12 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 14,26. El trabajo es el 0,017 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 25 % de lo que toca.

**No se ha dicho cuánto mejoró el modelo:** se supone que nada. Con otras: 0 puntos, 14,26 monedas; 5 puntos, 35,65 monedas; 10 puntos, 57,05 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0x62676ba9a4c902628cf78b8a447659f90c3d2770762079f7eff88334a06a4181`.

- Bien: los dos calculadores escriben lo mismo (0x62676ba9a4c902628cf78b8a447659f90c3d2770762079f7eff88334a06a4181).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (12,12 para quien trabajó, 1,42 para la empresa y 0,71 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (3 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (12123441025641025631 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: partirse en 10 cuentas no da más (a1 gana 6,60; con el mismo trabajo en 10 cuentas, entre todas, 1,32).
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 8 saldos leídos antes y después son iguales).
