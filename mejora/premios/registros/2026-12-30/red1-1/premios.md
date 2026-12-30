# Premios de la carrera red1-1

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| s1 | 1.621.817 | 0 de 18 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| **Total** | 1.621.817 | | 0 | 0,00 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 0,00. El trabajo es el 0 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 25 % de lo que toca.

**No se ha dicho cuánto mejoró el modelo:** se supone que nada. Con otras: 0 puntos, 0,00 monedas; 5 puntos, 0,00 monedas; 10 puntos, 0,00 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0x29f28d8ca7c18538c1d881469a66d039c340dcd2d2794b5d58832d4060286685`.

- Bien: los dos calculadores escriben lo mismo (0x29f28d8ca7c18538c1d881469a66d039c340dcd2d2794b5d58832d4060286685).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (0,00 para quien trabajó, 0,00 para la empresa y 0,00 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (2 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (17 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 5 saldos leídos antes y después son iguales).
