# Poner una mesa

Una mesa lleva un entrenamiento de la IA: reparte los ejercicios, junta lo que aprende cada equipo y lo guarda todo. No necesita tarjeta gráfica y
no hay que pedirnos permiso.

En cada entrenamiento, o **carrera**, manda una mesa y las demás la siguen: copian cada paso, lo rehacen y miran que salga lo mismo. Si la que
manda se apaga o hace trampas, los equipos votan a otra, que puede ser la tuya, y siguen. Por eso hacen falta varias y de gente distinta. Si solo
estuviera la nuestra y se apagara, la carrera se pararía.

## Qué hace falta

- Un ordenador con Linux y procesador Intel o AMD de 64 bits, que esté siempre encendido.
- Que se pueda entrar en él desde internet, por un puerto que elijas.
- Sitio en el disco. Cada entrega de un equipo ocupa unos 20 MB. En nuestra prueba, cuatro equipos llenaron 1,2 GB en 45 minutos.
- Una buena línea de subida: las demás mesas copian de la que manda.

Mejor un servidor que tu casa, porque su dirección de internet la verá cualquiera.

Para saber si el tuyo vale: `red ensena --probar`. Baja 120 MB y mira que funcione.

## Cómo se pone

```bash
red mesa --url http://1.2.3.4:8080
```

Cambia esa dirección por la que lleva a tu ordenador desde fuera. El programa te enseña un aviso y, si lo aceptas, busca una carrera en marcha. La
copia desde el principio, comprueba cada paso y la sigue. También se anuncia sola en las puertas de la red, y ahí la encuentran los equipos.

- Si no encuentra ninguna carrera, vuelve a mirar cada minuto. También puedes decirle de quién copiar: `--de http://OTRA-MESA:8080`.
- Si aquí escucha en otro puerto que el de la dirección, dilo: `--puerto 8080`.
- Para cerrarla, Ctrl+C. Al volver a abrirla sigue por donde iba.
- Firma con tu cartera. Si no tienes, la crea: apunta en papel sus 12 palabras con `red cartera exportar`.
- Lo que guarda está en `mesas`, dentro de la carpeta de datos. `red ensena --borrar` no lo toca.

Si lo instalaste con el paquete `.deb`, la orden se llama `colmena` y no `red`.

## Qué se gana

Llevar una mesa no da monedas por sí sola. Lo que da monedas es el trabajo comprobado, como [enseñar](ensenar.md).

## Qué ves y qué se ve

- Ves la dirección de internet de los equipos y de las mesas que hablan contigo. Si la guardas, la ley te hace responsable de ella.
- Tu dirección de internet y la de tu cartera quedan a la vista de cualquiera.
- No pasa por tu mesa ninguna pregunta de ninguna persona: solo ejercicios que fabrica un programa.

## Abrir una carrera nueva

También puede hacerlo cualquiera: `red mesa --abrir --url … --` y, detrás, las opciones de `mesa crear`, que cuenta
[mejora/enjambre/LEEME.md](../mejora/enjambre/LEEME.md). Hay un límite, puesto a propósito: si la semana no tiene una nota aprobada, por enseñar solo
se paga en una carrera que haya abierto uno de los nueve puestos. Si no, alguien podría inventarse una y cobrarla con cuentas suyas. Quien ocupa un
puesto la firma con su llave: `--puesto 4 --claves CARPETA`.

## Lo que todavía no hay

- Una mesa que empieza tarde tiene que bajarse todo lo anterior.
- Hoy no hay ninguna mesa de otra gente.
