# Premios de la carrera red2-1

**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera.

| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |
|---|--:|--:|--:|--:|--:|---|
| a1 | 1.776.189 | 2 de 17 (12 % de las fichas) | 1.776.189 | 19,35 | sin medir | cuenta todo |
| a2 | 1.055.641 | 2 de 14 (9 % de las fichas) | 1.000.310 | 10,90 | sin medir | faltan repasos: solo cuenta el 94 % de su trabajo |
| ausente | 0 | 0 de 0 | 0 | 0,00 | sin medir | no aportó nada |
| **Total** | 2.831.830 | | 2.776.499 | 30,25 |  | |

## Cuántas monedas

Esta semana se podían crear 333.333,33 y se han creado 35,59. El trabajo es el 0,042 % de la meta, que son 6.500.000.000 fichas, y por la mejora se crea el 25 % de lo que toca.

**No se ha dicho cuánto mejoró el modelo:** se supone que nada. Con otras: 0 puntos, 35,59 monedas; 5 puntos, 88,99 monedas; 10 puntos, 142,38 monedas.

## Los dos repartos

El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).

## Comprobado en la cadena de mentira

Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `0x76be449ca96a7ffd89a0849f2fafcc7e3e438238aaa6acdf537a5ba0a71e8436`.

- Bien: los dos calculadores escriben lo mismo (0x76be449ca96a7ffd89a0849f2fafcc7e3e438238aaa6acdf537a5ba0a71e8436).
- Bien: son los contratos definitivos (el sha256 del Liquidador compilado es 5a8561bef8996972…).
- Bien: el contrato reparte 17, 2 y 1 de cada 20 (30,25 para quien trabajó, 3,55 para la empresa y 1,77 para el Fondo).
- Bien: pedir una millonésima de billonésima de moneda de más no cuela.
- Bien: quien no cobra no puede cobrar con la prueba de otro (1 cuentas lo intentan).
- Bien: lo suyo, sin cambiar nada, sí lo acepta.
- Bien: cada cuenta tiene justo lo que dicen las cuentas.
- Bien: la suma es exacta y en la Caja no queda nada (30256719871794871794 wei).
- Bien: cobrar otra vez no da nada (la Caja se salta a quien ya cobró).
- Bien: partirse en 10 cuentas no da más (a1 gana 19,35; con el mismo trabajo en 10 cuentas, entre todas, 3,77).
- Bien: quien no aportó nada cobra cero (ausente).
- Bien: al cambiar de modelo nadie pierde ni gana una moneda (los 6 saldos leídos antes y después son iguales).
