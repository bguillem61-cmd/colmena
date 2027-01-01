# API local del programa (`red app`)

Contrato entre la web (`web/`) y el programa (`interno/app`). Manda este fichero. La web ignora los campos que no
conoce y escribe «sin datos» cuando falta uno: si algo no se sabe, se manda `null` o no se manda. Nunca un número inventado.

## 1. Cómo sirve el programa la web

- Escucha solo en `127.0.0.1:7788`. Sirve los ficheros de `web.Dist` (carpeta `dist/`) en `/<azar>/`, un camino distinto cada vez que
  arranca (32 letras hexadecimales). Una sola página: las pantallas van tras `#`, así que no hace falta ninguna redirección. Ruta que
  no existe → 404. **La web pide lo suyo con direcciones relativas** (`assets/…`, `config.json`, `v1/red`), nunca desde `/`; de la raíz
  cuelgan `/local/*` y lo que piden los letreros de abajo.
- Al servir la portada (`/<azar>/` e `index.html`) cambia **este texto exacto** (aparece una vez):

  ```html
  <script id="local" type="application/json">null</script>
  ```

  por este otro, con el token de esta ejecución (32 bytes al azar en hexadecimal, 64 letras):

  ```html
  <script id="local" type="application/json">{"token":"…64 hex…"}</script>
  ```

  La web crea entonces `window.__LOCAL__ = {token}`. Va dentro del HTML y **no** en un `.js` a propósito: otra página
  web puede cargar un `.js` de 127.0.0.1 y leer el token, pero no puede leer un HTML ajeno. Ese bloque es de datos:
  no se ejecuta y no choca con la política de seguridad.
- Al lado hay otro bloque igual, `<script id="red" …>`, con la red que se fijó al publicar la página. El programa no lo
  toca: dentro del programa la web no lo usa, manda el `/v1/red` del propio programa.
- La página solo se abre con una galleta que da el programa al abrir el navegador: `/entrar?c=…` vale una vez y dos minutos. El camino y
  la galleta cambian cada vez que arranca el programa, así que `http://127.0.0.1:7788/` o una pestaña de otra vez enseñan «Abre el
  programa desde su icono» (401). En Linux, además, no se atiende a otras cuentas del mismo ordenador.
- Ese letrero y los de error que ve una persona (`Accept: text/html`) son de `interno/letrero`, con el aspecto de la web. Lo que piden se
  da a cualquiera, porque es igual para todos: `/letrero.css`, `/icono*` y `/letras/*`. Una puerta enseña los mismos.
- Por qué el camino: las galletas no miran el puerto. Con una para `/`, el navegador se la daría a cualquier programa que escuchara en
  127.0.0.1, también al de otra cuenta. Y quien ocupe el puerto con el programa cerrado no puede dejar copias falsas en la caché.
- La página solo se da cuando la abre el navegador, nunca a un guion (`fetch`, marco, _service worker_): se mira `Sec-Fetch-Dest`. Antes
  de pasar a ella, `/entrar` quita los _service workers_ que haya en esta dirección.
- Cabeceras de todas las respuestas: `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Cross-Origin-Resource-Policy: same-origin`,
  `Cross-Origin-Opener-Policy: same-origin`. Sin CORS: ninguna cabecera `Access-Control-*`.
- Toda petición con `Host` distinto de `127.0.0.1:7788` o `localhost:7788` → 403 (evita que otra web se haga pasar por local).

## 2. Reglas de `/local/*`

- Cabecera `X-Token: <token>` en **todas**, también en los GET. Si falta o no coincide → 401 `token`.
- Si llega `Origin`, debe ser `http://127.0.0.1:7788` o `http://localhost:7788`. Si no → 403 `origen`.
- Cuerpos y respuestas en JSON UTF‑8. Error: estado 4xx/5xx y `{"error":"codigo","detalle":"frase clara en español"}`.
- Cantidades de monedas: texto con el entero en la unidad mínima (18 decimales), p. ej. `"3200000000000000000"` = 3,2.
- Horas: `*_ms`, milisegundos unix. Duraciones: `*_s`, segundos enteros. Tamaños: bytes.
- Orden que no está hecha → 501 `no_disponible`. Mejor aún: no la anuncies en `funciones` (la web no enseña el botón).

## 3. `GET /local/estado`

La web lo pide cada 2 s mientras la ventana se ve. Debe contestar al instante, sin esperar a la red.

