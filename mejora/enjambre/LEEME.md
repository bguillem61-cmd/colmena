# El enjambre

Varios equipos, en sitios distintos y unidos por internet normal, enseñan juntos un mismo **añadido** al modelo. Es el método de
`entrenar/grpo.py` (ocho respuestas propias a cada ejercicio: sube las que aciertan y baja las que fallan), repartido.

## Cómo funciona

- **La mesa** guarda el añadido, reparte ejercicios, junta lo que llega y da los pasos. No necesita tarjeta: solo Python y numpy.
- **Cada equipo** pide ejercicios, escribe las respuestas con su tarjeta, las corrige con un programa, calcula en qué dirección
  habría que cambiar el añadido y manda solo eso (30 MB). Mientras se envía, ya está con lo siguiente.
- **Manda el reloj.** Un paso se cierra cada minuto con lo que haya llegado. Nadie espera a nadie: el potente aporta más, el
  lento menos, y lo que llega uno, dos o tres pasos tarde todavía vale.
- **Se entra y se sale cuando se quiere.** Quien entra baja el añadido (122 MB) y empieza. Si uno se apaga de golpe, sus
  ejercicios se vuelven a repartir. Si se apaga la mesa, al volver sigue por donde iba y los equipos insisten hasta que vuelve.
- **Todos tienen el mismo añadido.** La mesa publica cada cambio redondeado a 8 bits; aplicarlo es una suma que sale igual, bit a
  bit, en cualquier procesador. Cada paso lleva la huella (sha256) y cada equipo la comprueba.

### Por qué juntar equipos cunde

Con más equipos no hay más pasos, sino pasos con más ejercicios. Si un paso lleva *k* veces más ejercicios que el de
referencia (16), la tasa se multiplica por raíz(*k*) y las dos memorias de Adam olvidan *k* veces más deprisa. Así un paso
grande vale, salvo ruido, por *k* pasos pequeños (Malladi y otros, 2022, arXiv 2205.10287). Hay una prueba con números al azar.

### Contra quien miente

- Todo lo que se aporta va firmado con la clave del equipo.
- Uno de cada diez aportes, sin avisar, lo rehace otro equipo **a partir de las respuestas entregadas**: vuelve a poner las
  notas, mira si esas fichas son las que salen con el azar público y repite el cálculo. No se repiten desde cero porque dos
  tarjetas distintas eligen de vez en cuando una ficha distinta, y desde ahí la respuesta entera cambia.
- Si no cuadra, un tercero desempata, y el que falla queda fuera. Con solo dos equipos no hay desempate: queda apuntado.
- Todo lo que aportó quien queda fuera **se deshace**: la mesa vuelve a dar los pasos sin ello y los demás reciben el añadido limpio como un
  cambio más. Con treinta pasos tarda menos de un minuto.
- Un aporte más grande de lo normal se recorta a tres veces la mediana; si pasa de seis y hay tres equipos o más, no cuenta. En
  los dos casos se repasa. En una carrera abierta, lo normal lo dicen solo los equipos a los que otro ya ha comprobado algo. Mientras no haya dos, se mide
  con lo de ese paso, a todos por igual, y lo que se sale se recorta pero cuenta: si no, quien llega el primero dejaría fuera a los demás.
- Con tres equipos o más, ninguno pesa más de la mitad de un paso.

Lo que hace cada uno (ejercicios, fichas escritas y aprendidas, repasos) queda en `diario.jsonl`; las respuestas, en `respuestas/`.

## Ponerlo en marcha

En las órdenes, `ENJAMBRE_INVITACION` es un secreto de 16 letras o más, el mismo para toda la carrera. No viaja nunca: cada
equipo saca de él su clave y firma. Hace falta para pedir trabajo, aportar y apagar. Leer los resultados es libre.

```sh
cd mejora
python -m enjambre.mesa crear --carpeta E --config BASE/config.json --manifiesto M --banco bolsa.jsonl --azar <64 hex> --minutos 45
python -m enjambre.mesa servir --carpeta E --puerto 8080
python -m enjambre.equipo --mesa http://IP:8080 --nombre a1 --modelo fichero.gguf        # en cada equipo; solo cambia el nombre
python -m enjambre.recoger --mesa http://IP:8080 --salida resultados                      # desde cualquier sitio; solo Python, sin secreto
```

Se practica con toda la bolsa menos los últimos 800 ejercicios, que quedan aparte (`apartados.jsonl`) para mirar cómo va sin gastar ningún
examen; con `--lista` se dicen uno a uno. Sin permiso (`--repetir si`) ninguno se practica dos veces. Todos los ajustes de `mesa crear` están
en `mesa.py`, con su valor normal.

