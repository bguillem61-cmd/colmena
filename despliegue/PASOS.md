# El día que nace la red

Así nace la red de verdad: los nueve puestos que aprueban los pagos los ocupa gente de fuera, elegida por sorteo entre quienes ya han trabajado, y nadie más manda en nada. Quien la lanza sigue estos pasos y al
acabar no conserva ninguna llave: ni de los puestos, ni para publicar versiones, ni para dar órdenes a ningún servidor.

Cada paso dice cómo saber que ha salido bien; si no sale, no se pasa al siguiente. **Antes va el ensayo público, y tiene su guía: [ENSAYO-PUBLICO.md](ENSAYO-PUBLICO.md).** En ella están las reglas, el sorteo y las fechas; aquí se repite lo
justo. Nuestras redes de prueba, con servidores nuestros, se hacen de otra manera: [REDES-DE-PRUEBA.md](REDES-DE-PRUEBA.md).

*Quien lanza usa el programa hecho con esta carpeta (`go build -o red ./cmd/red`). Cada persona, el que ha bajado: con el paquete `.deb`, la orden es `colmena` y no `./red`.*

**Antes, y otra vez ese mismo día con el código que se vaya a usar:** `python3 pruebas/dia_de_la_apertura.py`. Hace todos estos pasos en un ordenador, con los ajustes definitivos y una cadena de mentira, sin crear
ni publicar nada, en un cuarto de hora. Pide 20 GB libres en el disco.

| Cuándo | Qué | Quién |
|---|---|---|
| Un mes antes | 1 y 2. Se publican las reglas, empieza el ensayo y la gente se presenta | quien lanza; cada persona |
| Día 14 del ensayo | 2. Se cierran las candidaturas | |
| Día 18 | 3. Ya se ha pagado todo lo que cuenta. Se fija la lista y se publica su huella | quien lanza |
| Día 20 | 3 y 4. Sale el azar, se sortea y aceptan los elegidos y los suplentes | quien lanza, y lo repite quien quiera; cada persona |
| Día 24 | 4. Se apaga el servidor de quien lanza. El ensayo tiene que seguir solo tres días | quien lanza |
| Si ha seguido | 5. Se crean los contratos. La red empieza tres días después | quien lanza |
| En esos tres días | 6. Los nueve abren su puesto y dan señal | los nueve |
| Con las nueve señales | 7. El programa y la página, para todo el mundo | quien lanza |

## 1. Lo que hay que tener antes

- [ ] **Quién responde** de la página y del programa: nombre legal, NIF, domicilio y correos. Van en `web/src/textos/legal.ts` (todos los huecos entre corchetes), y el correo, también en `contacto` de
  `herramientas/versiones.json`. Sin ellos no se crea la moneda ni se hace la versión pública. En ese mismo fichero, `claves` y `fuentes` se quedan vacías: las versiones las aprueban los nueve puestos.
- [ ] **El nombre y el símbolo** de la moneda. No se pueden cambiar después.
- [ ] **La cuenta de la empresa**, que recibe para siempre su 10 %: una cartera de varias firmas en Arbitrum One, por ejemplo Safe con 2 de 3. Con una llave normal el programa se niega: si se robara, no habría forma de
  cambiarla.
- [ ] **Una cartera nueva que pague** la creación, con ETH en Arbitrum One, y su clave en un fichero que solo lea su dueño (`chmod 600 paga`). No conserva ningún permiso. El paso 5 dice cuánto hace falta.
- [ ] El programa, hecho con esos datos ya puestos: `(cd web && npm ci && node construir.mjs)` y `go build -o red ./cmd/red`.
- [ ] Una prueba entera en la cadena de verdad con estos mismos contratos: `pruebas/resultados/ensayo-real.json`.

## 2. Las reglas, y la gente que se presenta

`regla.json` la escribe `ensayo.py reglas`, con los datos de la red del ensayo ya creada (ENSAYO-PUBLICO.md, paso 5). Dice así:

