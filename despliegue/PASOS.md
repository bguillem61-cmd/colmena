# Poner en marcha la red

Lista ordenada para quien despliega. Cada paso dice cómo saber que ha salido bien; si no sale, no se pasa al siguiente. Nada de esto usa
contraseñas de servidores: se encienden por la API de cada empresa y obedecen órdenes públicas firmadas.

**Desde dónde.** Todo se lanza desde una copia del repositorio **público** (`colmena`), en la rama `main`, con el código definitivo ya puesto en ella. No desde el privado: los guiones sacan de `git remote origin` la
dirección de la que los servidores leen las órdenes, y la leen sin contraseña.

Todos los guiones se pueden repetir sin daño. Lo privado vive fuera del repositorio, en la carpeta que diga `RED_SECRETOS`, que hay que
guardar: sin ella no se puede volver a dar órdenes ni pagar comisiones. `RED` es la ruta del programa `red`, hecho con esta misma carpeta.

```bash
export RED_SECRETOS=/ruta/fuera/del/repositorio RED=/ruta/a/red
go build -o "$RED" ./cmd/red
(cd web && npm ci) && (cd contratos && npm ci --ignore-scripts)     # lo que hace falta para la página y para publicar el código de los contratos
```

**Antes de empezar, y otra vez el día de la apertura con el código que se vaya a usar:** `python3 pruebas/dia_de_la_apertura.py`. Hace todos estos pasos en este ordenador con los ajustes definitivos y una cadena
de mentira, sin crear ni publicar nada, en unos 12 minutos. El 31 de diciembre de 2026 encontró así dos fallos que habrían dejado inservible una moneda ya creada.

## 1. Lo que solo puede dar la dueña

- [ ] Quién responde: nombre legal, NIF, domicilio y correos. Van en `web/src/textos/legal.ts` (todos los huecos entre corchetes) y, los
  dos primeros datos que ve quien pregunta, en `responsable` y `contacto` de `despliegue/servidores.json`. Sin esto no se puede crear
  la red pública, ni publicar la página, ni hacer una versión pública: los guiones se niegan. Después de cambiarlos hay que hacer otra vez la
  página, `(cd web && node construir.mjs)`, y guardar también `web/dist`.
- [ ] El repositorio de GitHub, público, y esta carpeta apuntando a él (`git remote -v`). Los servidores leen de ahí sus órdenes sin
  contraseña, y esa dirección queda fija al crear cada máquina.
- [ ] En los ajustes del repositorio en GitHub: en «Pages», publicar con «GitHub Actions»; en «Environments», `github-pages`, permitir también
  las etiquetas `v*`. Si solo admite la rama principal, la página no se pone al día al publicar una versión.
- [ ] Una cartera nueva que pague, en `$RED_SECRETOS/desplegador`, con ETH en Arbitrum One. Cuánto: los pasos 6 y 8 lo dicen antes de gastar.
- [ ] Tres sitios distintos donde guardar claves (por ejemplo dos memorias USB en dos casas y este ordenador).
- [ ] Una cuenta en cada empresa de `servidores.json`, ya activa y **sin topes que estorben, una semana antes**. Las nuevas los traen y no avisan: Akamai revisa la cuenta y puede tardar días; DigitalOcean deja un
  solo equipo; Vultr no deja pasar de cierta cantidad al mes entre todas las máquinas encendidas («You have reached the maximum monthly fee limit for this account»). Se comprueba creando de verdad una máquina de
  cada tamaño y borrándola: cuesta céntimos. Si no deja, se pide la ampliación en la página de la empresa («request a limit increase»), que puede tardar dos días o más.
  Si pasa el mismo día, no se ha creado nada a medias: se cambian `empresa`, `region`, `plan` e `imagen` de ese servidor en `servidores.json` por los de otra empresa y se repite `encender`, que sigue por los que falten.
  Cada servidor tiene que quedarse en una empresa distinta.
- [ ] De las empresas que se manejan con órdenes, su clave:
  - **Vultr:** su nombre, arriba a la derecha → «Manage User» → «API Access» → «Enable API Access». Más abajo, en «Access Control List», se apunta la dirección del ordenador desde el que se dan las órdenes
    (con `/32`): desde otra no la aceptan. **Esa clave vale para toda la cuenta:** quien la tenga puede crear, borrar y gastar. Al acabar se quita la dirección de esa lista o se pulsa «Disable API Access»; para volver a
    crear, apagar o borrar un servidor se vuelve a abrir. Los servidores ya creados no la necesitan.
  - **Akamai:** su nombre → «API Tokens» → «Create a Personal Access Token», solo con «Linodes: Read/Write» y que caduque pronto.
  - Cada clave se guarda en `$RED_SECRETOS/clave-vultr` y `$RED_SECRETOS/clave-linode`, o la pone el programa desde el que se dan las órdenes. Nunca en el repositorio ni en una conversación.
- [ ] Su código de copia, en `codigo_copia` de `despliegue/servidores.json`. Con él cierra cada servidor la copia de las llaves de sus puestos, y
  solo la abren sus 12 palabras. No es secreto, pero tiene que estar antes de crear la primera máquina (paso 4): sin él no se crean, y no
  se puede añadir ni cambiar después. Cómo sacarlo, en su ordenador y con el programa de la candidata (paso 3):
  1. Mejor una cartera solo para esto, con contraseña, que no tenga monedas ni se use para nada más: `red cartera crear --datos copia`.
  2. Apuntar en papel las 12 palabras: `red cartera exportar --datos copia`. Dos papeles, en dos sitios.
  3. El código: `red cartera codigo-copia --datos copia`. Se manda tal cual.
  4. Cuando la copia esté probada (paso 5), borrar la carpeta `copia`: las palabras quedan solo en papel.
- [ ] Si hay dominio propio, ver «Dominio propio» al final. No hace falta para empezar.

Y lo que tiene que estar en el repositorio: las campañas y los bancos de ejercicios que nombra `servidores.json` (`campanas` y `bancos`). Sin ellos no
se crean los contratos.

## 2. Las seis claves

Tres para dar órdenes a los servidores (K1, K2, K3). Una máquina nace con las tres y ya no se pueden cambiar, así que van antes que nada:

```bash
python3 despliegue/ensayo.py claves
```

Tres para avisar de versiones nuevas (V1, V2, V3). Van dentro del programa que instala la gente y tampoco se pueden cambiar después:

```bash
mkdir -m 700 -p "$RED_SECRETOS/version"
go run ./herramientas/firmar crear "$RED_SECRETOS/version/v1.hex"
go run ./herramientas/firmar crear "$RED_SECRETOS/version/v2.hex"
go run ./herramientas/firmar crear "$RED_SECRETOS/version/v3.hex"
```

`claves` dice también si falta aquí alguna parte privada: con una sola perdida, `encender` se niega, porque una máquina obedece para siempre a las tres con las que nace.

Cada orden de estas últimas escribe solo la parte pública (64 cifras). Las tres se copian en `claves` de `herramientas/versiones.json`. En `fuentes` va la
dirección de los avisos, `https://raw.githubusercontent.com/CUENTA/REPOSITORIO/ordenes/version-firmada.json`, y en `contacto` un correo.
Los ficheros `.hex` son las partes privadas: nunca entran en el repositorio.

### Una caja con las claves, para que no se pierdan

Las claves viven en un solo ordenador, y puede perderse. Con el código de la dueña se cierran en una caja que solo abren sus 12 palabras. Se le manda y se guarda además
en otro sitio. Se repite cada vez que cambie algo de `RED_SECRETOS`, y siempre justo después de crear la red. Las claves de reserva se llaman todas igual (`claves.json`), y en la caja no caben dos con el mismo nombre:
se copian antes con otro.

```bash
for n in 1 2 3; do cp "$RED_SECRETOS/reservas/contesta-$n/claves.json" "$RED_SECRETOS/reservas/contesta-$n.json"; done
go run ./herramientas/caja cerrar "$(python3 -c 'import json;print(json.load(open("despliegue/servidores.json"))["codigo_copia"])')" caja-FECHA.json "$RED_SECRETOS"/*.hex "$RED_SECRETOS"/version/*.hex "$RED_SECRETOS"/desplegador "$RED_SECRETOS"/reservas/contesta-*.json
go run ./herramientas/caja abrir caja-FECHA.json ~/claves      # pide las 12 palabras y deja los ficheros en esa carpeta nueva; nunca dentro del repositorio
```

## 3. Una versión candidata para los servidores

La página que enseñan los servidores va dentro de su programa. Por eso los textos legales tienen que estar ya completos y guardados: si no, el
paso 8 se niega y hay que hacer otra candidata.

En la página del repositorio público, con `main` ya al día: «Releases», «Draft a new release», en «Choose a tag» escribir `v0.1.0-rc1` y pulsar «Create new tag», mirar que «Target» diga `main`, marcar «Set as a pre-release» y
«Publish release». También vale `git tag v0.1.0-rc1 && git push origin v0.1.0-rc1`. GitHub la construye en unos 40 minutos, añade los ficheros y publica `SHA256SUMS`. Al llevar guion, la página no la ofrece a nadie. Cuando termine:

```bash
python3 despliegue/ensayo.py version v0.1.0-rc1
```

Bien si escribe el resumen del programa y `servidores.json` tiene `programa`, `ordenes` y tres claves en `llaves`.

## 4. Encender los servidores

```bash
python3 despliegue/ensayo.py encender
```

Crea los que falten (se niega con menos de tres claves distintas o sin código de copia) y espera a que los tres contesten con el sello de su
código de un solo uso. Las claves privadas de cada máquina nacen en ella y no salen, salvo la copia cerrada de las de sus puestos. Bien si escribe
tres veces «contesta».

Si una máquina sale mal aquí o en el paso 5, se borra y se repiten los dos pasos: `python3 despliegue/nube.py borrar b`. Los guiones se olvidan de
las claves de la borrada. Una vez creados los contratos ya no se hace así: ver «Si se pierde un servidor».

**Con un servidor de OVH** (`"empresa": "ovh"`) antes hay tres pasos a mano, porque sus servidores no se crean con una orden:

1. `python3 despliegue/nube.py crear a` escribe una línea larga. Lleva un código de un solo uso: no se publica.
2. La dueña compra el servidor (Kimsufi KS-5 con 64 GB, que hoy solo queda en Fráncfort: la página trae marcados 32) con Ubuntu 24.04, entra con `ssh ubuntu@DIRECCIÓN` y la contraseña que le llega por correo, pega la línea y espera a leer «HECHO». Si lee «NO HA SALIDO BIEN», manda lo que diga la orden que sale ahí al lado.
   Después ya no se puede entrar: la máquina cierra la entrada remota, como las demás.
3. `python3 despliegue/nube.py ip a DIRECCIÓN`. Y se sigue con `ensayo.py encender`, que crea las otras dos.

Para reiniciarlo, `ensayo.py reiniciar` escribe «Pulsa ahora «Reiniciar»…» y espera hasta media hora a que ella lo pulse en la página de OVH; después mira desde fuera que se apaga y vuelve.

## 5. Reiniciar cada uno y mirar desde fuera

```bash
python3 despliegue/ensayo.py reiniciar
```

Los apaga del todo, los enciende y comprueba desde fuera que vuelven. Aquí se descubre un cortafuegos o un servicio mal puestos: al
encender por primera vez no se notan. La red pública no se puede crear sin este paso.

### La copia de las llaves de los puestos

Hasta el primer pago, unos 40 días, nadie de fuera puede ocupar un puesto que calla. Si en ese tiempo se perdieran dos servidores sin tener copia,
quedarían tres llaves de las seis que hacen falta y no se pagaría nunca.

```bash
python3 despliegue/ensayo.py copia-llaves
```

Junta en un fichero, `copia-llaves-FECHA.json`, las llaves de los nueve puestos cerradas para el código de la dueña. No lo guarda si falta un
puesto, si alguno se repite, si no son las direcciones que enseñan los servidores o si es para otro código. No es para publicar: quien
tuviera las 12 palabras solo necesitaría ese fichero. Se le manda a la dueña y ella, en su ordenador:

```bash
red silla copia ver copia-llaves-FECHA.json       # los nueve puestos y su propio código
red silla copia probar copia-llaves-FECHA.json    # pide las 12 palabras del papel, que no se ven al escribirlas
```