```json
{
  "v": 1,
  "version": "0.1.0",
  "sistema": "windows",
  "funciones": ["trabajar", "cartera", "recuperar", "pagar", "chat", "ajustes", "detectar", "comprobar", "responsables", "actualizar", "salir", "ensenar"],
  "encendido": true,
  "fase": "trabajando",
  "motivo": "examinando",
  "detalle": null,
  "desde_ms": 1767024000000,
  "sigue_en_s": null,
  "despierto": true,
  "progreso": null,
  "modelo": {"nombre": "Qwen3.5 4B", "origen": "Alibaba (equipo Qwen)", "licencia": "Apache-2.0", "parche": null, "bytes": 2740937888, "listo": true, "en_disco": 2740937888},
  "equipo": {"clase": "cpu-x64", "motor": "b13368", "fichas_s_mil": 11200, "memoria_bytes": 16000000000, "huecos": 2, "huecos_max": 4},
  "hoy": {"tareas": 12, "repasos": 3, "fichas": 40211, "segundos": 5400},
  "siempre": {"tareas": 140, "repasos": 22, "fichas": 512000, "segundos": 61200},
  "monedas": {"simbolo": "ENSAYO", "pendientes": "3200000000000000000", "recibidas": "0", "proximo_pago_ms": 1767110400000},
  "red": {"perfil": "ensayo-publico", "aviso": "ENSAYO SIN VALOR: no se puede enviar y deja de funcionar en una fecha fija", "conectado": true, "puerta": "https://…", "turno": 123456},
  "actualizacion": null,
  "otra_version": null,
  "ensenar": null,
  "avisos": []
}
```

- `sistema`: `windows`, `mac`, `linux`.
- `hoy`: lo entregado desde las 00:00 UTC. `siempre`: lo mismo desde el primer día en este ordenador; un programa de antes no lo manda. Lo que se ha
  enseñado va aparte, en `ensenar.total`.
- `red.no_cabe`: solo si la IA de la red no puede abrirse en este ordenador; dice por qué, en español. Entonces no se puede ayudar a examinarla, y sí preguntarle por la red.
- `encendido`: la persona ha pulsado «Empezar» (sigue siendo `true` en pausa). El botón grande depende solo de este campo.
- `funciones`: lo que este programa sabe hacer de verdad ahora mismo. Posibles: `trabajar` (empezar/parar), `cartera`,
  `recuperar` (volver a una cartera con sus 12 palabras; también cuando no hay ninguna que se pueda abrir), `pagar`
  (gastar monedas para pasar antes; solo si hay cartera y la red tiene ordenadores que contesten), `chat`,
  `ajustes`, `mejora` (hay una IA mejorada para probarla en privado; solo con el modelo de siempre: lo que aprende el grande lo pone la red para todos), `detectar`, `comprobar`, `responsables` (ver y elegir quién
  contesta en la red), `actualizar`, `salir`, `ensenar` (apartado 12: esta red tiene dónde enseñar; que el ordenador pueda es otra cosa).
- `modelo`: `null` si aún no se sabe. `parche`: `null` o `{"nombre":"…","etiqueta":"L1"}`. `origen` = `modelo.creador` del manifiesto o, si no lo trae, `modelo.origen`.
  `listo`: no falta nada para contestar con ella; si no, `bytes` es lo que queda por bajar. `en_disco`: lo que ocupa el modelo si ya está entero, y si no `0`. Quien enseña baja el mismo:
  puede estar entero aunque para contestar falte algo.
- `equipo.fichas_s_mil`: velocidad medida, en milésimas de ficha por segundo; `null` si no se ha medido.
- `monedas`: `null` si no hay red, si no se puede leer o si la persona no ha aceptado el aviso ni gasta monedas: hasta entonces el
  programa no pregunta a nadie por su cartera, porque preguntar enseña su dirección. `pendientes` = estimado aún no cobrable; la web lo
  llama «pendientes de comprobar», dice que es normal y que el primer día parte puede quedarse sin pagar. `recibidas` = saldo en la
  cadena. `proximo_pago_ms`: `null` si no se sabe.
- `red`: `null` si el programa no trae ninguna red (`{"sin_red":true}`). El chat local funciona igual. `conectado` es del trabajo para la
  red: parado es `false` y no es un fallo (la web dice «Se conecta al trabajar»). Mientras se enseña, la web dice «Conectado» si está en una carrera, y no habla de velocidad ni de tareas a la vez.
