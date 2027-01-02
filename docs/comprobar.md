# Rehacer tú las cuentas

No hace falta permiso ni tener monedas.

1. Descarga el programa.
2. Ejecuta esta orden con el número de la época:

   ```bash
   ./red comprobar --epoca 12
   ```

El programa baja de un puesto todos los trabajos firmados de esa época, comprueba cada firma, repite el sorteo con el
azar público y rehace el reparto. Al final lo compara con lo publicado en la cadena.

Si esa época se pagó por enseñar a la IA, baja también los registros de esa carrera, comprueba su cadena de pasos y vuelve a
poner todas las notas. Para eso necesita un ordenador con Linux y procesador Intel o AMD de 64 bits, y la primera vez baja
120 MB más. Si no puede comprobar esa parte, lo dice y no la da por buena.

Si alguien cobró por enseñar a una IA [propuesta](otra-ia.md), baja también su nota y sus registros, y mira las cuentas de hasta 40 semanas antes: de ahí sale cuánto tocaba.

En una red de prueba puede decir «COINCIDE CON OTRA LISTA DE ÁRBITROS». Las cuentas salen de los trabajos firmados, pero tu programa y los puestos no tienen la misma lista de
quién puede comprobar trabajos. La lista va en cada versión: actualiza el programa y repite. Si con la última sigue saliendo, no lo des por bueno hasta
saber por qué cambió. En la red de verdad esa lista nace vacía.

Si dice «NO SE PUEDE COMPROBAR», es que nadie enseña las cuentas de otra época, y hacen falta para rehacer esta. No quiere decir que esta esté mal, ni que esté bien. Prueba con más puertas: `--puerta`.

Se puede hacer hasta 30 días después de que se cierre cada época. Luego los puestos borran los trabajos y guardan el resumen.

Hace falta que conteste algún puesto. Si los nueve callan, hay que esperar a que otra gente los ocupe: unos 65 días, como poco.

Hay un segundo calculador escrito aparte, en Python, en `pruebas/contable2.py`. Sirve para descubrir fallos del primero. Los dos deben dar el mismo resultado letra por letra.
Para las semanas en las que se enseñó a la IA vuelve a poner las notas de los ejercicios, y para eso necesita la biblioteca que los fabrica: `pip install reasoning-gym==0.1.25`.
Lo demás no pide instalar nada.