- [ ] `probar` dice que sus palabras abren las nueve llaves. **Sin esto no se crean los contratos**: que la copia se abre de verdad solo lo puede
  saber ella. Los guiones solo comprueban que existe y que es la de los nueve puestos.
- [ ] La huella que ve ella (dieciséis letras y números) es la misma que escribe `ensayo.py contratos` antes de crear nada.
- [ ] El fichero está guardado en dos sitios distintos, y las palabras, en papel, en otro.

Si después se vuelve a hacer una máquina antes de crear los contratos, esa copia ya no sirve: se repite esto. `contratos` se niega con una vieja.

### Más árbitros, si los hay

Un ordenador con tarjeta gráfica de alguien de confianza puede comprobar trabajos sin ser un servidor ([ser-arbitro.md](../docs/ser-arbitro.md)). Esa persona
ejecuta `red arbitro`, que le enseña su dirección pública, y se pone en `arbitros_de_fuera` de `servidores.json` **antes** de crear la red. Va en `red.json`, y los
nueve puestos tienen que llevar la misma lista: añadir a alguien más tarde pide cambiar de versión a los nueve a la vez. Si tres llevan otra, paran cuentas buenas
y no se paga a nadie hasta que ocho lleven la misma. No se pierde nada: en cuanto coinciden, esa semana se paga.

Hoy no hay ninguna puesta: `arbitros_de_fuera` está vacío y el único árbitro es el del servidor `a`. Si se quiere una reserva de la empresa, hay que hacer su clave y apuntar su dirección **antes** de crear la red.

### Más ordenadores que contesten, para cuando haga falta

La web contesta con el servidor que lleva la IA, a una persona cada vez. Para añadir manos después sin publicar otra versión, sus claves tienen que estar en la
lista **antes** de crear la red. Hay tres hechas, en
`$RED_SECRETOS/reservas/contesta-1` a `-3`. Por cada una más:

```bash
red contesta --clave --datos "$RED_SECRETOS/reservas/contesta-1"      # escribe su parte pública
```

Se copia en `contestadores_de_reserva` de `servidores.json`, con `"pais": "EU"` si no se sabe dónde estará. El día que haga falta se lleva esa carpeta a un ordenador de la
empresa, mejor con tarjeta gráfica, y se ejecuta `red contesta --datos CARPETA`. No hay que abrir puertos. Quien lleve ese ordenador podrá leer las preguntas: no
se pone en máquinas de particulares.

## 6. Prueba cerrada, solo con nuestras carteras

Primero, sin servidores: `pruebas/ensayo_real.py` hace todo el camino de la moneda en la cadena de verdad con procesos de un ordenador (PASOS, apartado 8).
Aquí se repite con los servidores y con la IA de verdad.

Crea en la cadena de verdad la moneda «PRUEBA CERRADA SIN VALOR» (PRUEBA). Nace cerrada, como la definitiva, para probar el candado y, una vez
abierta, envíos reales entre carteras nuestras. Un día del contrato dura un minuto (`dia_prueba_cerrada` en `servidores.json`): se cobra a los 40. Se paga también por enseñar, con las mismas
carreras que en la definitiva y una meta pequeña (`meta_ensenar_prueba_cerrada`; con 0, ningún puesto abre carreras). Se queda ahí para siempre. Antes, poner en `cuentas_admitidas` de `servidores.json` las cuentas de cobro que van a entrar: las
demás no podrán apuntarse.

```bash
python3 despliegue/ensayo.py comisiones ensayo-cerrado        # dice cuánto; con --si, lo reparte
python3 despliegue/ensayo.py contratos ensayo-cerrado         # dice cuánto; con --si, los crea
python3 despliegue/ensayo.py orden
python3 despliegue/ensayo.py mirar
```

`orden` la da de uno en uno, y al siguiente solo cuando el anterior ya contesta bien desde fuera. Tarda unos tres minutos. Si pasan más, no hay que cortarla ni repetirla: cuando un servidor no puede
preguntar a GitHub cuál es la última, lee una copia que puede ser de hace cinco minutos, y son tres órdenes seguidas. `mirar` termina con «todo bien» o con la lista
de avisos.

- [ ] Dos carteras nuestras ayudan y cobran. `red cartera enviar` se niega y dice desde cuándo se podrá.
- [ ] La cuenta de la empresa adelanta la apertura con `red moneda abrir`. Un segundo antes de su fecha (aquí el aviso dura siete minutos) sigue
  sin poderse enviar; después, `red cartera enviar` funciona. Repetir `red moneda abrir` no cambia nada.
- [ ] `red comprobar --epoca 0 --red …/red-ensayo-cerrado.json` en otra máquina da lo mismo que la cadena, y `pruebas/contable2.py` también.
- [ ] Averías a propósito (más abajo): la red las aguanta y terminan solas.
- [ ] No dejarla en marcha más de lo necesario: publica pagos cada siete minutos y gasta comisión. `comisiones` calcula para unas
  seis horas; si hace falta más, se repite la orden.

Su `red.json` no entra en ningún programa ni en la página: `construir.sh` y `fijar-red.mjs` se niegan. Pero no es secreto: los servidores lo leen
de la rama pública `ordenes`, con la lista de cuentas admitidas.

## 7. Comprobar las claves y separarlas, antes de tres días

Los tres primeros días basta una firma. Después hacen falta siempre dos de las tres.

```bash
python3 despliegue/ensayo.py orden --firman K2,K3
```

- [ ] Los servidores la han aplicado: K2 y K3 mandan sin K1.
- [ ] `k2.hex` y `k3.hex` se guardan cada una en un sitio distinto y se borran de `RED_SECRETOS`. Lo mismo con `v2.hex` y `v3.hex`.

Para dar una orden pasados los tres días se trae una de las dos, se da la orden y se vuelve a guardar.

## 8. La moneda definitiva

**No se puede corregir, parar ni borrar después.** Hace falta el permiso expreso de la dueña, dado ese mismo día y con el resumen delante. Nace cerrada: se gana, se
guarda y se gasta en la IA, pero no se envía. Se abre sola al año, o antes si la empresa lo anuncia con 7 días.