- `actualizacion`: `null` o `{"version":"0.1.1","bytes":31000000,"notas":"…","estado":"disponible","aprueban":["puestos"],"sha256":"64 hex"}`;
  `estado`: `disponible`, `bajando`, `lista`, `error`. `aprueban` dice quién responde de ella, y la web lo enseña siempre: `puestos` (los nueve, en la
  cadena), `claves` (dos de las tres que lleva el programa) o los dos. `de_casa`: cuántos de los nueve eran entonces de las cuentas que `red.json` declara de quien hizo el
  programa (con nueve, los dos caminos son el mismo); no está si no se sabe. `sha256` es el del paquete para este ordenador.
- `otra_version`: lo mismo, cuando los puestos y las claves responden de dos distintas. La de los puestos va siempre en `actualizacion`. Se enseñan
  las dos, cada una con su botón: ninguna tapa a la otra.
- `avisos`: `[{"codigo":"poca_memoria","texto":"frase en español"}]`. En español se enseñan tal cual; en inglés, la frase de su código (`src/avisos.ts`). Dos son de la cartera, y llevan al lado el
  enlace para recuperarla: `cartera` (no se puede abrir: entonces faltan `trabajar` y `cartera` en `funciones` aunque haya red) y
  `cartera_cambiada` (no es la de antes; no sale si la ha cambiado la persona con `recuperar`). Con `sin_icono` la web no dice que el
  programa sigue junto al reloj. `version_antigua`: las claves del programa piden una versión más alta; se avisa y se sigue trabajando.

### `fase` y `motivo`

La web pone la frase (en español o inglés) según `motivo`: arriba el estado (`fase`), después lo que hace ahora y debajo lo que pasa
luego o lo que puede hacer la persona. Entre las dos últimas va `detalle` si añade algo: es una frase en español ya lista (o `null`)
y puede empezar por la misma frase de la tabla, que no se repite. Si la web no conoce el motivo enseña solo `detalle`. Siempre se dice
la razón de una pausa. `pruebas/ordenador.test.ts` comprueba que esta tabla y los textos dicen lo mismo.

| `fase` | `motivo` | Qué hace ahora | Qué pasa después |
|---|---|---|---|
| `parado` | `null` | Pulsa «Empezar» cuando quieras. | (cuándo trabaja, según los ajustes) |
| `preparando` | `bajando` | Bajando la IA. | Si se corta, sigue por donde iba. |
| `preparando` | `comprobando` | Compruebo que el fichero es el correcto. | Así sé que nadie la ha cambiado por el camino. |
| `preparando` | `arrancando` | Pongo en marcha la IA. | Puede tardar un minuto. |
| `preparando` | `probando` | Hago una prueba de 2 minutos. | Mido la velocidad y miro que salgan bien las cuentas. |
| `trabajando` | `examinando` | Examino a la IA con ejercicios públicos. | |
| `trabajando` | `revisando` | Reviso el trabajo de otro ordenador. | |
| `espera` | `turno` | Espero el próximo turno. | |
| `espera` | `sin_trabajo` | Ahora no hay trabajo. | |
| `espera` | `sin_red` | No llego a la red. | Lo vuelvo a intentar solo. Mira si tienes internet. |
| `espera` | `sin_azar` | Falta el sorteo público. | Espero a que vuelva. No hace falta que hagas nada. |
| `pausa` | `en_uso` | Estás usando el ordenador. | |
| `pausa` | `sin_enchufe` | El ordenador no está enchufado. | Sigo en cuanto lo enchufes. |
| `pausa` | `chat` | Estás usando la IA. | Sigo cuando termines. |
| `pausa` | `calor` | El ordenador está muy caliente. | Sigo cuando se enfríe. |
| `error` | `motor` | La IA no arranca en este ordenador. | Lo vuelvo a intentar solo. |
| `error` | `disco` | Falta sitio en el disco. | Borra algo que no necesites. Lo vuelvo a intentar solo. |
| `error` | `memoria` | Falta memoria. | Puedes preguntar a la red: allí, apaga «Solo en mi ordenador». |
| `error` | `descarga` | No puedo bajar la IA. | Lo vuelvo a intentar solo. |
| `error` | `version` | Hay que actualizar el programa. | Esta versión es antigua y la red ya no la admite. |

- Con `sigue_en_s` la web añade «Sigo en 2 minutos.»; en `en_uso` sin él, «Sigo cuando lo dejes 3 minutos.» (`minutos_libre`). Mientras
  baja, «1,2 GB de 2,7 GB. Faltan unos 6 minutos.» (`progreso`).