Al acabar, `python -m enjambre.hechos E` cuenta lo que pasó a partir de los ficheros: si se paró, quién entró y salió, qué se perdió, si todos
acabaron con el mismo añadido y si lo apuntado a cada equipo coincide con lo que entregó.

### En máquinas alquiladas que solo aceptan una orden de arranque

```sh
python -m enjambre.paquete --manifiesto M --llama LLAMA_SRC --salida enjambre.tgz          # se niega si el manifiesto no es el fijado
python -m enjambre.paquete --solo-datos --meter bolsa.jsonl=B --salida datos.tgz
python -m enjambre.orden --papel mesa   --nombre a1 --paquete URL --sha SHA --datos URL --datos-sha SHA --hasta 2026-12-30T03:00 \
    --ajustes "--azar <64 hex> --minutos 45 --equipos-al-empezar 2" --despues 'python3 -m abierto.examen $COPIA --preguntas …'
python -m enjambre.orden --papel equipo --nombre a2 --paquete URL --sha SHA --hasta 2026-12-30T03:00 --mesa http://IP:PUERTO
python -m enjambre.orden --papel orden  --nombre t1 --paquete URL --sha SHA --datos … --hasta … --ajustes 'python3 -m abierto.carrera … --salida $SALIDA/x'
```

Cada una escribe la orden de arranque y las variables (con `--salida`, en un fichero JSON); falta añadir `ENJAMBRE_INVITACION`. Lo primero
que hace la máquina es poner en marcha el reloj que **la borra a la hora de `--hasta`**, pase lo que pase. Si algo falla, lo dice y se
borra a los dos minutos. Un equipo se borra al acabar. Una mesa espera a que se recojan los resultados: se borra al llegar la hora, o
antes si se recogen con `--acabar`, que sí necesita la invitación.

**Máquinas grandes** (`--papel grande`, con la imagen oficial de vLLM y una tarjeta de 96 GB). En vez de los ajustes de una carrera llevan una lista de órdenes:

```sh
python -m enjambre.paquete --solo-codigo --salida grande.tgz
python -m enjambre.orden --papel grande --nombre g1 --paquete URL --sha grande.tgz --hasta +120 --mandos DUEÑO/REPOSITORIO --salida g1.json \
    --ajustes '[{"nombre": "puerta1", "orden": "python3 -m enjambre.puerta1 --base /w/pesos --salida /w/r", "minutos": 110}]'
```

Antes de escribir la orden se mira que bash entienda la lista y que todo lo que pide vaya en el paquete. En la máquina, `arranque_grande.sh` abre lo primero la ventana (puerto 8080) y
después, a la vez, prueba la tarjeta, instala `requisitos-grande.txt` sin tocar nada de la imagen y baja los pesos (`pesos.py`, con las listas `pesos-*.json`). Si la tarjeta no
responde o la red va a menos de 150 Mb/s, lo dice y se borra a los tres minutos. La lista la lleva `capataz.py`: una orden detrás de otra, aunque alguna falle, cada una con su salida
en `/w/r/registros`. En el registro de la máquina escribe cada 25 segundos cómo va; todo empieza por `GRANDE:`. Al acabar, la ventana sigue abierta hasta la hora de borrarse.

A una máquina encendida se le puede mandar otra orden, y código nuevo, sin alquilar otra: mira cada 15 segundos la rama `mandos` de ese repositorio y solo hace lo que va firmado con la
invitación de la carrera (`mandos.py` cuenta cómo). Los registros y la rama son públicos: ninguna orden debe escribir la invitación, y por eso no hay que usar `env` a secas.

Las órdenes de la comparación entera las hace `enjambre.plan`; están contadas en `PLAN.md`. En vez de los ajustes de una carrera se le puede
dar a la máquina una lista (`turnos.py`): carreras suyas, carreras de otra en las que ayuda, exámenes y cualquier otro trabajo, uno detrás de
otro. Así se prepara una sola vez y no se queda parada. Con
`--sin-modelo`, una orden cualquiera corre en cualquier imagen que traiga bash y Python 3.12, sin bajar el modelo ni instalar nada.

Sin `--paquete` o sin `--datos`, la máquina abre su puerto y espera a que se los suban con `enjambre.recoger --subir`, también con la
invitación. Un equipo que se une a una mesa se baja el código de ella. En todos los casos se comprueba el sha256.