En `servidores.json`: `moneda` (nombre y símbolo), `cuenta_empresa`, `campanas.definitivo` y `bancos.definitivo`.

- [ ] `cuenta_empresa` es una **cartera de varias firmas** en Arbitrum One, por ejemplo Safe con 2 de 3. Se queda para siempre con el 10 % de la empresa. Con una
  llave normal, `red desplegar` se niega: si se robara o se perdiera, no habría forma de cambiarla.
- [ ] La prueba cerrada (paso 6) ha salido entera en la cadena de verdad y con estos mismos contratos: `pruebas/resultados/ensayo-real.json`.
- [ ] La dueña ha probado la copia de las llaves con sus 12 palabras y dice qué huella le sale.
- [ ] Con tres servidores hay tres puestos en cada uno: quien robara uno podría frenar los pagos. Antes del primer pago, hacia el día 40, hay que pasar a cinco
  (más abajo, «De tres servidores a cinco»).

```bash
python3 despliegue/ensayo.py contratos definitivo                          # dice lo que falta y lo que costaría
python3 despliegue/ensayo.py comisiones definitivo --cuentas 10            # lo de un año; con --si, lo reparte
python3 despliegue/ensayo.py contratos definitivo --huella 0a1b2c3d --frase "la que pide el paso anterior" --si
python3 despliegue/ensayo.py orden
python3 despliegue/ensayo.py mirar
```

- [ ] `mirar` dice «todo bien», y el código de los seis contratos se puede leer en Sourcify y en un explorador público.
- [ ] La página de los tres servidores se abre desde un móvil, también con la dirección numérica.
- [ ] Apuntado en un calendario: primer pago, hacia el día 40 (7 de trabajo, 30 de espera y 3 para frenarlo); ese día, `red comprobar --epoca 0`.

**Lo primero que se acaba en `b` y `c` es la memoria.** Con tres puestos, cada ordenador encendido todo el día pide unos 30 MB para hacer las cuentas de una semana: con 1 GB caben unos 20; con 2 GB, unos 45; con 4 GB, unos
110. Está medido con ordenadores normales, no con tarjetas gráficas. Uno que se enciende ocho horas cuenta como la tercera parte. El disco da para más. En qué se van sus GB, por servidor con tres puestos:

| Qué | Cuánto | Durante |
|---|---|---|
| Sistema, programa y su Python | 4 GB | siempre |
| Libre, para que los puestos no se paren | 5 GB, o la octava parte del disco | siempre |
| Cada ordenador que trabaja todo el día | 51 MB por semana: 17 por puesto, y cada puesto lleva los suyos | seis semanas, o diez si sobra sitio |
| Cada equipo que enseña sin parar | 355 MB por semana: 818 millones de fichas a 0,43 bytes, una copia para los tres puestos | dos semanas y media, o diez si sobra sitio |
| Los ejercicios y la cadena de cada carrera | 32 MB y unos 2 por equipo y semana | diez semanas |

Una puerta sin puestos guarda lo mismo mientras esté por cobrar, unas siete semanas: 2,5 GB por equipo que no pare, hasta la mitad de lo que tuviera libre al arrancar (`--registros`). Con 25 GB son unos cuatro equipos.

Con 25 GB: 25 − 4 − 5 − 6 (20 ordenadores) = 10 GB, que son unos 10 equipos sin parar. Con 50: 50 − 4 − 6 − 6 = 34 GB, unos 36. Con 80 GB, unos 67. **Antes de pasar de unos diez equipos hay que subir b y c** al tamaño siguiente (`g6-standard-1` y `vc2-1c-2gb`: 2 GB y 50 GB, unos 12 $ más al mes entre los dos, y subir `tope_mes`): si a dos servidores les falta sitio, no hay seis firmas y esa semana no se paga lo de enseñar. `mirar` avisa antes de que se llene.

### Cuando un servidor se queda corto

Se nota en `mirar`, a partir del 70 %, y en la página Estado, en los puestos de ese servidor: «hace falta más memoria» o «hace falta un disco mayor». Las dos cosas se arreglan igual. Se agranda con la red en marcha, primero uno
y, cuando vuelva a contestar, el otro:

```bash
python3 despliegue/nube.py agrandar c vc2-1c-2gb       # y después: agrandar b g6-standard-1
```

Está parado un rato y vuelve solo, con todo lo suyo, la misma dirección, y la memoria y el sitio nuevos ya en uso. Probado con tres servidores de Vultr (de 1 a 2 GB de memoria y de 25 a 55 GB de disco): entre 30 y 67 segundos sin
contestar. También sirve si el disco ya se ha llenado del todo, visto en una máquina virtual: sigue contestando, y al agrandarlo ocupa el sitio nuevo. En Akamai está sin probar: su documentación dice que copia la máquina
mientras sigue funcionando y la reinicia al acabar. No se puede volver a un plan menor. Si pasa de `tope_mes`, dice qué número hay que poner y no toca nada. El `a` no lo necesita: el KS-5 de OVH tiene 64 GB de memoria y dos
discos de 2 TB, uno copia del otro.

| Memoria y disco | Vultr (c) | Akamai (b) | Ordenadores encendidos sin parar, hasta el primer pago | El disco daría para |
|---|---|---|---|---|
| 1 GB y 25 GB | `vc2-1c-1gb`, 5 $ | `g6-nanode-1`, 5 $ | **20** | 42 |
| 2 GB y 50 GB | `vc2-1c-2gb` (55 GB), 10 $ | `g6-standard-1`, 12 $ | **45** | 140 |
| 4 GB y 80 GB | `vc2-2c-4gb`, 20 $ | `g6-standard-2`, 24 $ | **110** | 220 |
| 4 GB y 100 GB | `vhp-2c-4gb-intel`, 24 $ | no hay | **110** | 285 |
| 8 GB y 160 GB | `vc2-4c-8gb`, 40 $ | `g6-standard-4`, 48 $ | unos 230, calculado | 480 |