- **Solo se nombra un botón si está.** Si `funciones` no trae `trabajar`, en `parado` no se habla de «Empezar»: con `red` `null` se dice
  «Este programa aún no trae ninguna red.» (y solo entonces), y con el aviso `cartera`, «Hay que recuperar tu cartera.» con ese aviso
  debajo y el botón de recuperarla. El icono junto al reloj sigue la misma regla (`interno/app/frase.go`).
- La primera vez (falta aceptar el aviso, bajar la IA o probarla) la web enseña esos tres pasos y por dónde va: salen de
  `aviso_aceptado`, `modelo.listo` y `equipo.fichas_s_mil`. Hasta aceptar el aviso, en `parado` dice «Tu ordenador puede ayudar.» y
  ofrece recuperar antes la cartera de otro ordenador.
- «Probar otra vez», en un error, es `parar` y `empezar` seguidos: así no espera al siguiente intento.
- Si el programa deja de contestar, la web lo dice y quita de la pantalla lo demás. Tras `actualizacion.estado` `lista` es normal: se está
  reiniciando y abrirá otra ventana.

`progreso`: `null` o `{"hechos": 1200000000, "total": 2740937888, "quedan_s": 360}` (`quedan_s` puede ser `null`).
Que la ventana esté abierta no cambia nada: la bajada y el trabajo siguen aunque se cierre.

## 4. Órdenes

| Orden | Cuerpo | Respuesta |
|---|---|---|
| `POST /local/empezar` | `{}` o `{"ya": true}` | `202 {"ok":true}` |
| `POST /local/parar` | `{}` | `202 {"ok":true}` |
| `POST /local/salir` | `{}` | `202 {"ok":true}` y el programa se cierra del todo |
| `POST /local/actualizar` | `{"sha256":"64 hex"}` | `202 {"ok":true}`: baja justo ese paquete, comprueba su sha256 y reinicia. Nunca sin este clic. `{}` es la de `actualizacion`; una que no se había enseñado, 409 `sin_version` |

- La primera vez, `empezar` baja la IA si falta y hace la prueba de 2 minutos aunque la persona esté usando el ordenador.
- `{"ya": true}` es el botón «Seguir ahora, más despacio»: trabaja aunque el ordenador esté en uso, hasta que se pare
  o hasta que el ordenador quede libre y se vuelva al modo normal.
- `empezar` solo se envía después de aceptar el aviso de la web (gasto de luz, datos públicos para siempre, 18 años).
  La web manda `{"acepta":"2026-12-29"}` (versión del aviso) la primera vez; guárdalo en los ajustes como `aviso_aceptado`.

## 5. Ajustes

`GET /local/ajustes` →

```json
{
  "arranque": false,
  "solo_enchufado": true,
  "pausa_en_uso": true,
  "minutos_libre": 3,
  "despierto": true,
  "huecos": 2,
  "huecos_max": 4,
  "aviso_aceptado": null,
  "usar_monedas": false,
  "mejora": false,
  "no_disponibles": []
}
```

`POST /local/ajustes` con **solo los campos que cambian** → 200 con todos los ajustes ya guardados. Un valor no válido →
400 `ajuste` y no se cambia nada.

- `arranque`: abrir el programa al encender el ordenador. De fábrica `false`; la web lo pregunta una vez.
- `despierto`: no dejar que se duerma mientras trabaja (la pantalla sí se apaga).
- `huecos`: tareas a la vez, `1..huecos_max`.
- `aviso_aceptado`: `null` o la versión del aviso que la persona aceptó antes de «Empezar».
- `usar_monedas`: gastar monedas en las preguntas a la red para pasar antes. De fábrica `false`: solo lo enciende la persona.
- `mejora`: contestar las preguntas de este ordenador con la IA mejorada, que es experimental. De fábrica `false`. Mientras se ayuda (`encendido`) se usa
  siempre la de la red. Al cambiarlo, `modelo` cambia cuando acaba la charla que hubiera; si falta bajar algo, `modelo.listo` es `false` y `modelo.bytes`, lo que falta.
- `no_disponibles`: nombres de ajustes que este sistema no permite (p. ej. `["arranque"]`). Se enseñan apagados y con su razón.

## 6. Cartera

`GET /local/cartera` →

```json
{
  "cuenta": "0x…",
  "nodo": "0x…",
  "simbolo": "ENSAYO",
  "saldo": "0",
  "credito": "0",
  "pendientes": "3200000000000000000",
  "proximo_pago_ms": 1767110400000,
  "pagos": [{"epoca": 12, "cantidad": "1000000000000000000", "ensenar": "700000000000000000", "estado": "pendiente", "ms": 1767110400000}],
  "palabras_apuntadas": false,
  "codigo_copia": "14 grupos de 4 letras y números separados por guiones"
}
```

