# La página

TypeScript sin marco de trabajo, construida con esbuild. Un solo HTML: las pantallas van detrás de `#/`. El programa de
escritorio sirve estos mismos ficheros y enseña además «Mi ordenador».

```sh
npm ci
npm run build         # deja dist/ lista; hay que guardarla en el repositorio, porque embed.go la mete en el programa
npm run publicar      # lo mismo, con la red de ../cmd/red/red.json dentro; se niega si falta la red o algún dato legal
npm test              # tipos, construcción y pruebas sin navegador (necesita Go: cifra contra interno/cifrado)
npm run test:pagina   # la página en Chromium, con puertas y programa de prueba (necesita Playwright)
node pruebas/cualquier-puerta.mjs URL   # abre todas las pantallas de una puerta y apunta cada petición que hace la página
```

| Fichero | Para qué |
|---|---|
| `src/textos/{es,en}.ts` | todas las frases que se ven; si falta una traducción, no compila |
| `src/textos/legal.ts` | borradores legales con huecos entre corchetes, pendientes de abogado |
| `publico/hechos.json` | qué es real, quién controla qué, qué pasaría sin la empresa, simulacros y averías; se escribe a mano y con fecha. Lo que puede no existir todavía lleva `si`: sin ese dato, la página dice «todavía no» |
| `descargas.json` | instaladores publicados (formato en `API_LOCAL.md`, apartado 11) |
| `publico/config.json` | solo si la página no la sirve una puerta ni lleva la red dentro |
| `publico/LICENCIAS-bibliotecas.txt` | las bibliotecas que van dentro de la página, con su versión, su licencia y su sha256. Al cambiar una, se cambia aquí |
| `iconos.mjs` | rehace los iconos de `publico/`. Los grandes salen del mismo dibujo que los del programa y los instaladores (`interno/app/icono.go`) |
| `API_LOCAL.md`, `API_ESTADO.md` | contratos con el programa y con las puertas |

**Publicar.** `npm run publicar` (o `node construir.mjs --publicar OTRA/red.json`) escribe la red dentro de `index.html`: las
puertas y las claves de los equipos que contestan. Así, quien sirva la página no puede leer las preguntas cambiando solo
`/v1/red`: la página lo ve y no pregunta. Los que no vienen dentro se anuncian con su firma, y la página la comprueba
(`src/red/contestadores.ts`): son los únicos a los que se puede elegir además. No protege de quien cambie la página entera, y
los textos lo dicen. Se niega si a `legal.ts` le quedan huecos entre corchetes, si `red.json` no existe o es de una prueba,
si nadie contesta o si no dice quién responde de cada equipo. Para una red propia hace falta construir la página con su
`red.json`. `node fijar-red.mjs RUTA/red.json` pone la red en una página ya construida, con las mismas exigencias; mientras
no haya red, la deja como está. Si cambia la clave de un equipo que contesta, hay que publicar la página otra vez: hasta
entonces no deja preguntar.

`npm test` y `npm run build` vuelven a dejar la página sin red: `npm run publicar` va siempre después. `go test ./web` falla si la
página que va dentro del programa no lleva la misma red que `cmd/red/red.json`.

`hechos.json`, `descargas.json` y `config.json` se leen al abrir la página: en un servidor, la copia del disco manda sobre
la que va dentro del programa. No hace falta construir nada para cambiarlos.

Lo que no se puede romper: ninguna pregunta sale sin pasar por el filtro y el aviso; lo preguntado «Solo en mi ordenador»
nunca se manda a la red; nada de lo que llega de fuera se mete como HTML; ni carteras ni claves en la web. Las 12 palabras solo se
enseñan y se escriben dentro del programa, y la página las olvida al salir de esa pantalla.
