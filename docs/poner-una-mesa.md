# Poner una mesa

*La red todavía no está abierta. Esto dice cómo funcionará. Hoy ya puedes ver si tu ordenador vale: `./red ensena --probar`.*

Una mesa lleva un entrenamiento de la IA: reparte los ejercicios, junta lo que aprende cada equipo y lo guarda todo. No necesita tarjeta gráfica y
no hay que pedirnos permiso.

En cada entrenamiento, o **carrera**, manda una mesa y las demás la siguen: copian cada paso, lo rehacen y miran que salga lo mismo. Si la que
manda se apaga o hace trampas, los equipos votan a otra, que puede ser la tuya, y siguen. Por eso hacen falta varias y de gente distinta. Si solo
hubiera una y se apagara, la carrera se pararía.

## Qué hace falta

- Un ordenador con Linux y procesador Intel o AMD de 64 bits, con 4 GB de memoria y siempre encendido.
- Que se pueda entrar en él desde internet, por un puerto que elijas.
- Sitio en el disco: 20 GB libres para empezar, y mejor 100 o más. Con 80 GB aguanta una semana con quince equipos; con 190, cincuenta
  ([de dónde salen](limites.md)). Si quedan menos de 30, va borrando lo más viejo, y si quedan menos de 10, se cierra sola y lo dice.
  Cuando empieza otra carrera, de la que acabó borra lo que ocupa y guarda los registros y lo aprendido.
- Una buena línea de subida: las demás mesas copian de la que manda.

Mejor un servidor que tu casa, porque su dirección de internet la verá cualquiera.

Para saber si el tuyo vale: `./red ensena --probar`. Baja 120 MB y mira que funcione.

## Cómo se pone

Primero a mano, para ver que funciona:

```bash
./red mesa --url http://1.2.3.4:8080
```

Y después, puesta para que siga al cerrar la ventana y vuelva sola si se reinicia el ordenador:

```bash
sudo ./red servicio poner mesa --url http://1.2.3.4:8080
sudo ./red servicio ver                 # si sigue, y qué le pasa
sudo ./red servicio quitar mesa         # la apaga y la quita. Lo que ha guardado se queda en /var/lib/red
```

Puesta así, la mesa es otra: lo suyo está en `/var/lib/red`, también su cartera. Si la cartera es nueva, apunta en papel sus 12 palabras: `sudo ./red cartera exportar --datos /var/lib/red`.

*Las órdenes son las de la carpeta descargada en Linux. Con el paquete `.deb` se escribe `colmena` en lugar de `./red` ([y en otros sistemas](../README.md#cómo-se-escribe-una-orden)).*

Cambia esa dirección por la que lleva a tu ordenador desde fuera. El programa te enseña un aviso y, si lo aceptas, busca una carrera en marcha. La
copia desde el principio, comprueba cada paso y la sigue. También se anuncia sola en las puertas de la red, y ahí la encuentran los equipos.

- Si no encuentra ninguna carrera, vuelve a mirar cada minuto. También puedes decirle de quién copiar: `--de http://OTRA-MESA:8080`.
- Si aquí escucha en otro puerto que el de la dirección, dilo: `--puerto 8080`.
- En unos minutos te dice si las demás mesas han podido entrar en la tuya. Si no pueden, abre ese puerto en el cortafuegos y en el router. Mientras
  tanto copia la carrera, pero nadie cuenta con ella si se apaga la que manda.
- Si el disco se llena, no firma ningún paso: lo dice, y vuelve sola cuando haces sitio.
- A mano se cierra con Ctrl+C. Al volver a abrirla sigue por donde iba.
- Firma con tu cartera. Si no tienes, la crea: apunta en papel sus 12 palabras con `./red cartera exportar`.
- Lo que guarda está en `mesas`, dentro de la carpeta de datos. `./red ensena --borrar` no lo toca.

## Qué se gana

Llevar una mesa no da monedas por sí sola. Lo que da monedas es el trabajo comprobado, como [enseñar](ensenar.md).

## Qué ves y qué se ve

- Ves la dirección de internet de los equipos y de las mesas que hablan contigo. Si la guardas, la ley te hace responsable de ella.
- Tu dirección de internet y la de tu cartera quedan a la vista de cualquiera.
- No pasa por tu mesa ninguna pregunta de ninguna persona: solo ejercicios que fabrica un programa.

## Abrir una carrera nueva

Casi nunca hace falta. Los servidores que llevan alguno de los nueve puestos procuran que siempre haya una. Cada semana un sorteo público los pone en orden:
la abre el que va antes, y los demás la copian. Cada carrera acaba con su semana, y entonces sale la siguiente. Si hay varias, tu mesa copia la del puesto que
va antes, que es la que se paga.

También puede abrirla cualquiera:

```bash
./red mesa --abrir --url http://1.2.3.4:8080
```

El programa pone lo demás: el modelo, lo que ya ha aprendido la red, 24.000 ejercicios nuevos fabricados con un azar público que nadie conocía antes,
y los mismos ajustes que usan los puestos. Para cambiar algo, escríbelo detrás de `--`: `./red mesa --abrir --url … -- --minutos 60`. Si con
lo que cambias la red no pagaría por enseñar en ella, no la abre y te lo dice; si la quieres igual, añade `--sin-premio`. Las demás opciones
están en [mejora/enjambre/LEEME.md](../mejora/enjambre/LEEME.md).

Hay un límite, puesto a propósito: si la semana no tiene una nota aprobada, por enseñar solo se paga en una carrera que haya abierto uno de los nueve
puestos. Si no, alguien podría inventarse una y cobrarla con cuentas suyas. Si tienes un puesto, ábrela con la cartera de ese puesto: `--datos CARPETA`.

Para llevar la de una IA que alguien ha [propuesto](otra-ia.md), añade `--aspirante NOMBRE`. Esa la abre quien quiera.

## En un servidor con puestos

No hay que hacer nada: `./red servidor` lleva la mesa él solo si tiene algún puesto, 4 GB de memoria y 20 GB libres. Si no puede, lo dice y lo demás
sigue igual: guarda los registros con los que se paga, y sus turnos para abrir carreras pasan a los puestos que sí pueden.

- Tiene que poder entrarse por el puerto 8080. Si es otro: `--puerto-mesa 8090`. Si desde fuera se llega por otra dirección: `--url-mesa http://IP:PUERTO`.
- Para que no lleve ninguna carrera: `--sin-carreras`.
- De las carreras que acaban guarda los registros y lo aprendido, y borra lo que ocupa. Quedan las cinco últimas. Si deja una a medias por otra de un puesto que va antes, la guarda entera un día, por si tiene que volver a ella.

## Lo que todavía no hay

- Una mesa que empieza tarde tiene que bajarse todo lo anterior.
- Hoy no hay ninguna mesa de otra gente.
- Una mesa sola no basta si se apagan todas las puertas que trae el programa: quien llegue de nuevas no la encontraría. Pon también [una puerta](montar-una-puerta.md) y apúntala en la cadena.
