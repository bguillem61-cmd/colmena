# Lo que la web lee de las puertas

La página se sirve desde cualquier puerta (o desde un alojamiento estático) y pregunta desde el navegador a **todas** las puertas de
`red.puertas`. Si la enseña una puerta que no está ahí, pregunta primero a ella, y a las demás solo mientras ella diga que contestan (`puertas`):
las de `red.json` son de quien empezó la red y pueden no existir ya. Todo lo público necesita CORS abierto: `Access-Control-Allow-Origin: *` y respuesta a
`OPTIONS` con `Access-Control-Allow-Headers: content-type` y `Access-Control-Allow-Methods: GET, POST, OPTIONS`. Las
respuestas llevan `Access-Control-Expose-Headers: Retry-After`: sin eso el navegador no deja leer cuánto hay que esperar.

La web no inventa nada: si falta un campo o es `null`, escribe «sin datos». Es mejor no mandar un campo que mandar 0.

## `GET /v1/estado`

```json
{
  "v": 1,
  "version": "0.1.0",
  "ahora_ms": 1767024000000,
  "turno": 123456,
  "epoca": 12,
  "puerta": {"dir": "0x…", "responsable": "…", "pais": "ES", "desde_ms": 1767000000000},
  "ordenadores": {"nuestros": 2, "otros": 3},
  "ensenan": {"nuestros": 0, "otros": 6, "paso": 41, "ms": 1767023900000},
  "hoy": {"tareas": 120, "repasos": 30, "fichas": 402110, "preguntas": 14},
  "contestadores": [{"nodo": "0x…", "en_linea": true, "espera_s": null}],
  "puertas": ["https://…"],
  "puestos": [{"silla": 0, "dir": "0x…", "en_linea": true, "visto_ms": 1767023990000, "empresa": true,
               "desde_ms": 1767000000000, "caduca_ms": 1798536000000, "merito": false, "callado_desde_ms": 1767000000000}],
  "epocas": [{"epoca": 12, "estado": "pagada", "u": "…", "cuentas": 3, "tareas": 120, "comprobado": 37, "ms": 1767023000000,
               "ensenar": {"u": "…", "cuentas": 3, "fichas": 14627591, "mejora": 4210}}],
  "control": {"puestos_ajenos": 0, "puestos": 9, "para_publicar": 6, "para_frenar": 3, "aviso": "…"},
  "incidencias": [{"ms": 1767010000000, "fin_ms": null, "texto": "El puesto 3 …"}]
}
```

- `ordenadores`: con alta activa en el turno actual; `nuestros` = su cuenta está en `cuentas_empresa`.
- `ensenan`: cuentas que han aportado o repasado algo en la última hora de la carrera en la que se enseña al modelo, según los registros que guarda esa puerta; `paso`, por
  cuál va, y `ms`, cuándo se cerró. No están en `ordenadores`: quien enseña no se da de alta. Falta si no hay ninguna carrera en marcha o la puerta no guarda registros.
- `hoy`: desde las 00:00 UTC. `preguntas`: solo el número, nunca el contenido.
- `epocas`: las últimas 20 como mucho. `estado`: `abierta`, `espera` (los días de espera), `ventana` (publicada, aún se
  puede frenar), `pagada`, `sin_informe` (no cobró nadie: menos cuentas con trabajo comprobado que el mínimo. La semana se
  cierra igual, y lo de esa semana ya no se paga). `comprobado`: de cada 100 puntos que se podían cobrar en ese periodo, cuántos
  son de trabajos que un árbitro u otro ordenador ha repetido. Falta si no se sabe o si no hubo trabajo. En los que siguen abiertos aún puede subir.
  `ensenar`: la parte de la semana que se crea por enseñar al modelo. `u`, cuántas de las `u` de la semana; `cuentas`, cuántas enseñaron; `mejora`, la que se paga con su nota: sin lo que ya
  dijeron las anteriores y 10 puntos como mucho, en milésimas de punto. Falta si no hubo nota. Falta entera si nadie enseñó o en esa red no se paga. Solo se enseña de las semanas publicadas o pagadas.
- `puerta.responsable`: si la dirección que sirve la página no está en `red.puertas`, la web lo dice antes de la primera
  pregunta, entre comillas. Vacío: «no dice quién lo lleva». Solo cuenta la dirección: `dir` es pública y un intermediario la copia.
- `puertas`: las demás puertas que le han contestado a esta en los últimos minutos, 50 como mucho. Si falta (un programa anterior), se pregunta a
  todas las de `red.puertas`.
- `puerta.dir`: dos direcciones de `red.puertas` con la misma son un solo servidor, y en la página Estado cuentan una vez.
- `puestos`: los nueve, con quien los ocupa **ahora**: cambian de manos. `silla` va de 0 a 8 (en la página, del 1 al 9), `dir` es la
  cuenta que lo ocupa y `empresa` dice si es de la empresa: si está en `cuentas_empresa`. Los nueve primeros de `red.puestos` pueden haber salido de un sorteo.
  `desde_ms` y `caduca_ms`: desde y hasta cuándo. `merito`: lo pidió con su trabajo. `callado_desde_ms`: su última señal en la
  cadena; pasados 60 días de la red (`perfil.dia`), la web dice que ya se puede pedir. Menos `dir`, todo puede faltar: lo que falte
  no se dice, y sin `dir` sale «sin datos». Si una puerta antigua no manda `silla`, se busca por `dir` en `red.puestos`. Si dos
  puertas no dicen lo mismo, se enseña la que lo da por nuestro: solo es «de otra persona» si `empresa` es `false` y la dirección no
  es de las nuestras.