- `palabras_apuntadas`: las de esta cartera. Si un día aparece otra en su sitio, vuelve a ser `false`.
- `cuenta`, `nodo`: direcciones públicas en minúsculas. `estado` del pago: `pendiente`, `listo`, `cobrado`.
- `credito`: lo ya recargado que queda por gastar. No vuelve a ser saldo.
- `saldo`, `credito`, `pendientes` y `proximo_pago_ms` pueden ser `null` si no se ha podido leer la cadena.
- `codigo_copia`: público. Solo le sirve a quien lleva los servidores del proyecto: con él cierran la copia de las llaves de sus
  puestos, que solo abren las 12 palabras de esta cartera. Se copia entero, con botón de copiar; si se teclea, dan igual las
  mayúsculas y los guiones, y una letra equivocada se descubre. Antes de darlo hay que tener las palabras en papel. Vacío si no se sabe.
- **Nunca** viajan aquí ni la clave privada ni las 12 palabras.

`POST /local/cartera/palabras` `{"confirmo":true}` → `{"palabras":["…", … 12]}`. Solo se pide cuando la persona pulsa
«Enseñar mis 12 palabras» y confirma. La web las borra de la pantalla al salir o a los 2 minutos y no las guarda.
No se escriben nunca en registros.

`POST /local/cartera/apuntadas` `{}` → `{"ok":true}`: la persona dice que ya las ha apuntado (`palabras_apuntadas: true`).

### Recuperar una cartera (función `recuperar`)

`POST /local/cartera/recuperar` `{"palabras":["…", … 12]}` dice qué cartera sale de esas palabras. **No escribe nada**, y vale también con
casillas vacías (`""`), para avisar mientras se escriben:

```json
{"malas": [3, 7], "cuenta": null, "anterior": "0x…"}
```

- `malas`: las que no están en la lista de palabras de las carteras, contando desde 1. Vacío si existen todas.
- `cuenta`: la dirección de la cartera que sale. `null` si falta alguna, si hay malas o si juntas no son de ninguna (orden cambiado).
- `anterior`: la de ahora, que se apartaría. `""` si está pero no se puede leer; `null` si no hay ninguna.

Con `"confirmo": true` la pone en su sitio, y contesta lo mismo más `"apartada": "cartera-apartada-1.json"`, el nombre con el que se guarda la
que había: **nunca se borra**. Desde ese momento es la de este ordenador, sin cerrar el programa: si estaba ayudando, se para, entrega lo
hecho (que se paga en la de antes) y sigue con la nueva; puede tardar unos segundos. Las palabras cuentan ya como apuntadas. Si es la
misma que ya había, no cambia nada y no hay `apartada`.

- 400 `palabras`: no son de ninguna cartera. 409 `a_medias`: hay una pregunta pagada sin su vale o una recarga sin terminar; hay que esperar
  unos minutos. 500 `fallo`: no se ha podido escribir (queda la de antes).
- Las mismas puertas que `palabras`: token, `Origin` y solo POST. Las palabras no se escriben en registros, avisos ni respuestas, y en el
  disco solo queda la cartera. La web las escribe en casillas sin corrector, traductor ni sugerencias, y las olvida al salir de la pantalla.
- Se guarda con la contraseña de `RED_CONTRASENA`, si la hay: es con la que se abrirá la próxima vez.

### Comprobar la copia de las llaves (función `copia`)

Para quien lleva los servidores del proyecto. `POST /local/copia/probar` `{"fichero":"contenido de copia-llaves-….json","palabras":["…", … 12]}` dice qué copia es y
si esas palabras la abren. Sin `palabras`, solo lo primero. No guarda nada y no devuelve ninguna llave:

```json
{"creada": "2026-12-30T15:04:05Z", "huella": "0a1b2c3d", "entera": true, "mia": true, "malas": [], "ninguna": false, "otra": false, "abre": true}
```

- `huella`: ocho letras y números para saber que dos personas hablan del mismo fichero. `entera`: tiene llave de los nueve puestos. `mia`: es para la cartera de este ordenador.
- `malas` y `ninguna`: como en `recuperar`. `otra`: las palabras son de una cartera, pero no de la que abre esta copia. `abre`: la abren entera y es `entera`.
- 400 `copia`: ese fichero no es una copia, o está estropeado. Las palabras se tratan igual que en `recuperar`.

### Gastar monedas (función `pagar`)

