# Rehacer tú las cuentas

No hace falta permiso ni tener monedas.

1. Descarga el programa.
2. Ejecuta esta orden con el número de la época:

   ```bash
   red comprobar --epoca 12
   ```

El programa baja de un puesto todos los trabajos firmados de esa época, comprueba cada firma, repite el sorteo con el
azar público y rehace el reparto. Al final lo compara con lo publicado en la cadena.

Se puede hacer hasta 30 días después de que se cierre cada época. Luego los puestos borran los trabajos y guardan el resumen.

Hay un segundo calculador escrito aparte, en Python y sin dependencias, en `pruebas/contable2.py`. Sirve para descubrir
fallos del primero. Los dos deben dar el mismo resultado letra por letra.