En el registro, la línea `MESA http://IP:PUERTO` dice la dirección que hay que dar a los demás equipos. Al acabar, unas líneas
`RESUMEN i/n …` llevan lo importante comprimido, por si falla la recogida: `python -m enjambre.resumen leer registro.txt`. La imagen
`pytorch/pytorch:2.14.1-cuda13.0-cudnn9-runtime` necesita un controlador de NVIDIA **580 o más nuevo** (CUDA 13).

La primera máquina conviene que solo mida: `--papel orden --ajustes 'python3 -m enjambre.primera --bolsa $DATOS/bolsa.jsonl --minutos 11'`.
En unos diez minutos de tarjeta dice cuánto tarda en estar lista, las fichas por segundo escribiendo (con 64, 128 y 256 filas) y
aprendiendo, la memoria que usa, cómo va una carrera corta y si el añadido cambia lo que contesta el modelo.

## En un PC de casa: el modelo grande en 4 bits

Con `formato = q4`, un ordenador con una tarjeta de 24 GB enseña al modelo grande (`aprender_pc.py`): escribe con llama.cpp y aprende con Unsloth, por
turnos y con el mismo fichero de 22 GB que usa la gente. Medido el 30 y el 31 de diciembre de 2026 en máquinas alquiladas; los números enteros están en
`medidas_pc.json`.

| Tarjeta | Escribe | Aprende | Ejercicios por hora |
|---|---|---|---|
| RTX 5090, 32 GB | 1.470 fichas/s | 4.100 a 4.700 fichas/s | unos 550 |
| RTX 3090, 24 GB | 460 a 575 fichas/s | 1.300 a 1.500 fichas/s | 160 a 200 |
| RTX 3060, 12 GB (apagado) | 48 fichas/s | 265 a 400 fichas/s | unos 19 |

**¿Le sale lo mismo a otra tarjeta?** Un aporte se da por bueno si otra lo rehace y se parece (coseno de 0,7 o más; 1 es idéntico).

| Qué se comparó | Coseno | Tamaño | Notas iguales |
|---|---|---|---|
| 7 aportes honrados entre la 5090 y la 3090, en los dos sentidos | 0,959 a 0,982 | 0,986 a 1,009 | todas |
| Los 7 repasos de la carrera de abajo | 0,954 a 0,967 | | |
| 2 de esos aportes, rehechos en la 3060 | 0,975 y 0,977 | 0,991 y 1,001 | todas |
| Uno inventado (`mentiroso.py`) | no llega a mirarse | | la mitad |

**Fichas lejanas.** El coseno no basta: quien escriba sin lo aprendido saca 0,952. Por eso se mira también, ficha a ficha, si lo escrito está lejos de lo
que saldría con el azar público. De cada 10.000 fichas quedan lejos:

| Honrados (12 aportes, 860.000 fichas) | A temperatura 0,6 | Sin lo aprendido | Con Qwen3.5-4B | Inventado |
|---|---|---|---|---|
| 0 a 4 | 11 a 14 | 107 | 442 | 1.095 |

El tope son unas 32. **Escribir a menos temperatura no se descubre**: queda por debajo.

**Una carrera de 40 minutos** entre la 5090 y la 3090, desde el modelo de partida: 18 pasos y 491 ejercicios. En 400 ejercicios de la misma clase que la
carrera no repartió, pasa de 194 bien a 297: **+25,8 puntos, con un margen de ±5,3**. Los dos equipos acabaron con el mismo añadido. No es un examen
aparte: las preguntas son de los mismos tipos que se practican.

**Tarjetas de 12 GB: apagado.** El camino está hecho (`abrir_pc.py`: los especialistas pasan por la tarjeta capa a capa) y en una RTX 3060 hizo un aporte
de 2 ejercicios en 378 segundos. Es diez veces más lento que una 3090, y con el programa instalado no se ha probado. Se enciende con `conChicas` en
`interno/ensenar/puede.go`.

## Carreras abiertas: cualquiera entra y cualquiera releva a la mesa

Lo de arriba tiene dueño: quien da la invitación y quien lleva la mesa. Una carrera abierta no. Nadie da permiso para entrar, cualquiera puede poner una mesa que la siga, y si la que manda
se apaga o hace trampas los equipos eligen a otra y continúan. Una mesa nuestra puede empezarla; después no hace más falta que cualquier otra.