**Lo mejor es que `b` y `c` nazcan ya con el segundo escalón**, 2 GB de memoria y 50 GB de disco: así se ha hecho la última prueba. Son 12 $ más: 53,19 $ al mes entre los tres, sin impuestos. Antes de encenderlos, en
`servidores.json`: `"plan": "g6-standard-1"` en `b`, `"plan": "vc2-1c-2gb"` en `c` y `"tope_mes": 54`. Esto último lo decide quien paga.

Precios al mes y sin impuestos, leídos de las dos empresas el 31-12-2026. Lo de la memoria sale de medir las cuentas de una semana con 20, 60 y 120 ordenadores: 598, 1.839 y 3.656 MB. Lo del disco es una cuenta: 51 MB por
ordenador y semana hasta el día 40, dejando 4 GB sin usar; un equipo que enseña sin parar ocupa como tres ordenadores. Si `b` y `c` son de distinto tamaño, manda el menor.

## 9. El programa y la página, para todo el mundo

```bash
cp "$RED_SECRETOS/despliegue/red-definitivo.json" cmd/red/red.json
(cd web && node construir.mjs)
herramientas/construir.sh --version 0.1.0 --comprobar
```

Si dice «se puede hacer», se guarda el cambio y se publica la versión:

```bash
git add cmd/red/red.json herramientas/versiones.json despliegue/servidores.json web/src/textos/legal.ts web/dist
git commit -m "La red" && git push origin main
git tag v0.1.0 && git push origin v0.1.0
```

GitHub construye, publica y pone la página al día. Después se firma el aviso de versión con dos claves; quien ya tenga el programa lo verá:

```bash
gh release download v0.1.0 --pattern version.json --dir aviso
go run ./herramientas/firmar poner "$RED_SECRETOS/version/v1.hex" V1 aviso/version.json aviso/una.json
go run ./herramientas/firmar poner "$RED_SECRETOS/version/v2.hex" V2 aviso/una.json aviso/version-firmada.json
go run ./herramientas/firmar comprobar PÚBLICA1,PÚBLICA2,PÚBLICA3 aviso/version-firmada.json
R="$RED_SECRETOS/despliegue/rama"
cp aviso/version-firmada.json "$R/" && git -C "$R" add version-firmada.json && git -C "$R" commit -m "Aviso de la versión 0.1.0" && git -C "$R" push
```

El aviso vale 90 días: antes de que caduque se firma otro, aunque no haya versión nueva.

Esa misma ficha se propone también a los nueve puestos. Así la versión queda aprobada en la cadena, no caduca y la dan todas las puertas, también cuando
GitHub o nuestras claves falten ([los pasos para cualquiera](../docs/publicar-una-version.md)). Tarda 7 días y no estorba a lo anterior:

```bash
red silla accion redactar version --ficha aviso/version.json --motivo "Versión 0.1.0" \
  --direccion https://github.com/CUENTA/REPOSITORIO/releases/download/v0.1.0/version.json
python3 despliegue/ensayo.py orden --permitir accion-version.json
red silla accion enviar accion-version.json     # cuando «red silla accion ver» diga que la firman seis
```

- [ ] La página ofrece la 0.1.0 y ninguna candidata.
- [ ] En un ordenador limpio: instalar, abrir, preguntar y ver la página Estado con las tres entradas y los nueve puestos.

## Cada día

`python3 despliegue/ensayo.py mirar`. Avisa si algo no contesta desde fuera, si un servidor no ha aplicado la última orden, si a un puesto le
pasa algo, si el dinero de las comisiones no llega hasta el final o ya casi no queda para entregar pagos y recargas, y si la orden vigente está a
punto de caducar (90 días). También si en una red nadie lleva una carrera, y **si a un servidor se le acaba el disco o la memoria**: a partir del 70 % escribe «SE QUEDA SIN DISCO» o «SE QUEDA SIN MEMORIA» y la orden
exacta que lo arregla, para copiarla tal cual (`python3 despliegue/nube.py agrandar b …`). Hay que hacerlo ese día: con menos de 4 GB libres un puesto ya no admite a gente nueva, y con menos de 1, a nadie. Si el servidor ya no contesta, `mirar` se acuerda de lo último que le dijo y propone agrandarlo o reiniciarlo. La clave con la que se lo
pregunta nace sola en `$RED_SECRETOS/mirar.hex`; solo deja leer.

**Los parches de Ubuntu se ponen solos** cada mañana, entre las 6 y las 7 (hora UTC), cada servidor a un minuto distinto; el primer día, en la primera hora. Si tocan algo que usa el programa, lo vuelven a arrancar: unos
cinco segundos sin contestar, y en el que lleva la IA, lo que tarde en cargarla. Se ha visto en dos servidores de verdad y se ha medido en una máquina virtual. No se quita: sin parches sería peor, y los otros dos siguen.
Los del núcleo del sistema solo valen después de apagar y encender: una vez al mes, `nube.py reiniciar c`; otro día, `b`; y otro, `a`.

## Actualizar los servidores

Con la red en marcha y sin avisar a nadie. Primero la versión nueva tiene que estar publicada en GitHub (paso 3 o paso 9). Después:

```bash
python3 despliegue/ensayo.py mirar               # tiene que decir «todo bien». Con un servidor caído no se actualiza: primero se arregla
python3 despliegue/ensayo.py version v0.1.1      # la baja de GitHub, comprueba su suma y la apunta en servidores.json. Todavía no cambia nada
python3 despliegue/ensayo.py orden               # la firma con las claves que haya aquí y la da. Pasados tres días hacen falta dos: antes se trae K2 o K3 (paso 7)
python3 despliegue/ensayo.py mirar
```

La orden va **de uno en uno**: primero los que no contestan a personas (`b`, `c`) y `a` el último. Al siguiente no se le da hasta que el anterior contesta bien desde fuera con la versión nueva: así nunca hay dos parados, y
siempre quedan los seis puestos que hacen falta para firmar. Cada servidor mira una vez por minuto si hay orden nueva, baja el programa, comprueba que es el que dice la orden y solo entonces se reinicia. `orden` escribe los
segundos de cada uno.

Mientras tanto, para la gente: los trabajos se entregan a los otros puestos. Cuando le toca a `a`, la IA tarda un rato en cargarse y la carrera se para y sigue por el mismo paso.

