# Premios de la carrera red4-2

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| a1 | 1.731.050 | 0 de 17 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| a2 | 1.129.424 | 2 de 16 (18 % de las fichas) | 1.129.424 | 12,30 | sin medir | cuenta todo |
| a3 | 1.007.009 | 0 de 15 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| a4 | 1.117.823 | 0 de 15 (0 % de las fichas) | 0 | 0,00 | sin medir | **sin ningún repaso bueno** no se cobra nada |
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| **Total** | 4.985.306 | | 1.129.424 | 12,30 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 14,47. El trabajo es el 0,017 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 25 % de lo que toca.

**No se ha dicho cuánto mejoró el modelo:** se supone que nada. Con otras: 0 puntos, 14,47 monedas; 5 puntos, 36,19 monedas; 10 puntos, 57,91 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0xe3d186fdc8bf2a261e6ea250240ad36ac274685bf5f351368c9977bd90195023`.

- Bien: los dos calculadores escriben lo mismo (0xe3d186fdc8bf2a261e6ea250240ad36ac274685bf5f351368c9977bd90195023).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (12,30 para quien trabajó, 1,44 para la empresa y 0,72 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (4 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (12307825641025641013 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: partirse en 10 cuentas no da más (a2 gana 12,30; con el mismo trabajo en 10 cuentas, entre todas, 3,33).
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 8 saldos leídos antes y después son iguales).
