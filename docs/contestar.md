# Contestar preguntas con tu ordenador

*La red todavía no está abierta. Esto dice cómo funcionará.*

Puede hacerlo cualquiera. No hay que pedirnos permiso, ni estar en ninguna lista, ni abrir puertos. Si el proyecto
desapareciera, seguirías contestando igual.

## Ponerlo en marcha

Hace falta un ordenador que esté encendido casi siempre y que pueda con la IA de la red. Con la grande:

- 32 GB de memoria, o una tarjeta gráfica de 24 GB;
- 24 GB libres en el disco. La IA ocupa 22,4 GB y se baja una vez.

Con la pequeña bastan 8 GB de memoria y 4 GB libres.

Sin tarjeta escribe unos 9 a 11 trozos de palabra por segundo; con una tarjeta de 12 GB, unos 28 (medido en máquinas alquiladas). Una respuesta de
200 trozos tarda unos 20 segundos o unos 7.

```bash
./red contesta --responsable "Taller de Ana" --contacto "hola@taller.example" --pais ES
```

Para que siga al cerrar la ventana y vuelva solo si se reinicia el ordenador, en Linux:

```bash
sudo ./red cartera crear --sin-contrasena --datos /var/lib/red      # antes, si quieres que lo que se gaste en tus respuestas llegue a una cartera tuya. Apunta sus 12 palabras
sudo ./red servicio poner contesta --responsable "Taller de Ana" --contacto "hola@taller.example" --pais ES
sudo ./red servicio ver                     # si sigue, y qué le pasa
sudo ./red servicio quitar contesta
```

**Elige una de las dos maneras desde el principio.** Cada una tiene su código: si cambias, durante un día sales dos veces, las dos con el aviso de que hay otro con tu nombre. Con el servicio, lo suyo está en `/var/lib/red`.

*Las órdenes son las de la carpeta descargada en Linux. Con el paquete `.deb` se escribe `colmena` en lugar de `./red` ([y en otros sistemas](../README.md#cómo-se-escribe-una-orden)).*

La primera vez crea sus claves y baja la IA. Después firma un anuncio que dice quién responde de él, y las puertas de la red
se lo copian unas a otras. En unos segundos sales en la lista de quien pregunta. El anuncio vale un día y se renueva solo.
Para dejarlo, ciérralo.

- Si no encuentra ninguna puerta, dile una: `--puerta https://puerta.ejemplo`.
- Cuando la red pasa a usar otra IA, la baja antes y cambia solo. Mientras la abre no contesta, pero nadie pierde su pregunta: espera en
  la puerta, tres minutos como mucho. Si todavía no la ha podido bajar, o no arranca, sigue contestando con la
  de antes y lo vuelve a intentar. Debajo de cada respuesta se ve con cuál se ha hecho.
- Para ver si funciona, desde otro ordenador: `./red responsables ver`, y luego
  `./red preguntar --responsable CÓDIGO "¿Me lees?"`.
- Si llevas una puerta, el mismo servidor puede contestar. Es la misma orden con tres opciones más: `sudo ./red servicio poner servidor --contesta --responsable … --contacto … --pais …`.

## Lo que se ve

- **Tú puedes leer las preguntas** que te hagan, y lo hablado antes en esa conversación. Llegan sin nombre y sin dirección de
  internet. El programa no las guarda ni las apunta en ningún sitio. Si alguien paga por pasar antes, sí ves qué cartera la hace.
- **Quien pregunta entra por la puerta de otra persona,** que te la pasa cerrada. Si este mismo servidor lleva una puerta, tu anuncio lo dice y la gente
  entra por otra. Si solo queda la tuya, se le avisa antes.
- **La gente ve** tu nombre, tu contacto, tu país, desde cuándo te conocen las puertas y un código que nadie puede copiarte.
  Dalo tú por otro lado (tu web, un cartel): si alguien se pone un nombre como el tuyo salís marcados los dos, y el código es lo
  único que os distingue. Sale en `./red responsables ver`.
  También se le avisa de que nadie ha comprobado quién eres y de que puedes leer lo que pregunte. Es ella quien te elige.
- **Las puertas ven** la dirección de internet de tu ordenador y a qué horas contestas.
- Tu anuncio es público. Al día siguiente deja de valer, pero nadie puede borrar las copias que otros hayan guardado.

## Lo que te toca

Respondes tú, no el proyecto, de lo que hagas con las preguntas y de lo que conteste tu ordenador.

- No guardes las preguntas, no las enseñes y no entrenes nada con ellas.
- Deja la IA como viene. Nadie puede comprobar desde fuera cuál usas, y por eso se le dice a quien pregunta.
- Pon un contacto que mires. Ahí te avisarán si una respuesta es peligrosa o lleva datos de alguien.
- Usa tu nombre. Si se confunde con el de otro, la lista avisa.
- La ley de tu país puede pedirte más: por los datos personales, por contestar con una IA o por ofrecer un servicio. Pregunta
  a un abogado antes de abrirlo a desconocidos. Esto no es consejo legal.

## Lo que se gana

Contestar no crea monedas. Si alguien gasta las suyas para pasar antes, el 70 % de lo que gaste en tus respuestas es tuyo
cuando la moneda esté abierta; hasta entonces, lo gastado se destruye entero. Llega solo, a la cartera que haya en la carpeta
de datos (a mano, `./red cartera crear`) o a la que digas con `--cartera CARPETA`. Con la misma cartera en varios ordenadores, se ve
que son de la misma persona.

## Si acabas de llegar

Cada puerta admite ocho equipos nuevos por conexión a internet y les da menos sitio, para que nadie llene la lista con
nombres falsos. Siempre guarda sitio para quien acaba de llegar. Con trabajo ya pagado en esa cartera (`./red nodo`), dejas de ser
nuevo: caben 32 por conexión y 16 por cartera.
