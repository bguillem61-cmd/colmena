# Premios de la carrera cuatro

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| a1 | 1.736.292 | 3 de 15 (14 % de las fichas) | 1.736.292 | 75,68 | sin medir | cuenta todo |
| a2 | 1.981.751 | 4 de 16 (28 % de las fichas) | 1.981.751 | 86,38 | sin medir | cuenta todo |
| a3 | 1.849.980 | 4 de 15 (24 % de las fichas) | 1.849.980 | 80,64 | sin medir | cuenta todo |
| a4 | 1.815.620 | 3 de 16 (17 % de las fichas) | 1.815.620 | 79,14 | sin medir | cuenta todo |
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| **Total** | 7.383.643 | | 7.383.643 | 321,85 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 378,64. El trabajo es el 0,113 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 100 % de lo que toca.

Mejora segura (extremo bajo del margen): 36,8 puntos. Con otras: 0 puntos, 94,66 monedas; 5 puntos, 236,65 monedas; 10 puntos, 378,64 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0xac265a54a619cd4d76eacc80561978d655e04654dba6082c8a665cb3afbaf4bf`.

- Bien: los dos calculadores escriben lo mismo (0xac265a54a619cd4d76eacc80561978d655e04654dba6082c8a665cb3afbaf4bf).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (321,85 para quien trabajó, 37,86 para la empresa y 18,93 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (1 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (321851105128205128189 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: partirse en 10 cuentas no da más (a2 gana 86,38; con el mismo trabajo en 10 cuentas, entre todas, 31,20).
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 8 saldos leídos antes y después son iguales).
