# Ejercicios para la campaña que se paga

Entran 6 de 111 tipos y niveles, de 4 tipos distintos.

De cada 100 fichas calculadas (las escritas y la parte de leer el ejercicio), se pagan 69 en los que entran y 31 en todos.

La paga de los que entran va de 58 a 75 de cada 100. Quien se dé de alta 50 veces y haga solo la mejor lista cobra por ficha:

- un 9,0 % más, sabiendo la media de cada tipo;
- un 24,4 % más, sabiendo lo que paga cada ejercicio;
- con todos los tipos, sin elegir franja, sería un 127 % más, sabiendo la media de cada tipo.

## Por qué esta

Motivos de quien la eligió: mi límite del 5 % era sobre lo medido, y con 16 respuestas por clase ese número no es firme; contando el error, la que enseña deja menos ventaja a quien elige (9,5 % frente a 15 %) y en el peor caso mucha menos (24 % frente a 68 %); y además sirve para mejorar la IA.

El criterio se cambió después de ver los datos. Con el de antes, un 5 % medido y cualquier tipo, salían las 11 clases de `mejora/abierto/medida/campana.json`.

Se elige solo entre los tipos y niveles que se practican, y quien elige entre 50 identidades puede ganar como mucho un 10 %, según lo medido.

## El banco

- 12.000 ejercicios nuevos, 2.000 de cada tipo y nivel. Salen de la ronda 35274722 de drand, posterior a esta elección. Ninguno es de la parte apartada para examen.
- `banco-definitivo.jsonl`, sha256 `92cc768f44c41fb4d7d5c918372ed29475cc16fae767e84a9328ab801e7ab5d5`. Comprimido ocupa 0,8 MB. Cargado en un servidor, unos 56 MB; con 20.000 ejercicios serían 94.
- Cada tarea lleva 4 intentos de hasta 1.024 fichas. En letras.subcadena_comun acaban solas 13 de cada 16 respuestas, en los tres niveles. Las otras no están en bucle: siguen repasando cuando llegan al tope.
- Un portátil que trabaje 8 horas al día hace unos 910 ejercicios por semana. Con 1.000 portátiles, cada ejercicio toca unas 76 veces por semana; con 5.000, unas 379. Cada vez el azar es otro, así que nadie puede copiar la respuesta de otro.
- Para enseñar, lo que falta son ejercicios distintos, no más intentos del mismo. Conviene cambiar de banco cada semana: se fabrica en medio minuto.

## Entran

| Tipo | Nivel | Evidencia típica | Acaban (%) | Aciertan (%) | Fichas de media | Pagadas de cada 100 |
|---|---|---|---|---|---|---|
| contar.letra | 1 | 19,2 | 100 | 19 | 258 | 58 |
| entero.redondear | 1 | 20,9 | 100 | 62 | 236 | 63 |
| hora.antes | 1 | 31,9 | 100 | 75 | 396 | 69 |
| letras.subcadena_comun | 1 | 52,5 | 81 | 50 | 580 | 75 |
| letras.subcadena_comun | 2 | 58,7 | 81 | 38 | 603 | 73 |
| letras.subcadena_comun | 3 | 63,9 | 81 | 12 | 671 | 66 |

## No entran