Visto el 31-12-2026 con una red encendida en tres servidores alquilados y cuatro tarjetas gráficas enseñando: 3 minutos y 37 segundos en total. Desde que se le da la orden, 71 s en `b`, 85 s en `c` y 39 s en `a`; sin contestar,
entre 4 y 5 segundos cada uno. La IA volvió a los 36 segundos y la carrera, a los 4, por el mismo paso. Con `--permitir`, la misma orden dejó que los puestos aprobaran el programa nuevo para la gente: firmaron los nueve en menos de
medio minuto cada uno, se anunció, y acabado el aviso la hicieron solos los servidores. El programa de antes la bajó de las puertas, con los paquetes ya borrados de GitHub.

**Si la versión nueva no arranca** en un servidor, vuelve solo a la de antes, con todos sus ficheros, y no lo repite. `orden` se para ahí, dice en cuál ha sido y a los que faltan no se la da. Los que ya la llevaban bien siguen
con ella: conviven sin problema mientras se arregla, y para que todos vuelvan a la de antes se hace lo de «Volver atrás».

## Volver atrás

Cada orden tiene un número que solo sube. Para volver a una versión anterior se repite `version` con su etiqueta y se da otra `orden`. Un servidor
baja y comprueba todo antes de tocar nada. Si la versión no arranca, vuelve solo a la anterior con todos sus ficheros y no repite esa orden. Si se
apaga a mitad, al encenderse deshace lo que quedó a medias y vuelve a empezar.

El cuidador, que es quien obedece las órdenes, no se cambia con ellas: un fallo suyo solo se arregla creando la máquina de nuevo, como si se
hubiera perdido.

## Si se pierde un servidor

Con dos servidores la red sigue funcionando y pagando, pero sin margen: tienen justo las seis llaves que hacen falta. Con uno solo, los pagos esperan y
lo que se trabaje mientras tanto no cuenta; lo de antes no se pierde, porque lo guardan también los ordenadores que ayudan. Si falta uno, se arregla en
unos días. Si faltan dos, cuanto antes. Hasta entonces no se toca ningún otro servidor.

Si el que falta es `a`, además nadie del proyecto contesta, comprueba respuestas ni lleva la carrera: hasta que vuelva solo lo harán los servidores de otras personas, si los hay.
Ese es el que hay que rehacer primero.

En el ejemplo se ha perdido `b`, que lleva los puestos 2, 5 y 8 (`a`: 1, 4 y 7; `c`: 3, 6 y 9). Si son dos, el paso 4 se hace para cada uno y los
demás, una vez.

Hacen falta dos personas. **Quien ayuda** maneja los guiones. **La dueña** tiene el fichero de la copia y las 12 palabras, y las escribe solo en su
ordenador: ni en un chat, ni en un servidor, ni en el ordenador de quien ayuda. Quien las pida para «ayudar» quiere robarlas.

1. **Quien ayuda** comprueba que está perdido de verdad: `ensayo.py mirar` y la página de la empresa que lo alquila. Si solo está apagado, `nube.py
   encender b` y se acabó.
2. **Quien ayuda** borra lo que quede de él: `nube.py borrar b`. Dos servidores con la misma llave a la vez se estorban y pueden firmar cosas
   distintas: el viejo no puede volver. Entre que dejó de contestar y el paso 5 tiene que pasar una hora: el nuevo no recuerda lo último que firmó
   el viejo, y en ese tiempo caduca.
3. **Quien ayuda** crea el nuevo, sin llaves: `ensayo.py encender --recuperar`. Al final escribe un código para `b`. Se lo da a la dueña de un modo en
   el que se reconozcan, por ejemplo hablando: quien consiguiera poner ahí su código se quedaría con las tres llaves. Si es `a`, tarda unos minutos
   más en contestar: primero intenta entrar en la red como el de antes, no puede y vuelve solo a la espera.
4. **La dueña**, en su ordenador, con el programa instalado:

   ```bash
   red silla recuperar --copia copia-llaves-FECHA.json --puestos 2,5,8 --para CÓDIGO-DE-B
   ```

   Si dice que «este programa todavía no trae ninguna red» (en una prueba, o antes de publicar la versión), quien ayuda le manda también `red-PERFIL.json`, que no es
   secreto, y se añade a la orden `--red red-PERFIL.json`. Mira si el viejo contesta todavía y, si contesta, se niega. Pide las 12 palabras, que no se ven. Deja un fichero, `llaves-2-5-8.json`, que solo puede
   abrir el servidor nuevo: se manda a quien ayuda por donde sea.
5. **Quien ayuda** lo guarda como `$RED_SECRETOS/despliegue/llaves-b.json`, cambia la dirección de `b` donde se compró el dominio, si lo hay, y:

   ```bash
   python3 despliegue/ensayo.py comisiones PERFIL --si   # la cartera de comisiones del servidor nuevo está vacía
   python3 despliegue/ensayo.py contratos PERFIL         # ya existen: no crea nada, escribe la red con la dirección nueva
   python3 despliegue/ensayo.py orden                    # las llaves viajan aquí, cerradas
   python3 despliegue/ensayo.py mirar
   ```

- [ ] `mirar` dice «todo bien»: los puestos 2, 5 y 8 contestan en el servidor nuevo.
- [ ] La copia de siempre sigue valiendo: las llaves son las mismas. Se vuelve a guardar en sus dos sitios.

Lo demás de ese servidor no está en la copia y nace nuevo: su cartera de comisiones (lo que quedara dentro se pierde, es poco), su puerta, el equipo que
contesta y el árbitro. Si era `a`, el paso 5 pone los nuevos en la red, pero los programas ya instalados no los conocen hasta la versión siguiente: hay que
publicar una.

Si el servidor nuevo es un ordenador que se tiene delante, en lugar de `--para` se pone `--datos CARPETA`, la carpeta de datos de ese servidor, y se
vuelve a arrancar. Las palabras se escriben entonces en él: solo si es de la dueña y nadie más lo usa.

**Si se pierde el fichero**, los servidores siguen funcionando igual. Se vuelve a hacer con `ensayo.py copia-llaves` mientras estén los tres.