```sh
python -m enjambre.cuentas mia.clave                                       # crea una clave y dice la cuenta; en ella se cobra. No se da a nadie
python -m enjambre.mesa crear  --cuenta mia.clave --relevo '{"azar": "drand"}' --carpeta E --config … --manifiesto M --banco … --azar <64 hex> --minutos 45
python -m enjambre.mesa servir --cuenta mia.clave --carpeta E --puerto 8080 --url http://MI-IP:8080

python -m enjambre.mesa seguir --de http://UNA-MESA:8080 --carpeta E --cuenta otra.clave --puerto 8080 --url http://MI-IP:8080     # cualquiera
python -m enjambre.equipo --cuenta otra.clave --mesa http://CUALQUIER-MESA:8080 --modelo fichero.gguf                              # cualquiera

python -m enjambre.cadena comprobar E --vocabulario MODELO.gguf            # cualquiera: con solo los registros, la cadena entera y todas las notas

python -m enjambre.ensayo_relevo                                           # el apagón entero, con procesos de verdad, en minuto y medio
python -m enjambre.ensayo_relevo --partida                                 # la red se parte en dos y se vuelve a unir
```

Quien tenga equipo y mesa conviene que use la misma cuenta en los dos: su mesa va delante a la hora de relevar, y de ella no tiene que comprobar nada. Una mesa que sigue no necesita tarjeta:
Python, numpy y sitio para los aportes.

- **Sin `--cuenta`**, la clave de una mesa nace en `~/.colmena/claves`, nunca junto a los resultados. Con `--firma-por N` no hay clave: las firmas se le piden por un socket al programa que la guarda, y
  si se cierra se acaba (código 3). Con `--estado-por N` va contando cómo va, una línea JSON por suceso (`cuentas.CuentaPor` y `estado.py`). Con SIGTERM, un equipo entrega lo hecho y sale con 0.
  `--descanso S` lo para S segundos entre lotes. De los `extras` de la mesa no hace caso: con ellos podría hacerle parecer un tramposo.
- **`mesa crear --anadido F.safetensors`**: la carrera sigue desde lo ya aprendido, y no de cero. Su sha256 queda en `mesa.json`, en `parte_de`.

**En máquinas alquiladas** (`--papel grande`), como una orden más de la lista. La mesa va en el puerto 8090 y saca sola su dirección de fuera; la clave, fuera de `/w/r`, que se publica (si no, no arranca):

```sh
python3 -m enjambre.mesa crear  --cuenta /w/mia.clave --relevo '{}' --carpeta /w/r/e …los ajustes de siempre…  &&  python3 -m enjambre.mesa servir --cuenta /w/mia.clave --carpeta /w/r/e --puerto 8090
python3 -m enjambre.mesa seguir --de http://IP:PUERTO --cuenta /w/mia.clave --carpeta /w/r/e --puerto 8090        # en otra máquina
python3 -m enjambre.equipo --mesa http://IP:PUERTO --cuenta /w/mia.clave --base /w/pesos …las opciones de siempre…  # en todas
```

**Cómo funciona**

- **La cadena de pasos** (`cadena.py`, en `apuntes.jsonl`). Cada paso cerrado es un apunte firmado por la mesa que manda: qué aportes entran y con cuánto peso, qué dijeron los repasos, el
  resumen del cambio y la huella. Lleva el sha256 del anterior: no se puede quitar ni cambiar ninguno sin que se note. De cada aporte dice cuántos ejercicios enseñan algo (`utiles`) y el resumen de
  sus respuestas (`resp`): por eso basta con los registros para comprobar una carrera (`registros.py`).
- **Las mesas que siguen** (`relevo.py`) copian cada apunte con los aportes, tal como los firmó cada equipo, y **rehacen el paso**. El cambio publicado se aplica exacto, y por eso la huella es la
  misma en todas. Lo rehecho no se pide igual bit a bit, porque cada procesador redondea a su manera; el margen, y por qué no cuela una trampa, está al principio de `relevo.py`.
- **El relevo** (`equipo_cuenta.py`). Si la que manda calla (`calla`, 30 s), cada equipo vota a otra con su firma. El orden sale del azar público, posterior al último paso, y van delante las
  mesas de cuentas con trabajo comprobado. El voto pesa los ejercicios de los últimos 30 pasos que enseñan algo, y como mucho diez veces lo que otros le han comprobado a esa cuenta. Con más de la mitad,
  toma el mando. Si con el apagón se ha ido más de la mitad, tras la espera larga (`espera_larga`, 5 minutos, y nunca menos de lo que duran tres pasos) valen los que quedan; y si no queda nadie con
  trabajo comprobado, al doble de esa espera, quien haya hecho algo. Ese silencio no lo dice quien vota: es el que hay en la cadena, por las horas firmadas, y quien siga oyendo a la que manda no sigue
  un relevo así; tampoco ella, si seguía en marcha. En los primeros diez pasos de una carrera no hay otro: ahí la mayoría la junta cualquiera con unas cuentas. Y antes de que nadie tenga nada
  comprobado, que son dos o tres pasos, no vota nadie: si la mesa que abre se apaga entonces, se abre otra carrera. Tampoco si trabaja uno solo, que no tiene quien le compruebe lo suyo.
