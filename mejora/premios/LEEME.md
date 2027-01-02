# Premiar a quien enseña al modelo

Aquí hay dos cosas. **[La semana](#la-semana)** es lo que usa la red: lo que enseñó cada cuenta sale de la cadena de una carrera abierta y entra en las mismas cuentas que lo demás.
Lo de antes, que es lo que viene primero, paga una carrera suelta y sirve para probar las reglas.

`python3 -m premios` reparte las monedas de una semana entre quienes le enseñaron, leyendo los registros de la carrera. **Es una simulación:** la cadena es de mentira,
está solo en este ordenador y estas monedas no valen nada. Las mismas reglas, en Go, pagaron el 31 de diciembre de 2026 en la red de prueba de Arbitrum One, con una moneda sin valor: las cuentas
de las semanas 6, 7 y 8 salieron iguales con este segundo programa. Los contratos son los definitivos, sin tocar: solo ven «cuenta, monedas, uso».

```sh
cd mejora
python3 -m premios CARRERA --mejora 5,3 --salida CARPETA      # más opciones: --cuentas, --meta, --parecido, --casos (con --help se explican)
```

Hace las cuentas con dos programas escritos aparte (`reparto.py`, en Python, e `interno/premios`, en Go). Si no dicen lo mismo, letra por letra, para.
Después paga en la cadena de mentira, lee los saldos, intenta engañarla y deja `premios.json` y `premios.md`.

## Las reglas

Todo son números enteros; ⌊x⌋ es quitar los decimales. **No se usa nada de lo que un equipo cuenta de sí mismo** (`escritas`, `grupos`, `bien`…).

**1. Qué aportes entran.** Los de `historia.jsonl` con sus dos pesos mayores que cero. Cada uno, una vez y por orden de llegada: es el número con el que
acaba su nombre, `<paso en que entró>-<equipo>-<llegada>.sobre`. Lo que escribió está en `respuestas/<nombre>.json`; si falta el fichero de alguno, no se hacen
las cuentas. Si dos traen el mismo fichero, byte a byte, el segundo no existe.

**2. Cuántas fichas enseñan.** Un ejercicio enseña si tiene algún acierto y algún fallo. Es acierto la respuesta con nota 1 que acabó sola (`x` = `eog`) y no está
vacía. Se suman las fichas de todas las respuestas de los ejercicios que enseñan, pero:
- cada hueco (`paso`, `j`) vale una vez: lo gasta el primero que llega, enseñe o no;
- una respuesta igual, ficha a ficha, a otra que ya ha sumado no vuelve a sumar;
- un aporte mal escrito vale cero entero. Bien escrito: `equipo` es el de su nombre; hay tantos ejercicios (`respuestas`) como `huecos`; cada ejercicio lleva justo
  las respuestas (`r`) que pide `mesa.json` (`ajustes.respuestas`) y otras tantas notas (`n`), que son 0 o 1; cada respuesta acaba en `eog`, `largo` o `bucle` y no
  pasa de `ajustes.max_fichas` fichas (`f`); y `paso`, `j` y cada ficha son enteros de 0 a 2³¹ − 1.

**3. Qué dice el repaso.** Cuentan las líneas de `repasos.jsonl` escritas por (`por`) un equipo de otra cuenta que no esté expulsada. Una línea que no es JSON correcto
no cuenta. Cada aporte queda **en duda** si alguien dice que no cuadra (`bien` no es verdadero), y vale cero; **bueno** si alguien dice que cuadra con todas las notas iguales
(`notas_iguales` = 1); y si no, **sin repasar**.

**4. Unidades de cada cuenta.** `cuentas.json` dice la cuenta de cada equipo; una cuenta puede tener varios. Si un equipo se llama como su cuenta (`0x` y 40 cifras hexadecimales),
no hace falta la lista: cobra en ella.

    U = B + mínimo(S, B)        B: fichas de sus aportes buenos.  S: de los que nadie ha repasado.

Con más de un tanto, un solo aporte inventado por cuenta, y muy grande, salía a cuenta aunque a uno de cada dos le toque repaso: la mitad de las veces lo cobraba, y la otra mitad solo perdía lo poco hecho de verdad.
Sin ningún repaso bueno se cobra cero. A una cuenta se la expulsa si `estado.json` o `repasos.jsonl` ponen a uno de sus equipos en `fuera`: todo lo suyo vale cero, también lo
de antes. Un equipo sin cuenta no cobra. Los aportes en duda, de expulsados o sin cuenta no gastan huecos ni respuestas de los demás.

**5. Monedas de la semana.** T es la suma de todas las U; L, lo que el contrato deja crear esa semana (`presupuesto`, en unidades de 20 wei; una moneda son 10¹⁸ wei); M, el
extremo bajo del margen de la mejora frente al mejor modelo anterior, en milésimas de punto y recortado entre 0 y 10.000.

    u = ⌊ L · mínimo(T, meta) · (10000 + 3·M) / (40000 · meta) ⌋

Es `presupuesto · mín(1, T/meta) · (0,25 + 0,75·m)` con m = M/10.000: si no mejora se crea la cuarta parte; con 10 puntos o más, todo.

**6. Quién se lleva qué.** El contrato crea 20·u wei: 17·u para quien trabajó, 2·u para la empresa y u para el Fondo. A cada cuenta le tocan ⌊17·u·U/T⌋ wei; lo que sobra
se da de uno en uno por orden de dirección. Si T o u salen cero no cobra nadie: se pone u = 1 y esos 17 wei son para el Fondo. (Si L es 0, u = 0 y no hay pagos.)

**7. El texto y la raíz.** Las cuentas se escriben como las de la red ([PROTOCOLO](../../spec/PROTOCOLO.md), sección 5), direcciones en minúsculas y cada línea acabada en salto:

    rv1/resumen e=<semana> red=<liquidador> u=<u> uso=0 meta=<meta> ref=-
    r <sha256 del fichero de respuestas> <cuenta> <cuenta> <paso en que entró> <fichas que suma>      por orden de sha256
    p <cuenta> <U> <wei> 0                                                                            quien cobra, por orden de dirección

Hay una línea `r` por aporte que entró, también los que valen cero. Sin cuenta se escribe `0x` y cuarenta ceros, y después `-`. La raíz sale del texto como siempre:
una hoja `(semana, cuenta, wei, 0)` por línea `p`, más el sello. Así la entienden los programas que ya hay, y cualquiera puede cobrar con ellos.

**8. El segundo reparto, solo para mirar.** Con las mismas u, pero antes se multiplican las fichas de cada aporte por ⌊parecido · 1.000.000⌋: lo que se parece lo que aportó (su gradiente) a
la dirección de un examen oculto, entre −1 y 1. Negativo o sin medir vale 0. Viene en `parecido.json`, {aporte: parecido}. Una línea por cuenta con algo: `s <cuenta> <U> <wei>`.
Solo se recomienda si en dos medidas distintas (`--casos`) ordena bien cuatro aportes conocidos: el bueno, por encima de cero; el hecho al azar, el copiado y el falso, sin llegar a
la décima parte del bueno.

## La semana

Lo que hace la red de verdad. El protocolo ([sección 5](../../spec/PROTOCOLO.md), «Lo que se enseña al modelo») dice qué fija la propuesta y qué mira cada puesto. Lo que cambia respecto a las reglas de arriba:

- Los equipos firman con su cuenta y se llaman como ella: no hay lista. Los aportes, los repasos y a quién se echa salen de `apuntes.jsonl` (`enjambre/cadena.py`), no de los otros ficheros. Cada apunte lleva
  el sha256 del anterior y el de lo que escribió cada equipo, así que dicho cuál es el último, no queda nada que elegir.
- De una semana son los pasos cerrados en ella. Los repasos y las expulsiones cuentan hasta ese último apunte, que es de como mucho diez días después: así se paga con lo que se supo después.
- **Lo que nadie ha podido repasar no cuenta.** El sorteo de los repasos de un paso sale después de cerrarlo, así que lo que entra en el último no se sortea nunca, y era gratis inventarlo. Un aporte sin ningún
  repaso que valga solo suma en S si su sorteo ya está en la cadena, no le tocó y **después hubo al menos dos pasos más**. Vale cero si no llegó a sortearse (tampoco se sortea si su apunte dice que no enseña nada,
  `utiles` = 0) o si le tocó y nadie lo repasó. Los dos pasos son lo que se tarda en echar a quien inventa: uno dice que no cuadra y otro, que también sale a suertes, lo confirma. Sin ellos, a quien le tocara no le
  pasaría nada, y entregar lo inventado al final sería una lotería gratis. A quién le toca lo dicen las reglas de la carrera (`sortear` en `enjambre/cadena.py`), y los dos contadores las siguen, cada uno por su lado.
  Los honrados no pierden el final: en los últimos pasos de una carrera con hora de acabar no entra ningún aporte nuevo, solo se repasa, y cada equipo sabe cuánto le queda para que lo suyo valga.
- Antes de contar se vuelven a poner **todas** las notas (`python3 -m enjambre.cadena comprobar`). Quien puso alguna que no es no cobra nada esa semana.
- T, M y lo que cobra cada cual van en las líneas `n` y `e` del resumen de siempre, y se suma a lo que cada cuenta gane por lo demás.

```sh
cd mejora
python3 -m premios.semana CARPETA ÚLTIMO DESDE HASTA [malas.json]      # {cuenta: unidades}, contadas desde la cadena
python3 -m premios.semana receta mesa.json                             # el sha256 que dice qué carreras se pagan: va en red.json, perfil.ensenar.receta
python3 -m premios.ramas mesa.json UNA/apuntes.jsonl OTRA/apuntes.jsonl   # si la carrera se partió en dos, cuál es la buena
python3 -m premios.nota preparar | comprobar                           # la nota de una semana: del examen a «mejora» (con --help se explica)
```

El otro contador está en Go (`interno/premios/registros.go`), escrito aparte. `python3 pruebas/diferencial.py carreras 5000 1` los compara con carreras inventadas y estropeadas al azar,
`python3 premios/pruebas/sorteos.py 5000` compara a quién no le tocó repaso con lo que dice la propia cadena, y
`python3 pruebas/diferencial.py 3000 1`, con semanas enteras. `pruebas/semana_ensenada.py` lo hace todo en una cadena local con los contratos definitivos: nueve puestos, tres equipos honrados, uno que hace trampas
y uno que pone notas falsas; con `--oficial`, además, lo aprendido pasa a ser el modelo de todos y se enseña otra vez desde ahí.

**De dónde parte una carrera.** De lo aprendido que usa la red esa semana, o de un paso de otra carrera que ya se podía pagar: así lo que se aprende una semana no se pierde mientras se decide cambiar la IA de todos,
que tarda. La que sigue a otra dice a cuál (`sigue_a`) y la `huella` con la que empieza. La anterior tiene que haberse pagado en su semana o, si no, ser como las que se pagan y partir ella misma de donde puede
([protocolo](../../spec/PROTOCOLO.md), «De dónde puede partir una carrera»). Los dos contadores miran los mismos casos escritos a mano (`pruebas/comienzos.json`), y `python3 pruebas/encadenar.py --casos 5000` los
compara con miles al azar.

**Cuál se paga si esa semana hay varias y no tiene nota.** La que va antes ([PROTOCOLO](../../spec/PROTOCOLO.md), sección 5, «Cuál va antes»): de las que duraron un DIA o más, la del puesto que va primero en el orden de esa semana, que sale del azar público; y
tiene que tener trabajo comprobado. Lo que duró llega hasta que la tomó otra mesa con los votos de la mitad del trabajo o menos, si pasó (`tomada`, también en `semana.py`): de una carrera de la que se fueron todos se queda con el mando quien quiera. `contable2.py` mira las carreras que enseña el puesto y dice si la que se pagó era esa (`por_turno` y `la_que_vale`, en `semana.py`). `python3 pruebas/diferencial.py turnos 20000 1` compara la regla con la del programa.

**Lo que ocupa.** Lo que escriben los equipos son 3,9 bytes por ficha, y 0,44 comprimido (carrera de cuatro equipos del 30 de diciembre: 14,6 millones de fichas, 57 MB, 6,5 comprimidos). Los puestos lo guardan comprimido. Volver a poner
las notas cuesta 0,4 milésimas de segundo cada una: 5.352 notas de esa carrera, en 2,2 segundos y ninguna distinta.

## Sin nosotros

Nada de esto pide una clave, un servidor ni una cuenta nuestra: los registros son públicos, cualquiera rehace las cuentas con cualquiera de los dos programas, las publican seis de los nueve
puestos, que se ganan trabajando, y cobrar lo puede enviar cualquiera. En una carrera abierta la lista sobra: cada equipo firma con su cuenta y se llama como ella. En las de antes, cada línea de la lista
tendría que llevar la firma de esa cuenta: si no, alguien podría apuntar a otro como suyo y hacer trampas para que le expulsen.

## Lo que esto no arregla

- **La suerte del repaso.** Con menos del 10 % repasado se pierde trabajo bien hecho. Sorteando uno de cada diez con los aportes de las carreras de hoy, un honrado cobra de media dos tercios, y uno
  de cada cinco, nada. Con el plan de la siguiente (uno seguro y un 15 % al azar), el 89 %. Repasando uno de cada cinco aportes seguidos de cada equipo, el 99,7 %. (Con el tope de antes, de nueve veces
  lo repasado.) En las carreras de cada semana se repasa uno de cada dos y, además, todo el que haría pasar lo no repasado de lo repasado: un honrado cobra el 100 %, a cambio de repasar entre un 3 y un 9 % más
  (`pruebas/honrados.py`). Sin ese repaso seguro, alguno perdería hasta una cuarta parte.
- **Inventar no da nada, pero de media tampoco quita.** Un aporte inventado del tamaño de lo que ya te han repasado cuela la mitad de las veces y dobla lo tuyo; la otra mitad te echan y lo pierdes todo.
- **Quien se queda solo** cobra lo repasado y como mucho otro tanto, por mucho que siga: lo demás no lo ha podido mirar nadie.
- **Las notas las pone cada equipo.** `python3 -m premios` no las vuelve a corregir: quien las cambia solo cae cuando le repasan. En «La semana» sí se corrigen todas.
- **Se paga por ficha,** así que compensa alargar las respuestas mientras el repaso no lo note. Y repasar a otros no se paga: es un rato que no se cobra.
- **Repartirse en varias cuentas** no da más que el redondeo (unos pocos wei), pero si pillan a una las demás siguen. Y dos cuentas de la misma persona pueden tocarse al repasar.
- **Una raíz por semana.** El contrato solo admite una. Por eso en «La semana» esto va en las mismas cuentas que el trabajo de siempre: 700 de cada 1.000 partes, y lo que no se crea en una no pasa a la otra.
- **La meta, las 700 partes y la cuarta parte sin mejora** son propuestas. Las decide la persona dueña antes de abrir nada.

## Cada programa por su lado

```sh
python3 -m premios.reparto           CARRERA cuentas.json semana.json SALIDA [parecido.json]      # desde mejora/
go run ./cmd/premios calcular        CARRERA cuentas.json semana.json SALIDA [parecido.json]      # desde la raíz
```

Los dos escriben `SALIDA/resumen.txt` y, si hay parecidos, `SALIDA/segundo.txt`, y dicen la raíz. `semana.json` lleva `epoca`, `liquidador`, `fondo`, `presupuesto` (L, entre comillas),
`meta` y `mejora_milesimas`. Las pruebas: `python3 -m pytest premios/pruebas` y `go test ./interno/premios`. Para probar con lo que no ha pasado (un tramposo, uno que se parte en diez),
`python3 -m premios.copias` hace una copia cambiada de una carrera, que lleva «inventada» en el nombre. En `registros/`, los premios de las carreras del 30 de diciembre.