- `control.aviso`: la puerta no puede leer la cadena y cuenta lo último que supo. La web no enseña su texto: manda lo que digan las
  puertas que no lo llevan y, si lo llevan todas, avisa con su propia frase.
- `control.puestos_ajenos`: cuántos puestos no son de la empresa, de 0 a 9. La web enseña el número más bajo de los que contestan:
  con 0 dice «Los 9 son nuestros»; si nadie lo manda, «sin datos».
- `incidencias`: la web no enseña `texto`, que podría ser cualquier cosa. Si empieza por «El puesto N» escribe su propia frase
  con ese número; si dice que en una semana hay varias carreras con trabajo, otra con la semana, los puestos que las abrieron y el de la que vale; si no, solo que hubo una avería. La misma, contada por varias puertas con menos de 5 minutos de diferencia, sale una
  vez. Arriba del todo solo sale la que siguen viendo dos servidores distintos; la que ve uno solo va en su plegado, y lo dice. La que empieza en el
  futuro no cuenta. Los simulacros salen de `hechos.json`, no de las puertas.
- Las puertas ven datos parecidos pero no iguales. Para «ordenadores» y «ensenan» la web enseña la cifra más alta a la que llegan al menos dos
  servidores distintos (`cifra` y `confirmado`, en `src/red/puertas.ts`): uno solo no puede hincharla. De cada semana, lo que digan más servidores
  (`semanasDe`); la que solo cuenta uno, habiendo más, no sale. No se suma nada: un ordenador puede hablar con varias puertas. `hoy.preguntas` es de
  cada puerta, no de la red: dos servidores honrados dicen cifras distintas.
- Cada campo se comprueba al llegar (`revisar`, en el mismo fichero): uno de otro tipo es como si no viniera. Los servidores que no contestan no hacen
  esperar: la página se pinta con lo que ya ha llegado.

## Lo demás

| Ruta | Para qué |
|---|---|
| `GET /v1/red` | `red.json`, hora, turno y `modelo`: el sha256 del manifiesto con el que se contesta ahora, que puede no ser ya el de `red.json`. Si la página ya lleva la red dentro, solo se compara: con otro Liquidador, u otra `clave_x` para un equipo conocido, la web no deja preguntar |
| `GET /v1/ficheros/{red.manifiesto}` | origen del modelo; la web comprueba el sha256 |
| `POST /v1/preguntas`, `GET /v1/preguntas/{id}/flujo?nodo=…&desde=n` | chat |
| `GET /v1/contestadores` | quién contesta a personas, también quien no está en `red.json`, con su anuncio firmado, si está en línea y desde cuándo lo conoce la puerta; y `puertas`, otras entradas. La web comprueba cada firma (`src/red/contestadores.ts`) y no se fía de lo demás. Una puerta antigua contesta 404: valen los de `red.json` y `/v1/estado` |
| `GET /v1/mesas` | dónde hay mesas de carreras abiertas. Lo usa el programa para enseñar, no la página |
| `GET /v1/sillas` | `sillas[].url`: dónde contesta hoy cada puesto, para pedirle los resúmenes. Si una puerta no lo dice, quedan las direcciones de `red.puestos` |
| `{puesto.url}/v1/epocas/{e}/resumen` | cuentas con monedas (líneas `p`) para la lista de la página Moneda |
| `/config.json` | solo si la página no la sirve una puerta ni lleva la red dentro: `{"puertas":["https://…"]}` |
| `/descargas.json` | instaladores publicados. Debe salir del disco y no del programa: contiene los sha256 de los propios programas. Si el dueño de la puerta no lo pone, ella da la última versión que han aprobado los puestos |
| `/hechos.json` | quién controla cada parte (`hoy`, `no` y `fin`, con red; `nace`, cómo será el primer día, mientras no la hay), qué pasaría sin la empresa (`sin_empresa`), simulacros e incidencias escritas a mano, con fecha. También lo lee «Cómo funciona»: de ahí sale lo que falta por hacer. `datos.claves_version`: cuántas claves firman las versiones nuevas; lo pone la construcción a partir de `herramientas/versiones.json` |

De los errores de una puerta (`{"error","detalle"}` o el evento `error`) la web solo mira el código y el tiempo de espera. Un
código que no conoce significa «prueba otra puerta»; el `detalle` no se enseña nunca.

La página pide además a los puntos `red.rpc` (JSON‑RPC de la cadena, en la página Moneda). A nadie más.

## Cabeceras para servir la página

```
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' https: http://127.0.0.1:* http://localhost:*; manifest-src 'self'; worker-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
```

`/index.html`, `/sw.js`, `/descargas.json`, `/hechos.json` y `/config.json`: `Cache-Control: no-cache`.
`/assets/*` lleva el resumen del contenido en el nombre: `Cache-Control: public, max-age=31536000, immutable`.