**Si se pierden las palabras, o alguien las ha visto**, avisar enseguida a quien ayuda. Sin ellas no hay copia; y quien las tenga junto con el fichero
podría aprobar pagos falsos. La copia no se puede volver a cerrar para otras palabras y la llave de un puesto no se cambia: hay que pasar los puestos a
servidores nuevos, que nacen con otras llaves y con el código de otra cartera. Se hace como en «De tres servidores a cinco», y tarda: siete días por puesto.

## Decisiones de los nueve puestos

Cambiar de modelo, cambiar quién ocupa un puesto y gastar del fondo común. Hacen falta seis puestos, se ve siete días antes y, en ese tiempo, tres pueden
pararlo. Los servidores firman solo lo que permite una orden, y **vetan solos, al día de verla, cualquier otra cosa**: así, quien robara las llaves de dos
servidores no podría cambiar nada mientras el tercero funcione.

1. Se escribe la decisión. No envía nada y explica lo que hará:

   ```bash
   red silla accion redactar puesto --red RED --numero 9 --entra 0x… --motivo "…" --dias 7 --salida puesto-9.json
   red silla accion redactar pago --red RED --a 0x… --monedas 1200,5 --motivo "…"
   red silla accion redactar vigencia --red RED --campana C --manifiesto M --banco B --motivo "…" \
       --direccion https://raw.githubusercontent.com/CUENTA/REPOSITORIO/ordenes/vigencias/1
   red silla accion redactar version --red RED --ficha dist/version.json --motivo "…" \
       --direccion https://…/version.json      # el programa nuevo para la gente, aprobado por los puestos: docs/publicar-una-version.md
   ```

   `RED` es `$RED_SECRETOS/despliegue/red-PERFIL.json`. Con esa `--direccion`, los ficheros de la vigencia los publica la propia orden. Para hacer dos trabajos a la vez con el mismo modelo:
   `--campana C1,C2 --banco B1,B2 --factor 1000,500`. Con ese `--factor`, los puntos del segundo valen la mitad. Lo aprobado no se puede borrar ni corregir: se arregla con otra vigencia.
   Para una versión, los paquetes y su ficha tienen que estar ya publicados: antes de firmar, cada servidor los baja y los comprueba, unos 240 MB. Su número tiene que ser más alto que el que tiene la gente, o su programa
   no la ofrecerá.
2. **La dueña lee la explicación y dice que sí.**
3. `ensayo.py orden --permitir puesto-9.json` (se puede repetir la opción). Sus puestos la comprueban y la firman en unos minutos.
4. `red silla accion ver puesto-9.json --red RED` dice quién ha firmado y, si alguno no, por qué.
5. Con seis firmas, `red silla accion enviar puesto-9.json --red RED --paga "$RED_SECRETOS/desplegador"`. Desde ahí cuentan los siete días.
6. Pasado el aviso, los servidores la hacen solos. Si no, `red silla accion ejecutar`.

**Cambiar de modelo.** En la moneda definitiva los puestos todavía no lo aprueban (`EnUso`, en `interno/vigencias/vigencias.go`): antes hay que haber hecho un cambio entre dos modelos de verdad,
con voluntarios en ordenadores distintos, en la prueba cerrada. Encenderlo pide solo una versión nueva para los nueve puestos. Nadie tiene que hacer nada el día del cambio: servidores, árbitros y voluntarios bajan el modelo nuevo en cuanto se aprueba y cambian solos. Antes de permitirla:

- Que el modelo quepa en los servidores que contestan y arbitran, y que en su disco haya sitio para los dos. El árbitro guarda el viejo 40 días.
- Que todos los servidores lleven ya una versión que sabe cambiar de modelo. Un voluntario con un programa anterior seguiría con el de antes y desde ese día no cobraría: hay que publicar la versión nueva con tiempo.
- Probar el modelo de verdad: que un portátil lo mueva y que dos ordenadores distintos saquen las mismas cuentas con los umbrales de su manifiesto (`spec/MOTOR.md`).

En el registro de cada servidor sale «la red va a usar otra IA: la bajo ya». Entonces la abre un momento, comprueba que calcula bien y vuelve a la de ahora. El día del cambio sale «la red usa ya otra IA». Si antes
sale «no funciona en este servidor» o «un trabajo que este programa no conoce», ese servidor no podrá contestar, o sus puestos no firmarán: hay que arreglarlo antes de esa fecha.

**Que lo aprendido pase a ser la IA de todos.** Es un cambio de modelo más, con el mismo aviso, y no pide preparar nada a mano: el modelo es el de siempre y se le suma un fichero de 38 MB.

1. La carrera tiene que tener su nota aprobada (`premios.nota preparar` y `redactar nota`), y la nota, decir que mejora lo que usa ahora la red.
2. Una orden lo prepara todo, y la puede dar cualquiera:

   ```bash
   red silla accion redactar mejora --red RED --carrera ID --motivo "…" --direccion https://…/mejoras/2 --salida mejora-2
   ```

   `ID` es el identificador de la carrera, la carpeta de una de sus mesas o la dirección de una mesa. Saca lo aprendido de las puertas o de una mesa, lo pasa al fichero del motor y escribe la ficha, la campaña, la
   vigencia y la acción. Si algo no cumple, lo dice en la línea «OJO».
3. Se publican los ficheros de `mejora-2/publicar`, con esos mismos nombres, en esa `--direccion`. Son 116 MB. Si es la de las órdenes (`…/ordenes/vigencias/2`), los publica la propia orden, como arriba. Sin
   `--direccion` se pone la primera puerta que conteste; si es de un servidor nuestro, basta con copiarlos en `DATOS/<diez primeras cifras del Liquidador>/ficheros` de ese servidor: en un minuto los da su puerta.
4. Desde ahí, los pasos 2 a 6 de arriba: `ensayo.py orden --permitir mejora-2/accion.json`, `ver`, `enviar`. Cada puesto vuelve a hacer el fichero del motor y no firma si cambia un solo byte, si no hay nota o si
   no mejora.

**Sin dar ninguna orden.** Los servidores hacen ellos solos los pasos 2 a 4 en cuanto se aprueba una nota buena, si se arrancan con `--mejoras-solas si`. En las pruebas viene encendido. **En la moneda definitiva viene
apagado, y encenderlo lo decide la dueña** (además de `EnUso`). Para apagarlo en una prueba, `--mejoras-solas no`.
Si tres puestos vetan una mejora, sola no vuelve, ni tampoco lo que se aprenda partiendo de ella: hay que permitirlo a mano. La carrera siguiente parte otra vez de lo que usa la red.