- **Lo firmado no se copia.** Lo que firma un equipo de cada aporte lleva el apunte que abrió su paso (`Cadena.lo_firmado`), y de cada repaso, el que abrió el paso en el que lo hace: en otra rama ese
  apunte no está. Sin eso, una mesa sin trabajo metía en la suya lo de los demás, y parecía que seguían con ella. Lo hecho en el paso en que se separan sí vale en las dos, que un relevo no lo tira. Las
  carreras de antes, sin `final` en sus ajustes, firman solo el aporte.
- **Un repaso cuenta desde que se abrió el paso en que se hizo**, no desde que alguien lo apunta: no lleva hora, y su firma solo prueba que quien lo hizo había visto abrirse ese paso (`cadena._actos`). Si
  no, una mesa a la que acaban de quitar el mando iría metiendo los que le dieron antes del voto, y parecería que quienes votaron siguen con ella.
- **Casi nada se pierde.** Cada equipo guarda sus aportes hasta verlos en la cadena, y los manda otra vez a la mesa nueva; cada uno cuenta una vez, por su sha256. Lo que sí se pierde es lo que un equipo haga por su
  cuenta con un paso que no llegó a copiar nadie: si la mesa se apaga justo después de cerrarlo, ese paso se va con ella. Los huecos los firma la mesa que los
  reparte, así que valen también para la siguiente. Y la que manda no reparte trabajo de un paso nuevo hasta que otra mesa tiene el anterior. Cada aporte dice con qué añadido se hizo (`con`): si la
  mesa nueva rehízo ese paso, no se admite. Se pierde ese lote, y no se echa a nadie porque al repasarlo no cuadre.
- **Dos ramas** (la red se partió, o vuelve una mesa vieja). Pierde la que le quita el mando a la mesa que había, con menos de la mitad del trabajo, si en la otra se ve que esa mesa seguía cerrando
  pasos, o que acabó la carrera. Si no, gana la que votó más de la mitad del trabajo que había al separarse; si ninguna, aquella donde ese trabajo ha seguido más tiempo. Solo cuentan las cuentas a las que ya se les había
  comprobado algo antes de separarse; nada de lo que cuente una rama de sí misma después (mandatos, pasos, ejercicios), ni los aportes que salen en las dos, que cualquiera los copia. El
  tiempo se para cuando la carrera acaba o tenía que haber acabado, y pasada esa hora no hay relevos. En un empate va el primer apunte de menor sha256: da igual cuál, pero la misma en todas partes. La
  otra se pasa sola. Lo que hizo a solas la mitad pequeña se pierde, y se dice.
  Lo mismo deciden los puestos que pagan (`premios/ramas.py`), y ninguno deja sola la suya si hace más de 30 apuntes que se separaron.
- **Los repasos los sortea el azar que sale después** de cerrar el paso (15 s después, `margen`), y también quién los hace: la mesa no elige ni los ofrece, cada equipo mira en la cadena los suyos. Vale el
  del primero del sorteo; a los dos pasos, también el del segundo. Si uno no cuadra, quién desempata sale de otro sorteo, y nadie queda fuera con un solo voto en contra. Le toca a uno
  de cada dos a suertes, y siempre a lo primero de una cuenta y al que haría que lo suyo sin repasar pasara de lo repasado y bueno (`relevo.sin_repasar`), contado en las fichas que enseñan: es lo que se paga.
  Esas fichas las cuenta la mesa en lo que escribió el equipo, van en el apunte (`fichas`), y las demás mesas y quien paga las cuentan otra vez.
- **Al final solo se repasa.** En los tres últimos pasos de una carrera con hora de acabar (`relevo.hasta` o `minutos`) no entra ningún aporte nuevo: ni la mesa los reparte ni un apunte que los lleve vale
  (`Cadena.solo_repasos`). Lo que entrara entonces no daría tiempo a repasarlo, y lo que nadie ha podido repasar no se paga ([premios](../premios/LEEME.md), «La semana»). Cada equipo sabe cuánto le queda para que lo
  suyo valga (`Cadena.para_trabajar`), y no empieza lo que no llegaría a tiempo. Y los pasos siguen corriendo, aunque no llegue trabajo, mientras quede algo por sortear o repasar.
