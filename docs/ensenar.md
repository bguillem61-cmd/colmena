# Enseñar a la IA, o llevar una mesa

Puede hacerlo cualquiera, sin pedirnos permiso. Muchos ordenadores enseñan juntos a la misma IA: cada uno practica con
ejercicios públicos, aprende de lo que sale bien y entrega solo eso. Una **mesa** junta lo de todos.

## Enseñar

Hace falta Linux de 64 bits, una tarjeta de NVIDIA con el controlador 580 o más nuevo y una de estas dos cosas:

- una tarjeta de 24 GB y 32 GB de memoria;
- una tarjeta de 12 GB y 60 GB de memoria. Va más despacio.

Y 45 GB libres en el disco. No hace falta tener Python ni saber nada de programar. En la página del programa, «Mi ordenador»,
pulsa **Enseñar**. Sin ventana:

```bash
red ensena --puede     # dice si este ordenador puede y, si no, qué le falta
red ensena             # enseña hasta que pulses Ctrl+C
red ensena --borrar    # borra lo que se bajó
```

Si instalaste el paquete `.deb`, la orden no se llama `red`: se llama como el programa, en minúsculas.

La primera vez baja unos 27 GB: Python, los programas que aprenden, el motor para la tarjeta y la IA. Todo va a la carpeta de
datos del programa, con su huella comprobada, y si se corta sigue por donde iba. No toca nada más del ordenador.

- **La tarjeta no se comparte.** Mientras enseña, este ordenador no ayuda de otra forma y su IA no contesta. Con «Pausar» la
  tarjeta queda libre al momento.
- **Al parar entrega lo que tiene.** Puede tardar minuto y medio. Si se va la luz, se pierde como mucho lo que estuviera a medias.
- **Lo que aparece en la pantalla es lo que consta** en el registro público del entrenamiento, no lo que tu ordenador cree haber hecho.
- `--descanso 30` deja la tarjeta parada 30 segundos entre vuelta y vuelta: menos ruido y menos calor.

## Lo que se ve

- Lo que entregas es público para siempre, con la dirección de tu cartera: los ejercicios, las respuestas que ha escrito tu tarjeta y
  cuándo. Nunca hay preguntas de personas.
- Las mesas ven tu dirección de internet.
- Tu clave no sale del programa. El Python que aprende le pide firmas de una en una, y solo se firman mensajes de enseñar: desde ahí no se
  puede mover una moneda.
- Unsloth, el programa que aprende, y las piezas de NVIDIA se bajan de sus sitios oficiales y tienen sus propias licencias. Unsloth lleva
  partes con licencia AGPL. No van dentro de nuestros paquetes.

## Que cuente

Otros ordenadores repasan una parte de lo que entregas: lo rehacen y miran que cuadre. Lo primero que hace una cartera nueva
no pesa hasta que alguien lo ha repasado. Si un repaso no cuadra, un tercero decide; si te da la contra, tu ordenador queda fuera de ese
entrenamiento y lo suyo se deshace. Puede pasar por una tarjeta que falla: el programa te lo dice y para.

## Llevar una mesa

No hace falta tarjeta: un ordenador con Linux de 64 bits siempre encendido, disco y una dirección de internet en la que se
pueda entrar. Mejor un servidor que tu casa: la dirección queda a la vista.

```bash
red mesa --url http://TU-IP:8080
```

Busca un entrenamiento en marcha, lo copia desde el principio, **rehace cada paso** para comprobar que quien manda no hace trampas y se
anuncia en las puertas de la red. Si la mesa que manda se apaga, los equipos eligen a otra, que puede ser la tuya, y siguen.
Cada aporte ocupa unos 20 MB. Lo guardado está en `mesas`, dentro de la carpeta de datos.

- `--de http://IP:PUERTO`: copia de esa mesa, en vez de buscar una.
- `--puerto 8080`: en qué puerto escucha aquí, si no es el de la dirección.
- `red ensena --probar` baja 120 MB y mira que en ese ordenador funcione.
- **Abrir un entrenamiento nuevo:** `red mesa --abrir --url … -- ` y, detrás, las opciones de `python -m enjambre.mesa crear`
  (`mejora/enjambre/LEEME.md`). Quien ocupa un puesto puede firmarlo con su llave: `--puesto 4 --claves CARPETA`.

## Lo que todavía no hay

- En Windows y en Mac no se puede enseñar.
- Si eres la única persona que enseña, nadie puede repasar lo tuyo.
- Una mesa que empieza tarde tiene que bajarse todo lo anterior.
- Con una sola mesa, si se apaga se para todo. Hacen falta varias, de gente distinta.
