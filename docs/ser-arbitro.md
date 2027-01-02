# Comprobar el trabajo de otros con tu ordenador

*La red todavía no está abierta. Esto dice cómo funcionará.*

*Las órdenes son las de la carpeta descargada en Linux. Con el paquete `.deb` se escribe `colmena` en lugar de `./red` ([y en otros sistemas](../README.md#cómo-se-escribe-una-orden)).*

Se trata de repetir trabajos ya hechos, para ver si sale lo mismo. Hace falta un ordenador que pueda con la IA de la red: con la grande, 32 GB de memoria o una
tarjeta gráfica de 24 GB. Con tarjeta va mucho más deprisa. No hace falta abrir puertos ni tener una dirección fija.

## Lo normal: ayuda con tu ordenador

En la red de verdad nadie está puesto a dedo para esto. Los ordenadores que ayudan se repasan unos a otros, por sorteo. El programa lo hace solo, con la ventana
abierta o con `./red nodo`, y repasar bien también da monedas. En un servidor, `sudo ./red servicio poner nodo` lo deja encendido. Entran en el sorteo los que ya tienen trabajo pagado; al nacer la red, los de quienes entraron en el
[sorteo de los nueve puestos](nacer-sin-dueno.md).

## Si ocupas uno de los nueve puestos

Los puestos también pueden comprobar trabajos: los que alguien pone en duda y, si nadie más repasa, los demás. Solo cuenta lo que digan igual seis puestos, así que
hacen falta seis con un ordenador que pueda con la IA.

- Si tu servidor puede con ella, arráncalo con `--arbitro`: `./red servidor --cartera CARPETA --arbitro`.
- Si es pequeño, hazlo desde otro ordenador con la misma cartera: `./red arbitro --cartera CARPETA`.

Lo que se enseña a la IA lo comprueba otro programa, que no necesita tarjeta: vuelve a poner todas las notas de las respuestas. Cada servidor con
puestos lo hace solo. Además abre carreras cuando le toca y copia las de los demás ([qué es una carrera](poner-una-mesa.md)). Para eso hacen falta 4 GB de
memoria, 20 GB libres y que se pueda entrar en él por el puerto de la mesa (`--puerto-mesa`). Si no quieres, arráncalo con `--sin-carreras`.

## En una red de prueba, si te han pedido que seas árbitro

Una red de prueba puede llevar una lista de árbitros. En la de verdad esa lista nace vacía. Mientras hable alguno de ellos, los puestos esperan; si llevan un día
callados, empiezan los puestos.

1. Descarga el programa y ejecuta esta orden:

   ```bash
   ./red arbitro
   ```

   La primera vez crea su clave y te enseña su dirección pública. Envía solo esa dirección. La clave se queda en tu ordenador.
2. Tu dirección tiene que estar en la lista de árbitros que lleva el programa (`arbitros`, en `red.json`). Cuando salga la
   versión que la trae, ejecuta otra vez `./red arbitro` y déjalo en marcha. En un servidor con Linux, para que siga al cerrar la ventana, haz el paso 1 con
   `sudo ./red arbitro --datos /var/lib/red` y este con `sudo ./red servicio poner arbitro`.

Si lo apagas a mitad de un trabajo, al volver sigue por donde iba. Los árbitros se reparten los trabajos. Si uno lleva un día sin
mirar los suyos, los hacen los demás.

## Qué ves y qué no

- Ves lo que ya puede ver cualquiera: los trabajos firmados, los ejercicios y la dirección de la cartera de quien los hizo.
- No ves preguntas de personas ni sus respuestas, ni desde dónde se conecta nadie.
- Lo que firmas es público y lleva la dirección de tu cartera o la de tu árbitro. Los puestos lo borran 30 días después de cerrar la semana, pero cualquiera puede
  haberse quedado una copia.
- Como puesto o como árbitro, comprobar no da monedas.

## Guardar las cuentas

Esto lo puede hacer cualquiera, sin permiso, sin cartera y sin la IA:

```bash
./red cuentas
```

Guarda en tu ordenador las cuentas de todas las semanas, desde que se publican, y comprueba cada una con la cadena. Si los nueve puestos las
perdieran, se las devuelve. Basta con que las conserve una persona. Los ordenadores que ayudan a la red ya lo hacen solos.