- **Recién llegados.** Lo primero que hace una cuenta sin historia lo rehace otro equipo antes de que pese. Hay un tope de cuentas nuevas por paso: ocho al empezar y, desde
  16 cuentas con historia, la mitad de las que haya. Es una cola por orden de llegada, no una puerta cerrada: cada red tiene dos sitios asegurados y, de lo que las demás no pidan, puede coger hasta la mitad,
  que detrás de una dirección puede haber una universidad. El sitio dura mientras el equipo avise de que sigue ahí. Quien en tres
  pasos no entrega nada pierde el sitio y vuelve detrás de los demás, y de ejercicios a medias solo puede tener unos pocos: pedir no cuesta, pero tampoco da nada.
- **La mesa que hace trampas.** Lo que ha firmado es prueba por sí solo: dos apuntes para el mismo paso, o el recibo de un aporte que no apunta. Si lo que pasa es que un paso no cuadra, las que siguen se
  paran ahí y lo dicen, y cada equipo rehace la carrera hasta ese paso con una mesa propia antes de votar: no se cuentan quejas, que inventarse cuentas es gratis. Y si no admite algo de alguien, ese se
  lo deja a tres mesas, que se lo llevan ellas; si la cadena no da un motivo para el «no», lo han visto ellas mismas. Decir que ya lo tenía, sin recibo y sin que salga en la cadena, es decir que no. A quien tiene historia le tocan además 32 ejercicios suyos por paso, sin que se los dé nadie.
- **Nunca dos firmas para el mismo paso.** Antes de firmar se guarda todo lo que podría no caber en el disco; después, el apunte; y solo entonces lo ve alguien. Si no cabe, no se firma: a la quinta vez la mesa lo
  dice y se cierra. Si algo falla con el apunte ya guardado, se cierra, y al volver sigue desde él. Y si el disco se estropea y pierde un paso suyo, se acuerda de que lo firmó (`firmados.jsonl`): espera a que se lo
  dé otra, o a que elijan a otra.
- **Una mesa en la que no se puede entrar** (el puerto cerrado, la dirección de una casa) copia la carrera, pero nadie cuenta con ella: las demás prueban la dirección que anuncia, solo recomiendan aquellas en las que les
  ha contestado ella, y los equipos votan antes a esas. A quien la puso se lo dice el programa: cada mesa contesta si ha podido entrar (`entro`, en la respuesta a `/mesa`).
- **Con internet a ratos** se pierde poco. Una conexión por la que no pasa nada en 20 segundos se corta. Antes de mandar otra vez un aporte o un repaso se le pregunta a la mesa si lo tiene (`/tienes`), que puede
  haberse perdido solo su respuesta; y si no se llega a ella, se le deja a otra.
- **De nadie se cree lo que no firma.** Cada mesa firma por dónde va, con un número que pone quien pregunta. Cada petición lleva la cuenta de la mesa a la que va, y vale una vez. Lo que contesta la que
  manda se compara con la cadena; lo que no cuadra es como si no contestara. Y toda respuesta tiene un plazo para llegar entera.
- **Contestar a gotas no entretiene a quien vota.** De las mesas que no mandan se mira un rato en cada vuelta, primero las que no fallaron la última vez, y cada lista de quejas o trozo de cadena suyo tiene un plazo
  total. Lo que una dice que la que manda no le admite se baja de ella, por detrás, de uno en uno y con el tope de lo que ocupa un aporte: como mucho seis cada `ventana` pasos, tres de cuentas con trabajo y tres
  de las demás.

En la carpeta de cualquier mesa quedan los registros de siempre (`diario`, `historia`, `repasos`, `respuestas`, `sucesos`, `estado`), iguales en todas: con los de cualquiera se calculan los premios. Los
equipos se llaman como su cuenta, así que no hace falta lista. Los ajustes, con su porqué, están en `cadena.py`.

**Lo que no resuelve**

- Hace falta **al menos una mesa ajena siguiendo** cuando la nuestra se apague. Sin ninguna, los equipos esperan un cuarto de hora y lo dejan.
- El azar de los sorteos es el de drand, de terceros. Si falla no hay repasos nuevos ni entra a pesar gente nueva; el resto sigue.
- Una mesa que se une rehace la carrera desde el principio: tiene que bajarse todos los aportes (unos 20 MB cada uno con el modelo grande). Y todas se los piden a la que manda: con muchas
  siguiéndola, lo que frena es su línea de subida.