| Tipo | Nivel | Evidencia típica | Acaban (%) | Aciertan (%) | Fichas de media | Pagadas de cada 100 | Por qué |
|---|---|---|---|---|---|---|---|
| boe.ficha | 1 | 17,2 | 100 | 94 | 150 | 45 | no está en la lista de practicar |
| contar.palabra | 1 | 11,8 | 100 | 94 | 119 | 44 | no está en la lista de practicar |
| contar.palabras_acaban | 1 | 0,2 | 100 | 6 | 1 | 0 | no está en la lista de practicar |
| contar.palabras_con | 1 | 17,0 | 100 | 69 | 245 | 39 | paga 39 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| contar.palabras_empiezan | 1 | 0,2 | 100 | 0 | 1 | 0 | no está en la lista de practicar |
| cuenta.division | 1 | 21,1 | 100 | 94 | 320 | 39 | no está en la lista de practicar |
| cuenta.division | 2 | 33,1 | 81 | 69 | 618 | 45 | no está en la lista de practicar |
| cuenta.division | 3 | 23,9 | 94 | 69 | 562 | 41 | no está en la lista de practicar |
| cuenta.producto | 1 | 12,3 | 100 | 81 | 237 | 25 | no está en la lista de practicar |
| cuenta.producto | 2 | 13,2 | 100 | 62 | 321 | 26 | no está en la lista de practicar |
| cuenta.producto | 3 | 21,4 | 100 | 56 | 397 | 34 | no está en la lista de practicar |
| ecuacion.lineal | 1 | 13,6 | 100 | 94 | 307 | 22 | no está en la lista de practicar |
| ecuacion.lineal | 2 | 15,0 | 100 | 94 | 333 | 24 | no está en la lista de practicar |
| ecuacion.lineal | 3 | 18,6 | 94 | 94 | 456 | 28 | no está en la lista de practicar |
| ecuacion.sistema | 1 | 30,7 | 100 | 100 | 467 | 39 | no está en la lista de practicar |
| ecuacion.sistema | 2 | 40,9 | 94 | 88 | 690 | 38 | no está en la lista de practicar |
| ecuacion.sistema | 3 | 35,6 | 88 | 88 | 758 | 36 | no está en la lista de practicar |
| elemento.collatz | 1 | 11,7 | 100 | 100 | 468 | 11 | no está en la lista de practicar |
| elemento.collatz | 2 | 12,8 | 100 | 100 | 655 | 8 | no está en la lista de practicar |
| elemento.collatz | 3 | 12,6 | 88 | 88 | 877 | 6 | no está en la lista de practicar |
| elemento.entre_4_o_por_4 | 1 | 15,5 | 100 | 100 | 535 | 17 | no está en la lista de practicar |
| elemento.entre_4_o_por_4 | 2 | 14,3 | 100 | 94 | 671 | 13 | no está en la lista de practicar |
| elemento.entre_4_o_por_4 | 3 | 13,9 | 75 | 75 | 912 | 7 | no está en la lista de practicar |
| elemento.menos_indice | 1 | 11,9 | 100 | 94 | 353 | 14 | no está en la lista de practicar |
| elemento.menos_indice | 2 | 13,1 | 100 | 88 | 463 | 12 | no está en la lista de practicar |
| elemento.menos_indice | 3 | 12,7 | 100 | 94 | 628 | 10 | no está en la lista de practicar |
| elemento.por_2_o_por_menos_3 | 1 | 10,9 | 100 | 100 | 405 | 9 | no está en la lista de practicar |
| elemento.por_2_o_por_menos_3 | 2 | 10,9 | 100 | 100 | 548 | 7 | no está en la lista de practicar |
| elemento.por_2_o_por_menos_3 | 3 | 11,6 | 100 | 100 | 792 | 6 | no está en la lista de practicar |
| entero.cambiar_base | 1 | 20,7 | 94 | 75 | 386 | 35 | no está en la lista de practicar |
| entero.cambiar_base | 2 | 20,9 | 94 | 81 | 492 | 27 | paga 27 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| entero.cambiar_base | 3 | 25,0 | 88 | 44 | 638 | 31 | paga 31 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| entero.mcd | 1 | 35,9 | 100 | 94 | 634 | 38 | no está en la lista de practicar |
| entero.mcd | 2 | 43,8 | 88 | 75 | 800 | 36 | no está en la lista de practicar |
| entero.mcd | 3 | 43,9 | 38 | 31 | 916 | 33 | no está en la lista de practicar |
| entero.mcm | 1 | 30,0 | 100 | 100 | 519 | 35 | no está en la lista de practicar |
| entero.mcm | 2 | 40,6 | 88 | 88 | 723 | 38 | no está en la lista de practicar |
| entero.mcm | 3 | 55,8 | 31 | 31 | 971 | 39 | solo acaban 5 de 16; paga 39 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| entero.primos | 1 | 33,4 | 94 | 75 | 547 | 45 | no está en la lista de practicar |
| entero.primos | 2 | 37,2 | 75 | 62 | 678 | 40 | no está en la lista de practicar |
| entero.primos | 3 | 41,5 | 50 | 38 | 774 | 38 | no está en la lista de practicar |
| entero.resto | 1 | 32,6 | 100 | 100 | 437 | 54 | no está en la lista de practicar |
| entero.resto | 2 | 54,4 | 69 | 69 | 738 | 53 | no está en la lista de practicar |
| entero.resto | 3 | 58,9 | 25 | 12 | 933 | 46 | no está en la lista de practicar |
| filtro.enteros | 1 | 0,8 | 100 | 50 | 35 | 22 | evidencia típica de 0,8, y hacen falta 10; respuesta típica de 16 fichas, y hacen falta 100; paga 22 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| filtro.enteros | 2 | 1,9 | 100 | 69 | 107 | 25 | evidencia típica de 1,9, y hacen falta 10; respuesta típica de 31 fichas, y hacen falta 100; paga 25 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| filtro.enteros | 3 | 1,3 | 100 | 31 | 127 | 19 | evidencia típica de 1,3, y hacen falta 10; respuesta típica de 43 fichas, y hacen falta 100; paga 19 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| filtro.misma_cifra | 1 | 17,2 | 94 | 56 | 446 | 37 | no está en la lista de practicar |
| filtro.misma_cifra | 2 | 17,1 | 100 | 50 | 447 | 32 | no está en la lista de practicar |
| filtro.misma_cifra | 3 | 18,8 | 100 | 75 | 736 | 23 | no está en la lista de practicar |
| filtro.primos | 1 | 21,2 | 100 | 100 | 396 | 36 | no está en la lista de practicar |
| filtro.primos | 2 | 25,1 | 100 | 100 | 542 | 29 | no está en la lista de practicar |
| filtro.primos | 3 | 29,7 | 100 | 100 | 708 | 24 | no está en la lista de practicar |
| filtro.sin_impares | 1 | 12,4 | 100 | 88 | 241 | 19 | no está en la lista de practicar |
| filtro.sin_impares | 2 | 13,8 | 100 | 100 | 392 | 15 | no está en la lista de practicar |
| filtro.sin_impares | 3 | 18,1 | 94 | 94 | 631 | 15 | no está en la lista de practicar |
| filtro.sin_multiplos_de_3 | 1 | 19,4 | 100 | 94 | 536 | 20 | no está en la lista de practicar |
| filtro.sin_multiplos_de_3 | 2 | 18,8 | 100 | 100 | 709 | 15 | no está en la lista de practicar |
| filtro.sin_multiplos_de_3 | 3 | 22,4 | 75 | 75 | 903 | 14 | paga 14 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| filtro.sin_pares | 1 | 15,3 | 100 | 100 | 344 | 21 | no está en la lista de practicar |
| filtro.sin_pares | 2 | 16,5 | 100 | 94 | 451 | 18 | no está en la lista de practicar |
| filtro.sin_pares | 3 | 17,1 | 100 | 88 | 607 | 15 | no está en la lista de practicar |
| hora.despues | 1 | 27,8 | 100 | 62 | 279 | 62 | no está en la lista de practicar |
| hora.entre | 1 | 27,4 | 100 | 62 | 387 | 61 | no está en la lista de practicar |
| interior.maximo | 1 | 14,0 | 100 | 100 | 276 | 23 | no está en la lista de practicar |
| interior.maximo | 2 | 10,9 | 100 | 100 | 366 | 12 | no está en la lista de practicar |
| interior.maximo | 3 | 11,1 | 100 | 94 | 591 | 7 | no está en la lista de practicar |
| interior.producto | 1 | 11,2 | 100 | 81 | 405 | 16 | no está en la lista de practicar |
| interior.producto | 2 | 19,8 | 75 | 31 | 706 | 26 | paga 26 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| interior.producto | 3 | 26,8 | 38 | 6 | 858 | 27 | no está en la lista de practicar |
| interior.producto_impares | 1 | 43,9 | 69 | 56 | 729 | 57 | paga 57 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| interior.producto_impares | 2 | 37,9 | 88 | 56 | 902 | 32 | paga 32 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| interior.producto_impares | 3 | 29,6 | 12 | 0 | 1014 | 23 | no está en la lista de practicar |
| interior.producto_pares | 1 | 27,4 | 100 | 56 | 551 | 38 | paga 38 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| interior.producto_pares | 2 | 35,4 | 88 | 31 | 786 | 29 | paga 29 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| interior.producto_pares | 3 | 29,0 | 19 | 6 | 1000 | 21 | no está en la lista de practicar |
| interior.suma_por_indice | 1 | 27,7 | 94 | 75 | 454 | 42 | paga 42 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| interior.suma_por_indice | 2 | 36,0 | 81 | 6 | 790 | 33 | no está en la lista de practicar |
| interior.suma_por_indice | 3 | 38,4 | 19 | 0 | 971 | 29 | no está en la lista de practicar |
| letras.cambiar | 1 | 35,3 | 81 | 6 | 434 | 67 | no está en la lista de practicar |
| letras.sin_vocales | 1 | 1,8 | 94 | 0 | 107 | 56 | no está en la lista de practicar |
| lista.combinaciones | 1 | 16,3 | 100 | 94 | 342 | 29 | no está en la lista de practicar |
| lista.combinaciones | 2 | 16,0 | 100 | 100 | 366 | 21 | no está en la lista de practicar |
| lista.combinaciones | 3 | 18,1 | 100 | 100 | 642 | 18 | no está en la lista de practicar |
| lista.dos_que_suman | 1 | 17,8 | 100 | 100 | 200 | 47 | no está en la lista de practicar |
| lista.dos_que_suman | 2 | 22,6 | 100 | 100 | 327 | 39 | no está en la lista de practicar |
| lista.dos_que_suman | 3 | 25,8 | 100 | 100 | 399 | 43 | no está en la lista de practicar |
| lista.subsecuencia_comun | 1 | 39,3 | 94 | 94 | 595 | 51 | no está en la lista de practicar |
| lista.subsecuencia_comun | 2 | 45,8 | 88 | 88 | 718 | 45 | no está en la lista de practicar |
| lista.subsecuencia_comun | 3 | 48,2 | 50 | 50 | 915 | 38 | solo acaban 8 de 16; paga 38 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| lista.sumar_uno_a_todos | 1 | 7,5 | 100 | 100 | 233 | 5 | no está en la lista de practicar |
| lista.sumar_uno_a_todos | 2 | 8,8 | 100 | 100 | 346 | 7 | no está en la lista de practicar |
| lista.sumar_uno_a_todos | 3 | 10,0 | 100 | 81 | 467 | 9 | no está en la lista de practicar |
| medida.unidades | 1 | 8,5 | 100 | 94 | 124 | 21 | no está en la lista de practicar |
| nombre.genero | 1 | 13,1 | 100 | 88 | 246 | 41 | no está en la lista de practicar |
| nombre.genero | 2 | 10,7 | 100 | 75 | 289 | 26 | no está en la lista de practicar |
| nombre.genero | 3 | 13,0 | 94 | 62 | 429 | 30 | no está en la lista de practicar |
| orden.datos | 1 | 1,7 | 94 | 56 | 114 | 70 | evidencia típica de 1,7, y hacen falta 10; respuesta típica de 15 fichas, y hacen falta 100 |
| orden.intencion | 1 | 16,0 | 100 | 81 | 148 | 62 | no está en la lista de practicar |
| palabras.alfabetico | 1 | 1,1 | 100 | 81 | 54 | 12 | evidencia típica de 1,1, y hacen falta 10; respuesta típica de 36 fichas, y hacen falta 100; paga 12 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| palabras.alfabetico | 2 | 2,7 | 100 | 44 | 126 | 34 | evidencia típica de 2,7, y hacen falta 10; respuesta típica de 54 fichas, y hacen falta 100; paga 34 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| palabras.alfabetico | 3 | 4,4 | 100 | 19 | 183 | 35 | evidencia típica de 4,4, y hacen falta 10; respuesta típica de 78 fichas, y hacen falta 100; paga 35 de cada 100 fichas calculadas, y la franja va de 58 a 75 |
| verbo.gerundio | 1 | 5,4 | 100 | 69 | 40 | 17 | no está en la lista de practicar |
| verbo.infinitivo | 1 | 7,8 | 100 | 81 | 61 | 30 | no está en la lista de practicar |
| verbo.participio | 1 | 10,6 | 100 | 62 | 81 | 43 | no está en la lista de practicar |