```json
{"v": 1, "perfil": "definitivo", "desde": 1801000000, "corte": 1802209516, "dia": 12342, "semanas": 7, "abren": [], "excluidas": ["0x… las cuentas de la empresa"],
 "azar": "drand", "lista": "https://… la lista pública", "ensayo": "0x… el contrato del ensayo", "espera": 518400}
```

Entra quien haya enseñado a la IA en siete semanas de la red distintas, que en el ensayo son siete días, entre `desde` y `corte`; tenga un servidor que conteste y un ordenador voluntario que haya repasado bien algún trabajo (uno muy lento no llega a repasar:
hacen falta unos 6 trozos de palabra por segundo); y no esté en `excluidas`, donde van **todas** las cuentas de quien lanza la red. La suerte es según lo trabajado, y sale de las cuentas que el ensayo ya ha pagado. Entre `corte` y el azar pasan seis
días (`espera`): casi cinco para pagar la última semana y uno para que cualquiera vea la lista. Las reglas se publican enteras y ya no se tocan: cada candidatura lleva su huella.

Cada persona lleva la misma cartera en tres ordenadores: donde enseña, donde repasa y en el servidor. Cómo, orden a orden: [nacer-sin-dueno.md](../docs/nacer-sin-dueno.md#cómo-conseguir-un-puesto). En el servidor:

```bash
sudo ./red cartera crear --recuperar --sin-contrasena --datos /var/lib/red
sudo ./red servicio poner servidor --pedir-sillas --cartera /var/lib/red --responsable "…" --pais ES
sudo ./red silla presentarse --regla regla.json --datos /var/lib/red
```

- [ ] Escribe «Tu servidor ya la enseña: bien», y dónde apuntarse: la lista pública. Ese servidor sigue encendido hasta el paso 6, y las 12 palabras están en papel: de su llave no hay ninguna copia.

## 3. El sorteo

Cuando el ensayo haya pagado la última semana, con las direcciones de la lista pública en un fichero, una por línea:

```bash
./red silla sorteo --regla regla.json --ensayo red-del-ensayo.json --candidaturas candidatos.txt --salida sorteo
```

Lee de la cadena lo que se ha pagado a cada cuenta, mira cada servidor y deja `sorteo/lista.json`. **Se publica enseguida su huella**, antes de que salga el azar: así se ve que nadie ha tocado la lista después. Cuando drand haya sacado el número:

```bash
./red silla sorteo --salida sorteo
```

- [ ] Hay al menos nueve en la lista, y de cada uno que se ha quedado fuera se dice por qué.
- [ ] Se publica la carpeta entera. Cualquiera repite las cuentas con otro programa, escrito aparte: `python3 pruebas/sorteo2.py sorteo --ensayo red-del-ensayo.json`.

## 4. Aceptar

Cada uno, **también los suplentes**, con el servidor del paso 2 encendido:

```bash
sudo ./red silla aceptar --nacimiento nacimiento.json --datos /var/lib/red
```

- [ ] Al menos tres de los nueve servidores, y mejor los nueve, tienen 4 GB de memoria, 100 GB libres y el puerto 8080 abierto. Son los que abren las carreras en las que se enseña a la IA: si no puede ninguno, no sale ninguna. Y de las que abre cada uno sale quién examina: con tres, a uno que haga trampas le toca una semana de cada tres; con nueve, una de cada nueve.

Después, quien lanza **apaga su servidor del ensayo** y no toca nada en tres días. Para entonces, siete de los puestos del ensayo ya son de gente de fuera: se dan cuando se cierra la lista de quién ha trabajado, y no antes (ENSAYO-PUBLICO.md, paso 8).

- [ ] El ensayo sigue solo: se enseña a la IA, alguien que llega de nuevas entra y pregunta, y sale otro pago. **Si no sigue, la moneda no nace.** Se arregla lo que falte y se vuelve al paso 2.

## 5. Los contratos

**No se pueden corregir, parar ni borrar después.** La moneda nace cerrada: se gana, se guarda y se gasta en la IA, pero no se envía. Se abre sola al año, o antes si la empresa lo anuncia con 7 días.

```bash
./red desplegar --perfil definitivo --nombre "…" --simbolo … --empresa 0x… --clave-fichero paga --aceptan sorteo --empieza-en 3 \
  --trabajo MANIFIESTO,CAMPAÑA,BANCO --salida red.json --confirmo-definitivo "la frase que pide" --solo-estimar
```

Dice quién ocupa cada puesto, cuándo empieza y lo que cuesta. Si está bien, la misma orden sin `--solo-estimar`. Se sientan los nueve primeros que han aceptado y cuyo servidor contesta en ese momento; en el sitio de
quien falte entra el siguiente. Con `--ia NOMBRE`, la red nace con otra IA de las que trae el programa, y `--trabajo` lleva solo la campaña y el banco.

- [ ] En `red.json`, `arbitros` y `contestadores` están vacíos, y las `puertas` son las de los nueve.
- [ ] Se publican `red.json` y la carpeta `sorteo/ficheros`, y se mandan a los nueve.
- [ ] El código de los contratos, a la vista de todos: `./red desplegar --publicar-fuente contratos --contratos red.json`.

## 6. Los nueve dan señal

Cada uno pone 0,001 ETH en su cartera, en Arbitrum One, y pasa su servidor a la red nueva. Es la misma orden del paso 2, con dos ficheros más. De ahí pasa solo a la cartera que paga las comisiones lo de un año, unos 0,0001 ETH
con los precios de hoy: publicar pagos, y parar uno falso, cuesta comisión.

```bash
sudo ./red servicio poner servidor --red red.json --ficheros ficheros --cartera /var/lib/red --responsable "…" --pais ES
```

Quien lanza, hasta que salga bien y siempre antes de que empiece la red:

```bash
./red desplegar --comprobar-presencia red.json
```

- [ ] En lo que escribe cada uno (`sudo journalctl -u red-servidor -n 50`) pone «la cartera de tu puesto llena la que paga las comisiones», y no «se queda sin ETH».
- [ ] «Los nueve han dado señal». **Si falta alguno, esa red no se usa**: hasta el primer pago nadie podría ocupar su sitio. Se repite el paso 5 con el siguiente del sorteo y otro `--salida`; solo se pierde la comisión.

## 7. El programa y la página, para todo el mundo

```bash
cp red.json cmd/red/red.json
(cd web && npm run publicar)                                # la página, con la red dentro
herramientas/construir.sh --version 0.1.0 --comprobar
```

Si dice «se puede hacer», se guarda y se publica. GitHub construye los paquetes y pone la página al día:

```bash
git add cmd/red/red.json herramientas/versiones.json web/src/textos/legal.ts web/dist
git commit -m "La red" && git push origin main
git tag v0.1.0 && git push origin v0.1.0
```

- [ ] En un ordenador limpio: instalar, abrir, y ver en Estado los nueve puestos, ninguno de la empresa.
- [ ] Los nueve pasan a la 0.1.0 cuando quieran: es la misma orden del paso 6, ya sin `--red`.

## Y después

- **La siguiente versión** la aprueban seis de los nueve, con siete días de aviso. La puede proponer cualquiera: [publicar-una-version.md](../docs/publicar-una-version.md).
- **El primer pago** llega hacia el día 40: 7 de trabajo, 30 de espera y 3 para frenarlo. Ese día, cualquiera rehace las cuentas: `./red comprobar --epoca 0` y, con el otro programa, `pruebas/contable2.py`.
- **Quién repasa** desde el primer día: los que entraron en el sorteo, les tocara puesto o no. Va en `sorteo/ficheros/historia.json`.

### Si se pierde un servidor

Quien lleva el puesto recupera su cartera con las 12 palabras en otro servidor (`sudo ./red cartera crear --recuperar --sin-contrasena --datos /var/lib/red`) y repite allí la orden del paso 6. Con nueve puestos en nueve
servidores hacen falta seis para pagar: la red aguanta que falten tres. El puesto que calla 60 días lo puede pedir quien más haya trabajado. En una red de prueba con servidores nuestros se hace de otra forma: está
en [REDES-DE-PRUEBA.md](REDES-DE-PRUEBA.md), con este mismo título.