- Con menos de 30 GB libres (`relevo.POCO`), una mesa borra los gradientes de antes de la marca más vieja: desde entonces nadie puede unirse a esa carrera pidiéndoselos solo a ella. Quien llega tarde lo
  dice y no acusa a nadie. La que ya está sigue sin ellos: de los tres últimos pasos y de los que tienen marca guarda en `.vueltas` cómo quedó todo (con enlaces: no ocupa dos veces), y desde ahí vuelve
  atrás al cambiar de rama o tras un apagón a mitad de un paso. Con el modelo grande, todo eso son unos 3 GB. En la memoria solo queda el añadido de ahora: los de los últimos pasos están en `.viejos`, y los números de cada aporte se leen al cerrar el paso.
- Lo que manda cualquiera se atiende con medida (`ventana.py`): lo que pasa de 64 KB no se lee sin una firma que valga, y para eso el sha256 del cuerpo va también en la cabecera `X-Resumen`; 256 MB a la vez,
  una cuarta parte como mucho para cada cuenta, y otra para todas las que aún no han hecho nada; 1.200 conexiones, y cuando se llenan se cierran las que no mueven nada; y a quien va a menos de 50 KB por segundo
  se le corta.
- **Quien no ha firmado nada no le quita sitio ni tiempo a quien sí.** Tiene su rincón: 120 de las conexiones, ocho por red de internet; lo que cuesta procesador, de uno en uno; y entre todos, el 6 % de un
  procesador mientras la mesa tenga trabajo. Quien ha firmado hace poco desde esa dirección tiene más, y quien tiene trabajo comprobado, casi todo; dentro de cada grupo, a partes iguales entre las
  direcciones que piden, y a la que tiene muchos equipos con trabajo comprobado le toca una parte por cada uno. Al que se pasa se le contesta 429
  sin gastar en él ni un hilo. Con trece direcciones, cinco maneras de estorbar y cuánto frenan: `pruebas/ataques-31/sin_sitio.py`. Con cientos de redes, o llenando la línea de internet, todavía se frena a una mesa.
- Quien tuviera la mayoría del trabajo comprobado en algún momento, pasados los diez primeros pasos, puede escribir después otra rama desde allí. Engaña a quien llega de nuevas y solo le pregunta a él, y a
  todos si la enseña antes de que pasen 30 apuntes. Quien lo ha visto pasar no le sigue después: ninguna mesa, equipo ni puesto deja sola una rama en la que ha visto más de 30.
- Una mesa que abre su carrera y no publica nunca un sorteo no se puede quitar: nadie tiene nada comprobado. Las demás dejan de seguirla, y lo que no se sortea no se paga: hay que dejarla y abrir otra.
- Si la mesa que abre se apaga en los primeros pasos, la releva quien ya tenga algo comprobado, aunque sea una sola cuenta y acabe de llegar. Los demás pueden seguir con ella o abrir otra carrera.
- Lo que admite una mesa, lo que se apunta y lo que pagan los puestos pasa por las mismas funciones (`cadena.leer_respuestas`, `leer_repaso`, `leer_apunte`), con los topes de los puestos, y los mensajes
  solo valen escritos como los escribe `cuentas.sellar`. Lo que esté mal dentro de un aporte le cuesta a quien lo firmó, y a nadie más.
- Lo que falta de un paso (sus aportes y su cambio) se baja en el hilo que sigue a la que manda. Si ella no lo da, se pide a las demás una detrás de otra, y una que lo dé a gotas puede retrasar a las que
  siguen unos minutos. La cadena y las quejas, que es lo que hace falta para elegir otra mesa, van por detrás.
- Al echar a alguien se quita del modelo lo suyo de los últimos 30 a 45 pasos (`relevo.MARCAS`); lo de antes se queda. Volver siempre al principio costaba, al final de una semana, un cuarto de hora
  a cada mesa por cada cuenta que se dejara echar. En la carrera con invitación se sigue quitando todo.
- Quien escribe una rama a solas no elige el azar, pero sí la hora de sus pasos, y con ella qué ronda le toca. Le sirve para que sus cuentas se repasen entre sí, no para que esa rama gane.
- Una mesa que mandaba y se calló de verdad puede volver con pasos inventados con hora de entonces: si a la nueva la votó menos de la mitad del trabajo, la suya gana, y se pierden como mucho 30 apuntes.
- **Dos amigos aún se avalan cuando les toca por sorteo.** Los aportes son públicos, así que quien repasa puede copiar en vez de rehacer: con N equipos parecidos, uno de cada N repasos. Con cuatro honrados
  una cuenta que inventa todo suele caer; con dos o tres puede durar. Haría falta repasar también una parte de los repasos buenos. Y dos de acuerdo pueden echar a un honrado, si el sorteo los junta.