Con `usar_monedas` encendido, las preguntas a la red pasan antes en la cola. La web nunca ve la clave: pide aquí cada firma.
En un ensayo lo gastado se destruye y solo sirve para eso; la web lo dice antes de encenderlo y antes de recargar. Una web
abierta en internet, sin programa, no enseña nada de esto.

| Orden | Cuerpo | Respuesta |
|---|---|---|
| `POST /local/cartera/recargar` | `{"monedas":"5"}` | `{"tx":"0x…"}`. Puede tardar hasta 4 minutos |
| `POST /local/cartera/paga` | `{"id":"64 hex","nodo":"0x…"}` | `{"cuenta":"0x…","firma":"0x…"}`, para el campo `paga` de la pregunta |
| `POST /local/cartera/vale` | `{"id":"64 hex","nodo":"0x…","fichas":214}` | `{"sobre":Sobre}`; el programa lo lleva a los puestos por su cuenta |

- `recargar`: monedas enteras de 1 a 1.000, en texto y sin decimales; si no, 400 `cantidad`. La persona no necesita ETH. Un «no»
  de la red llega como 409 con su código y su frase; si no se sabe qué ha pasado, 502 `red` y conviene mirar el crédito antes de repetir.
- `paga`: solo para un ordenador que contesta en esta red (400 `pregunta`), una vez por pregunta (409 `repetida`) y 20 al día, también
  si se reinicia el programa (429 `limite_diario`).
- `vale`: solo de una pregunta firmada con `paga` en esta ejecución (409 `no_pagada`), de 1 a 1.024 fichas (400 `fichas`). Pedirlo otra
  vez da el mismo; con otra cantidad, 409 `repetido`.
- Con el ajuste apagado, `recargar` y `paga` dan 409 `apagado`. `vale` sí se firma: esa pregunta ya pasó antes que otras y se debe.
- Si `paga` falla o la puerta contesta 402, la web envía la misma pregunta sin pagar y dice por qué. Nunca deja sin respuesta.

## 7. Chat «Solo en mi ordenador»

`POST /local/chat` con `Accept: text/event-stream`:

```json
{"mensajes": [{"rol": "usuario", "texto": "Hola"}], "max_fichas": 1024, "t_mil": 1000}
```

Roles: `sistema`, `usuario`, `asistente`. Los mismos límites que en la red. Cerrar la conexión detiene la respuesta.
Contesta 200 y `text/event-stream`. Cada evento lleva `event:` y una línea `data:` con JSON. Comentario `: sigo` cada segundo.

| Evento | Datos |
|---|---|
| `espera` | `{"segundos": 12, "motivo": "arrancando"}` (`arrancando`, `bajando`, `ocupado`; `segundos` puede ser `null`) |
| `trozo` | `{"t": "texto nuevo"}` |
| `fin` | `{"fin": "eog", "modelo": "<sha256 del manifiesto>", "fichas": 214}` (`eog`, `largo`, `bucle`) |
| `error` | `{"codigo": "sin_modelo", "detalle": "frase en español"}` |

Errores antes de empezar (estado HTTP normal y JSON): 409 `sin_modelo` (la IA no está bajada; la web ofrece bajarla con
`POST /local/modelo/bajar`), 409 `ocupado`, 400 `demasiado_largo`, 500 `motor`.

`POST /local/modelo/bajar` `{}` → `202 {"ok":true}`: baja la IA para usarla en privado, sin empezar a trabajar para la red.
El avance se ve en `progreso` de `/local/estado` (`fase` `preparando`, `encendido` `false`).

Con el interruptor «Solo en mi ordenador» apagado, la web habla directamente con las puertas (protocolo de
`spec/PROTOCOLO.md`, secciones 6 y 7), igual que en internet y con el mismo aviso. El programa solo interviene para firmar
si se gastan monedas (sección 6).

**Quién contesta.** Puede ser cualquiera que se anuncie con su firma, esté o no en `red.json`. Con `responsables` en `funciones`, el programa
lo mira y lo comprueba (`interno/contestadores`), y encuentra otras puertas si no queda ninguna de `red.json`:

- `GET /local/responsables` → `{"responsables":[…],"elegido":{"id","nombre","contacto","pais","ms"}|null,"puertas":["https://…"]}`. Cada uno:
  `{"id","nombre","contacto","pais","de_red","desde_ms","en_linea","espera_s","parecido","elegido","n_equipos","codigo","equipos":[{"nodo","clave_x","puertas","entradas","suyas","sobre"?}]}`.
  `puertas`: donde espera preguntas. `entradas`: por dónde se le pregunta, por orden; ninguna es suya. `suyas`: las que lleva él; por ellas, solo si no queda otra y la persona dice que sí. `sobre`: su
  anuncio firmado, para enseñárselo a la puerta que conteste `equipo_desconocido`.
  `de_red`: viene escrito en `red.json`. `desde_ms`: desde cuándo lo conocen más de la mitad de las puertas que han contestado; no está firmado, y 0 es que no se sabe.
  `parecido`: hay otro con un nombre que se confunde con el suyo, y la página lo avisa; nunca en los de `red.json` ni en el elegido. `codigo`: el principio y el
  final de su dirección, veinte cifras: lo único que no puede copiar otro. `puertas`:
  por dónde buscarlo. Puede tardar unos segundos si hay puertas apagadas.
- `POST /local/responsable {"id"}` → lo mismo. Es siempre un clic de la persona. Con `""` vuelve a valer el primero de `red.json`. 409 `no_esta`.

`elegido` puede no estar en la lista: ya no contesta, o ha cambiado de nombre o de contacto. Entonces la página pide elegir otra vez: nunca pasa una
pregunta a otro por su cuenta. Tampoco le cuenta a uno lo que se habló con otro.

## 8. Lo público que también sirve el programa

La misma web pide estas rutas a su propio origen. No llevan token (son datos públicos):

- `GET v1/red`, junto a la página (`/<azar>/v1/red`) → `{"red": <red.json>, "modelo": "<sha256 del manifiesto de la IA de la red, aunque aquí se use otra más pequeña en privado>", "ahora_ms": …, "turno": …, "version": "…"}`; si el programa no trae red, 404 `sin_red`.
- `GET v1/ficheros/{sha256}`, junto a la página → el manifiesto del modelo, si el programa lo tiene; si no, 404 (la web lo pide a una puerta).

`/v1/estado` y lo demás se pide directamente a las puertas de `red.puertas` (CORS abierto).

## 9. Opcionales (solo si están en `funciones`)

- `detectar`: `POST /local/detectar` `{"texto":"…"}` (hasta 200 000 letras) →
  `{"fichas": 412, "p_mil_millonesimas": 130, "resultado": "lleva_marca"}`; `resultado`: `lleva_marca` (solo con 200 fichas o
  más y p < 0,001) o `no_sabemos`. 409 `sin_modelo` si hace falta bajar la IA.
- `comprobar`: `POST /local/comprobar` `{"epoca": 12}` (sin `epoca`: la última cerrada) →
  `{"epoca":12,"coincide":true,"recibos":3120,"cuentas":14,"detalle":"frase en español"}`. Puede tardar: hasta 5 minutos.

## 10. Al cerrar la ventana

El programa sigue junto al reloj (en un Mac y en algunos escritorios de Linux no hay icono: aviso `sin_icono`). La web no avisa al
cerrar la pestaña: el aviso «Sigo abierto», con lo que está pasando, lo da el programa.

## 11. `web/descargas.json`: lo rellena la publicación

La página «Ayudar» enseña lo que diga este fichero. Vacío significa «Todavía no publicado». `npm run build` lo copia a
`dist/`, pero en los servidores debe salir **del disco** (o de un alojamiento estático), porque contiene los sha256 de los
propios programas y no puede ir dentro de ellos.

```json
{
  "v": 1,
  "version": "0.1.0",
  "fecha": "2026-12-29",
  "codigo": "https://…",
  "archivos": [
    {"sistema": "windows", "arquitectura": "x64", "tipo": "instalador", "nombre": "red-0.1.0-windows-x64.exe",
     "url": "https://…", "bytes": 31000000, "sha256": "64 hex", "firmado": false}
  ]
}
```

- `sistema`: `windows`, `mac`, `linux`. `arquitectura`: `x64`, `arm64`. `tipo`: `instalador`, `zip`, `deb`, `tar`.
- `aprueban`: `["puestos"]` si la han aprobado los nueve puestos. Lo escribe la propia puerta cuando su dueño no pone otro fichero, con la última
  aprobada; cada `url` es entonces `v1/ficheros/<sha256>`, de esa misma puerta. La página lo dice. Lleva además `numero` y `ficha`, con los que la
  puerta sabe al arrancar cuál daba: la página no los usa.
- `url` puede ser relativa a la página. `firmado`: si es `false`, la web explica los avisos de Windows y Mac.
- Un archivo sin `url` o con un `sha256` que no tenga 64 letras hexadecimales no se enseña.