**Si se quiere una que no cumple** (por ejemplo, para probar sin haber hecho el examen): `ensayo.py orden --permitir mejora-2/accion.json --aunque-no-cumpla`. Quien firma con su cartera, `red silla accion firmar
--aunque-no-cumpla`. Todo el mundo contestará con eso: solo en pruebas.

**Volver atrás.** Se aprueba otra vigencia con la ficha y la campaña de antes: `redactar vigencia` con sus ficheros. Si la de antes llevaba otra cosa sumada, hace falta `--aunque-no-cumpla`, porque ninguna nota dice que
mejore a la de ahora.

Para parar una ya anunciada: `ensayo.py orden --vetar 0x…`. Si `mirar` avisa de «una acción que no conozco» y nadie la ha pedido, alguien tiene llaves de seis
puestos: hay que dejar que la veten y cambiar las llaves de los servidores robados.

Lo permitido va en todas las órdenes siguientes hasta que ya no se puede hacer. Está en `$RED_SECRETOS/despliegue/decisiones.json`: si se pierde ese fichero con una decisión
en marcha, hay que volver a permitirla antes de dar otra orden, o los servidores la vetarán.

## De tres servidores a cinco

Con tres puestos por servidor, quien robe uno puede frenar los pagos y nadie podría echarlo. Con dos como mucho, no. Se hace antes del primer pago, sin parar la red y con
**llaves nuevas**: las viejas dejan de valer, también para quien las hubiera copiado.

**Hay que empezar antes del día 15.** El contrato deja un solo cambio cada siete días: el primero, siete días después de anunciarlo, y los otros, a los 14 y a los 21. El primer pago
se firma hacia el día 37.

1. En `servidores.json` se añaden `d` y `e`, cada uno en una empresa distinta, con sus puestos: `a` 1 y 7, `b` 2 y 5, `c` 3 y 6, `d` 4 y 8, `e` 9 (en el fichero se cuentan desde 0). Se
   sube `tope_mes`. Así cada servidor lleva uno solo de los puestos que caducan más tarde (del 5 al 9): quien quisiera frenar la red más allá del año tendría que robar tres
   servidores, y no dos.
2. `ensayo.py encender`, `reiniciar`, `comisiones PERFIL --si` y `copia-llaves`. La dueña prueba la copia nueva: trae doce llaves, porque los puestos 4, 8 y 9 tienen la vieja y la nueva.
3. `ensayo.py contratos PERFIL`. No crea nada: escribe la red con las puertas nuevas y apunta las llaves nuevas como de la empresa. Sin esto, la página diría que esos puestos los ocupa otra gente.
4. Una decisión `puesto` para el 4, otra para el 8 y otra para el 9, como arriba. La cuenta que entra es la que dice `nube.py alta d` en `puestos`. Se permiten las tres en la misma orden y
   se envían el mismo día: el servidor nuevo acepta sus puestos él solo.
5. A los 21 días, `ensayo.py mirar`: los nueve contestan, cada uno en su servidor. No se borra ningún servidor viejo antes de que haya entregado todos sus puestos.
6. Se publica una versión con la red nueva (paso 9). Hasta entonces, `red silla ver` en los programas ya instalados dirá que esos tres puestos no son de la empresa.

## Si `mirar` dice que una semana tiene trabajo y no se consigue pagar

Tres puestos la vetan, o no se juntan seis firmas. Los demás siguen intentándolo y guardan los trabajos. Mientras dure no cierran ninguna semana vacía posterior:
contarían como pagadas y solo la mayoría del trabajo podría quitar el puesto a quien lo frena (`red silla rescate`, desde el día 548).

1. Mirar quién la veta: `red silla ver` y el registro de cada servidor. Si es un servidor nuestro averiado o con un programa viejo, se arregla y se paga sola.
2. Si es otra persona a propósito, se espera a que caduquen sus puestos y los pide quien haya ganado más. No hay que tocar nada.
3. Solo si se decide seguir sin pagar esas semanas, `"cerrar_vacias": true` en `servidores.json` y otra `orden`. Lo de esas semanas se pierde para siempre. Se quita en
   cuanto se ponga al día.

## Los puestos que queden libres

Un puesto queda libre si calla 60 días o si se le acaba el plazo (el primero, al año). Entonces lo puede pedir cualquiera que haya cobrado trabajando, y se lo
queda quien más haya trabajado de quienes lo pidan. Cada servidor los pide solo (`--pedir-sillas`), con las carteras que haya en la carpeta `carteras` de sus datos.

- [ ] Falta decidir qué cartera va ahí y cómo se lleva. Tiene que ser la de alguien del proyecto que ayude con su propio ordenador: las cuentas de los servidores no
  ganan nada y el contrato no les da ningún puesto. Y a un servidor no se puede entrar desde fuera a copiarla. Mientras no haya ninguna, el servidor lo dice al
  arrancar y no pide nada. Esa persona también puede hacerlo desde un servidor suyo: `red servidor --cartera CARPETA --pedir-sillas`.

## Averías a propósito

```bash
python3 despliegue/ensayo.py orden --simulacro b=parar:300
```

Tipos: `parar`, `sin-azar`, `azar-falso`, `azar-viejo`, `sin-cadena` y `cadena-mentirosa`, de hasta una hora. Empiezan a los tres minutos y terminan
solas, también si la máquina se reinicia a mitad: la hora de fin está escrita en su disco.

## Dominio propio

Un solo ajuste. En la empresa del dominio se crean `a.DOMINIO`, `b.DOMINIO` y `c.DOMINIO`, cada uno hacia la dirección de su servidor
(`python3 despliegue/nube.py estado`). Después se pone `"dominio": "DOMINIO"` en `servidores.json` y se repiten `contratos PERFIL` (no crea nada nuevo:
vuelve a escribir la red) y `orden`. Los nombres y las direcciones de antes siguen funcionando, así que los programas ya instalados no se quedan fuera.
