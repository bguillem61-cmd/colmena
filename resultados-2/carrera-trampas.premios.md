# Premios de la carrera trampas

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| a1 | 625.215 | 2 de 8 (18 % de las fichas) | 625.215 | 6,81 | sin medir | cuenta todo |
| a2 | 408.252 | 2 de 5 (34 % de las fichas) | 408.252 | 4,44 | sin medir | cuenta todo |
| a3 | 211.120 | 1 de 4 (30 % de las fichas) | 211.120 | 2,30 | sin medir | cuenta todo |
| a4 | 0 | 0 de 2 | 0 | 0,00 | sin medir | expulsado: un repaso no cuadra (000000-a4-1798662493249002.sobre) |
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| **Total** | 1.244.587 | | 1.244.587 | 13,56 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 15,95. El trabajo es el 0,019 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 25 % de lo que toca.

Mejora segura (extremo bajo del margen): 0 puntos. Con otras: 0 puntos, 15,95 monedas; 5 puntos, 39,89 monedas; 10 puntos, 63,82 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0xc7f4adc1a75baf004d4f120254a41b21ab77b6698bc5c580b1921fc1b41a25b8`.

- Bien: los dos calculadores escriben lo mismo (0xc7f4adc1a75baf004d4f120254a41b21ab77b6698bc5c580b1921fc1b41a25b8).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (13,56 para quien trabajó, 1,59 para la empresa y 0,79 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (2 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (13562807051282051279 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: partirse en 10 cuentas no da más (a1 gana 6,81; con el mismo trabajo en 10 cuentas, entre todas, 1,28).
- Bien: a4, expulsado, cobra cero.
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 8 saldos leídos antes y después son iguales).

## Avisos

- 1 aportes guardados no entraron en el modelo (tarde o apartados): no cuentan.