- **Comprobar un paso discutido es caro.** Quien no lleve mesa propia tiene que bajarse todos los aportes hasta ese paso (unos 20 MB cada uno con el modelo grande): una queja falsa, de una cuenta sin nada
  que perder, le cuesta eso a cada equipo una vez. Mientras lo comprueba sigue trabajando, y si la queja era cierta lo hecho desde ese paso se pierde. Haría falta poder rehacer solo el paso discutido.
- **Una trampa en los últimos pasos** se dice, pero ya no se releva a nadie: si la carrera acaba antes de que un equipo haya podido comprobarla, se va con el resultado malo. Las mesas honradas se quedan
  paradas en el último paso bueno, con su queja firmada: por eso hay que comparar los registros de dos mesas o más antes de dar una carrera por buena.
- **Quien manda puede hacer esperar a cuentas sin historia** sin que quede prueba, porque a ellas se les puede decir «espera tu turno». Y quien tenga cuentas en cientos de redes puede retrasar a los nuevos.
- Quien tenga mesas en muchas redes distintas, y todas contesten a gotas, puede alargar hasta un tercio de `calla` cada vuelta de los equipos y de las mesas que siguen.
- `cadena comprobar` sale con 1 si la carrera no cuadra, y con 3 si es este ordenador el que no puede saberlo: falta el corrector, la memoria o el disco, o no saca buena ni la solución de cada tarea. Entonces
  no dice que nadie mienta, y el puesto no firma esa semana hasta que se arregle. Si salen falsos más de la mitad de los aportes que otros equipos dieron por buenos, avisa y sigue: pararse ahí dejaría que
  unas cuentas que se avalan entre ellas dejaran a todos sin cobrar.
- El azar que publica la que manda lo comprueban las mesas que siguen, contra drand. `cadena comprobar` y `premios.ramas`, que trabajan sin red, contra el que les den con `--azar-de` ({ronda: azar}, con
  su firma ya comprobada). Si falta alguna ronda, no dan nada por bueno: salen con 7 y dicen cuáles.
- La clave de cobro está en la máquina que trabaja. En una alquilada, mejor una cuenta solo para eso.
- Las direcciones van por http: nadie puede falsificar nada, porque todo va firmado, pero sí ver lo que pasa, que es público, o cortarlo.

## Qué no está demostrado

- **Con tarjetas se ha visto, pero solo con ordenadores nuestros:** la carrera de cuatro equipos de 96 GB del 30 de diciembre de 2026 y, el 31, dos carreras seguidas en la red de
  prueba de Arbitrum One, con una RTX 5090 y tres RTX 3090 en cuatro países, repasos entre ellos y un tramposo echado ([los números](../../docs/problema-abierto.md#5-resultados)).
  Nunca con gente que no se conoce ni con muchos equipos a la vez. Las demás pruebas usan un modelo minúsculo con pesos al azar.
- La invitación compartida vale para una carrera nuestra, no para una red abierta: para eso están las carreras abiertas, de más arriba.
- Con invitación, quien monta la mesa podría apuntar cosas que no han pasado. Para descubrirlo están las respuestas y los cambios, que son públicos: cualquiera puede volver a sumar. En una
  carrera abierta lo hacen las demás mesas en cada paso.
- El relevo se ha probado en una sola máquina, con el modelo minúsculo. Entre países y con tarjetas no tenemos ninguna prueba apuntada.
- Quien hace la mayoría del trabajo de una carrera pequeña puede echar a los honrados: en una prueba lo consiguieron cinco cuentas contra dos. No tiene arreglo barato. Pedir tres repasos en contra en vez de dos lo
  retrasa y poco más, que esos votos también son suyos. Y pagar a quien se echa lo que ya le habían dado por bueno premiaría a dos amigos que se dan por bueno lo inventado: hoy, al caer uno, pierde todo.

## Pruebas

```sh
python -m pytest enjambre/pruebas            # y pruebas/test_maquinas.py, lo de las máquinas grandes
python -m pytest enjambre/pruebas/test_{cuentas,cuenta_por,registros,relevo,relevo_ataques}.py      # las carreras abiertas; con el taller grande, test_relevo_grande.py
go test ./interno/claves -run Enjambre       # desde la raíz: Go abre y repite las mismas firmas
```

Comprueban que un equipo solo hace lo mismo que `grpo.py`; que tres dan el mismo paso que uno; que se puede entrar a mitad, apagar un
equipo y la mesa de golpe y seguir; que quien inventa respuestas o manda de más queda fuera; que la orden de arranque, tal cual, monta la
mesa, une otra máquina, examina y deja recoger los resultados; que dos carreras seguidas en las mismas máquinas no se mezclan; que varias
máquinas con listas distintas se encuentran donde toca; y que cada orden del plan la entiende el programa al que llama.
