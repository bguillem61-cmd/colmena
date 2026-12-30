# Premiar a quien enseña al modelo

Reparte las monedas de una semana entre quienes le enseñaron, leyendo los registros de la carrera. **Es una simulación:** la cadena es de mentira,
está solo en este ordenador y estas monedas no valen nada. Los contratos son los definitivos, sin tocar: solo ven «cuenta, monedas, uso».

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

    U = B + mínimo(S, 9 · B)        B: fichas de sus aportes buenos.  S: de los que nadie ha repasado.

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

## Sin nosotros

Nada de esto pide una clave, un servidor ni una cuenta nuestra: los registros son públicos, cualquiera rehace las cuentas con cualquiera de los dos programas, las publican seis de los nueve
puestos, que se ganan trabajando, y cobrar lo puede enviar cualquiera. La lista sobra en cuanto cada equipo firme con su cuenta y se llame como ella, que hoy el enjambre no lo hace. Mientras la haya,
cada línea tiene que llevar la firma de esa cuenta: si no, alguien podría apuntar a otro como suyo y hacer trampas para que le expulsen.

## Lo que esto no arregla

- **La suerte del repaso.** Con menos del 10 % repasado se pierde trabajo bien hecho. Sorteando uno de cada diez con los aportes de las carreras de hoy, un honrado cobra de media dos tercios, y uno
  de cada cinco, nada. Con el plan de la siguiente (uno seguro y un 15 % al azar), el 89 %. Repasando uno de cada cinco aportes seguidos de cada equipo, el 99,7 %.
- **Las notas las pone cada equipo.** Aquí no se vuelven a corregir: quien las cambia solo cae cuando le repasan.
- **Se paga por ficha,** así que compensa alargar las respuestas mientras el repaso no lo note. Y repasar a otros no se paga: es un rato que no se cobra.
- **Repartirse en varias cuentas** no da más que el redondeo (unos pocos wei), pero si pillan a una las demás siguen. Y dos cuentas de la misma persona pueden tocarse al repasar.
- **Una raíz por semana.** El contrato solo admite una: para pagar esto a la vez que el trabajo de ahora hay que juntar los dos en las mismas cuentas y decidir cómo se parten las monedas.
- **La meta y la cuarta parte sin mejora** son propuestas. Las decide la persona dueña antes de abrir nada.

## Cada programa por su lado

```sh
python3 -m premios.reparto           CARRERA cuentas.json semana.json SALIDA [parecido.json]      # desde mejora/
go run ./cmd/premios calcular        CARRERA cuentas.json semana.json SALIDA [parecido.json]      # desde la raíz
```

Los dos escriben `SALIDA/resumen.txt` y, si hay parecidos, `SALIDA/segundo.txt`, y dicen la raíz. `semana.json` lleva `epoca`, `liquidador`, `fondo`, `presupuesto` (L, entre comillas),
`meta` y `mejora_milesimas`. Las pruebas: `python3 -m pytest premios/pruebas` y `go test ./interno/premios`. Para probar con lo que no ha pasado (un tramposo, uno que se parte en diez),
`python3 -m premios.copias` hace una copia cambiada de una carrera, que lleva «inventada» en el nombre. En `registros/`, los premios de las carreras del 30 de diciembre.