## 12. Enseñar a la IA (función `ensenar`)

El ordenador entrena a la IA de la red con su tarjeta gráfica (`interno/ensenar`). La tarjeta no se comparte: al empezar, el programa deja de
ayudar de la otra forma y cierra su IA de contestar. Mientras tanto `empezar` y `chat` dan 409 `ensenando`. Todo va en `ensenar` de
`/local/estado`; `null` si este programa no enseña o si aún no se ha mirado si el ordenador puede (tarda un segundo al abrir).

```json
{
  "puede": true, "motivo": "Este ordenador puede enseñar con su tarjeta NVIDIA GeForce RTX 4090.", "otra": "", "con_memoria": false,
  "encendido": true, "pausado": false, "aviso_aceptado": "2026-12-30", "bajado": 31400000000,
  "fase": "aprendiendo", "detalle": "", "desde_ms": 1767024000000, "progreso": null,
  "carrera": {"id": "64 hex", "paso": 41, "aportes": 12, "dentro": 11, "repasos": 3, "fichas": 90210, "huella": "64 hex"},
  "total": {"carreras": 2, "dentro": 54, "repasos": 9, "fichas": 1290210},
  "error": "",
  "a": "", "cuales": [{"id": "", "nombre": "…", "bytes": 2740937888, "pide": {"tarjeta_gb": 16, "memoria_gb": 15}, "puede": true, "motivo": "…", "otra": "", "con_memoria": false}]
}
```

- `puede`: si no, `motivo` dice en una frase qué le falta y `otra`, qué otra cosa puede hacer. En Windows y Mac la web dice con sus palabras que
  todavía es solo para Linux con tarjeta NVIDIA. `con_memoria`: parte de la IA se queda en la memoria del ordenador y va más despacio.
- `encendido`: pulsó «Enseñar» y no «Parar». Se recuerda: al volver a abrir el programa, sigue, o sigue en pausa.
- `fase`: `parado`, `mirando`, `bajando` (con `progreso`), `comprobando`, `preparando`, `buscando`, `al_dia`, `escribiendo`, `aprendiendo`,
  `repasando`, `entregando`, `esperando` (sin `carrera`: no hay ninguna en marcha), `parando`, `pausado`, `error`. La web pone la frase de cada
  una; `pruebas/ensenar.test.ts` mira que no falte ninguna. `error` es una frase en español ya lista.
- `carrera.no_paga` solo está si quizá no se cobre en esa carrera, y dice por qué: no la abrió un puesto, o no tiene los ajustes que paga la red.
- `carrera` es en la que está ahora y `total`, todas las de esta cartera. Los números salen del registro público de cada carrera, no de lo que uno cree
  haber hecho: `aportes` entregados, `dentro` los que ya cuentan, `repasos` hechos a otros, `fichas` de los aportes que cuentan.
- `bajado`: bytes que ocupa lo bajado para enseñar, contando el modelo grande.
- `a`: a qué IA se ha elegido enseñar; vacío, a la que contesta en la red, sea la que sea. `cuales`: entre las que se puede elegir, primero la de la red y después las que aspiran a su sitio, con lo que pide cada una y
  si este ordenador puede. `null` mientras no se sabe. `puede` y `motivo`, arriba, son de la elegida.

| Orden | Cuerpo | Respuesta |
|---|---|---|
| `POST /local/ensenar/empezar` | `{"acepta":"2026-12-30"}` la primera vez; después `{}` | `202`. 409 `aviso`, `no_puede` (con la razón) o `parando` (aún entrega lo de antes) |
| `POST /local/ensenar/pausar`, `/seguir` | `{}` | `202`. En pausa la tarjeta queda libre y lo bajado se queda |
| `POST /local/ensenar/parar` | `{}` | `202` enseguida. Entrega lo hecho: puede tardar minuto y medio, con `fase` `parando` y `encendido` `false` |
| `POST /local/ensenar/borrar` | `{}` | `{"libres": 9000000000}`. 409 `ensenando` si no se ha parado. El modelo grande se queda si es también el de contestar |
| `POST /local/ensenar/elegir` | `{"a":"64 hex"}`; `""` para la de la red | `202`. 409 `ensenando` si no se ha parado. Puede tardar un minuto: busca su fichero |
| `POST /local/aspirantes/presentar` | `{"fichero":"…"}`, tal como lo escribe `red aspirante preparar` | `{"id","nombre"}`. Lo firma la cartera de este ordenador. 400 `aspirante`, con la razón |
