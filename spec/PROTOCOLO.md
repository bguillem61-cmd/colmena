# Protocolo rv1

Documento técnico. No es una oferta ni un libro blanco. Este fichero manda sobre cualquier otro.
Los tipos exactos están en `interno/tipos`, los relojes en `interno/perfil`, los sorteos en
`interno/sorteo`. Prohibido usar números con decimales en lo que dos ordenadores deban calcular igual.

## 1. Papeles

- **Nodo**: ordenador que ayuda. Solo abre conexiones de salida por HTTPS.
- **Puerta**: servidor de entrada. Cualquiera puede montar una. No firma pagos ni guarda preguntas.
- **Puesto** (9): guarda recibos, da acuses, rehace las cuentas y firma el informe de cada época.
- **Árbitro**: repite trabajos con su propio motor, alternando los que alguien pone en duda y todos los demás. Los que dice `red.json` y, si callan, los nueve puestos.
- **Contestador**: equipo que responde a personas. Lo pone cualquiera, sin permiso: dice con su firma quién responde de él (sección 6). Contestar no crea monedas.

Dos flujos separados: las **tareas** del azar público crean monedas; las **preguntas** de personas nunca.

## 2. Mensajes firmados

`Sobre {"t","c","f"}` (paquete `interno/sobre`). Firma `personal_sign` sobre
`rv1/<tipo>\n<sha256hex(cuerpo)>`. `id = sha256hex(cuerpo)`. Direcciones siempre en minúsculas.
`red` en cada cuerpo es la dirección del contrato Liquidador: un mensaje de un ensayo no vale en otra red.

| Tipo | Firma | Cuerpo |
|---|---|---|
| nodo | clave del nodo | `tipos.Nodo` (con `firma_cuenta` de la cuenta de cobro) |
| recibo | nodo | `tipos.Recibo` |
| dictamen | nodo que repasa | `tipos.Dictamen` |
| arbitraje | árbitro de `red.json`, o quien ocupa un puesto | `tipos.Dictamen`; si habla por un puesto, con `puesto` (1 a 9) |
| vale | cuenta que paga | `tipos.Vale` (con el turno en que se hizo la pregunta) |
| acuse | puesto | `tipos.Acuse` |
| propuesta / firma | puesto | `tipos.Propuesta` / firma EIP‑712 del informe |
| silla | quien ocupa un puesto | `tipos.Silla`: en qué dirección está (sección 9) |
| contestador | clave del equipo que contesta | `tipos.Contestador`: quién responde de él, con qué clave se le cierran las preguntas y en qué puertas espera (sección 6) |

Todo cuerpo dice quién lo firma: `nodo` en recibos, dictámenes y arbitrajes; `cuenta` en vales; `firma_cuenta` en altas.
Si no coincide con la firma, se rechaza. Así dos resultados iguales de personas distintas tienen identificadores distintos.

Un objeto es **final** cuando tiene acuses que cuentan (sección 9) de 6 puestos distintos (`tipos.Final`). El nodo los guarda.

## 3. Tiempo

Ronda de drand cada 3 s (`azar.Instante`). Turno `T` = rondas `[T·N, (T+1)·N)`, con `N = rondas_turno`.
El azar del turno es el de la ronda `T·N`. La época de un turno es `sorteo.EpocaDe`: 7 DIA desde `genesis`.

- Alta (`nodo`): un puesto da acuse si `instante(ronda T_desde·N) > ahora + 1 s` y las firmas son buenas.
  En el turno T vale la última alta final con `desde <= T`. `huecos = 0` significa baja.
- Recibo del turno T: acuse solo hasta `instante((T+1)·N) + 3 s`.
- Sorteo del repaso de T: azar de la ronda `(T+1)·N + 2`.
- Dictamen sobre un recibo de T: acuse solo hasta `instante((T+2)·N) + 3 s`.
- Vale de una pregunta hecha en el turno T: acuse desde que empieza T y solo hasta `instante((T+3)·N) + 3 s`. Cuenta en
  la época de T.

## 4. Tareas

Para el hueco `j` de `0..huecos-1`: `sem = SemillaTarea(red, T, azar_T, nodo, j)`;
`ejercicio = banco[Indice(sem, N_banco)]`. Para cada intento `a` de `0..intentos-1`:
`semilla = SemillaIntento(ejercicio.id, manifiesto, T, azar_T, nodo, j, a)`: los 8 primeros bytes (int64, little-endian) de
`SHA-256("rv1/intento" ‖ SHA-256(ejercicio) ‖ manifiesto ‖ u64(T) ‖ azar_T ‖ nodo ‖ u16(j) ‖ u16(a))`. Nadie conoce el ruido
antes de que empiece el turno, tampoco quien prepara el banco. Dos ordenadores con el mismo ejercicio hacen trabajos
distintos: nadie cobra dos veces una sola cuenta ni puede copiar la de otro. Se entregan **todos** los intentos.
El banco es un fichero JSONL de `tipos.Ejercicio`, fijado por su sha256 en la campaña; la campaña y el
manifiesto del modelo también se fijan por sha256. Texto de los ejercicios → fichas sin interpretar
fichas especiales. Las tareas se hacen en orden: un recibo lleva los huecos `0, 1, …, k-1` seguidos, sin saltos y con
todos sus intentos. Nadie puede quedarse solo con las que le convienen. Lo que falte por el final, simplemente no está.

Recibo válido: 6 acuses; nodo de alta en T; `campana` y `manifiesto` de la vigencia de T (sección «Vigencias»), en minúsculas;
la tarea número `i` lleva `j = i` y `j < huecos`; `e` es el que tocaba; número de intentos exacto; cada intento con
0..max_fichas fichas, `w` entre 0 y `125·(fichas+1)` con cualquier final, y final `eog`, `largo` (exactamente max_fichas) o `bucle`. Un intento con
0 fichas solo puede terminar en `eog`: el modelo contestó vacío. Cada ficha es un número de 0 en adelante. Una lista vacía vale lo mismo escrita `[]`
que `null`, y un recibo sin tareas no vale.

**Se paga lo que se puede demostrar.** En cada ficha, `1 − Σp²` (MOTOR, sección 6) mide cuánto podía variar la respuesta en ese punto.
Donde no cabe duda, acertar no demuestra nada: cualquiera lo escribe sin usar la IA. Ese número se suma por tramos de 32 posiciones (las fichas y, si termina
en `eog`, el final), y de cada tramo cuenta como mucho 0,125 por posición: alargar una respuesta con texto que se adivina no suma nada. Quien genera
declara el total en milésimas en `w`, y quien repasa lo vuelve a medir (`suma_e`). **Puntos de un intento** con `n` fichas:

    p = 0                                      si w <= 6000
    p = min(n, floor((w − 6000) · 8 / 1000))   si w > 6000

Los primeros 6000 no se pagan porque lo corto se puede tener calculado de antemano. Los bancos de las campañas llevan solo ejercicios cuya respuesta típica pasa de sobra de ahí.
`P(r)`, los puntos de un recibo, es la suma de los de sus intentos; 0 si la cuenta es de la empresa (`cuentas_empresa`). Como mucho cuenta un recibo
por nodo y turno (el de menor id). Son puntos posibles: lo que se cobra lo deciden las reglas siguientes.

**Qué se repasa.** De cada recibo con `P(r) > 0` se repasa un intento, `q(r)`, elegido con el azar del sorteo de repaso de T. Cada intento, por orden de tarea y de
intento, pesa `8 + p`. `x = u64(SHA-256("rv1/que" ‖ azar ‖ id)[0:8]) mod suma`; toca el primero cuyo peso acumulado pasa de `x`. Así, inventar
una parte del recibo se descubre con la misma probabilidad que lo que se pretende cobrar de más.

**Quién repasa.** Personas con trabajo ya pagado, y con más peso quien más ha hecho: crear mil identidades no da ni un repaso.
`H(e)`, la historia para la época `e`, son los `puntos` de las líneas `p` del resumen de la época de referencia: la última pagada de número `<= e − 7` que no se cerrara con un
informe mínimo (sección 5). Así, unas semanas sin gente no borran la historia de quien ya trabajó. Si no hay ninguna, `H` es la historia con la que nació la red: el fichero cuyo sha256 dice `red.json` en `historia`, `{"v":1,"puntos":{"<cuenta>":n}}` por orden de cuenta y sin espacios.
Lo escribe `red desplegar --aceptan` con las unidades de todos los que entraron en el sorteo de los puestos. Si la red no trae ese fichero, o si las cuentas de la época de referencia se han perdido, `H` está vacía y repasa solo quien arbitra. Con `S` = suma de `H` y las cuentas en orden de dirección, para `i = 0..255` y hasta tener tres:
`h = SHA-256("rv1/repaso" ‖ azar ‖ id ‖ u16(i))`; sale la primera cuenta cuya suma acumulada pasa de `u64(h[0:8]) mod S`. Se salta si es la cuenta del recibo
(la de su alta en T), si ya salió o si no tiene nodos de alta en T+1 con huecos > 0. De esos nodos, en orden de dirección, toca el número `u64(h[8:16]) mod cuántos`.

La cadena no dice los puntos, pero guarda la raíz de los pagos, que ata el texto entero (sección 5, punto 5): da igual quién enseñe unas cuentas, o dan esa raíz o no son esas. Un
puesto al que le falten las pide a los demás y las acepta de cualquiera. Las guardan todos los nodos (sección 9): basta con que las conserve una persona. Mientras una época `<= e − 7`
aún se pueda pagar, o no aparezcan las cuentas de la de referencia, no se sabe `H(e)`: no se ofrecen repasos ni se cierra `e`.
**Cuentas perdidas.** Un puesto que lleva 12 DIA buscando unas cuentas, con otros cinco al menos contestando y sin que las enseñe ninguno, las da por perdidas: `H(e)` queda vacía, el
resumen de `e` dice `ref=-<k>` y en esa época solo cuenta lo que digan los árbitros. Lo decide cada puesto por sí mismo y hacen falta seis en el mismo caso: con que las enseñe uno, no
pasa. No da historia ni puntos a nadie, y quien arbitra entonces ya podía pagar lo que quisiera. Si aparecen más tarde, valen para las épocas aún sin cerrar.

Los tres pueden repasar, y los tres cobran. `GET /v1/repasos/{T}/{nodo}` devuelve lo que le toca a un nodo; la puerta une las respuestas de los 9.
Nadie pierde nada por no repasar. Un nodo dedica a repasar como mucho una cuarta parte de su tiempo. Si al entregar lo suyo aún no ha repasado nada en ese turno, hace uno con todo lo que quede: a un ordenador lento no le cabe en la cuarta parte.

**Qué vale cada repaso.** El veredicto que cuenta es el que sale de los números del dictamen y del `w` declarado en el recibo (MOTOR, sección 6);
si no es el mismo que dice el texto, no cuenta. Un dictamen vale si es final, su autor es uno de los tres, habla de `q(r)`, su `turno` es el del recibo y tiene el mismo número
de fichas. Un arbitraje vale igual, pero de cualquier intento. Lo que no vale no cuenta para nada: ni vota, ni cobra, ni se desmiente.
- Si alguien firma dos que valen sobre lo mismo (nodo y recibo; árbitro, recibo e intento), cuenta el de menor id.
- Un árbitro no repasa además como voluntario: un dictamen firmado por la clave de un árbitro no vale. Ya tiene su voz y, si dijera lo mismo en los dos, el cuerpo
  y el identificador serían iguales.
- `lp` lleva un byte por ficha. Las cuatro medidas (`suma_m`, `suma_w`, `suma_e`, `max_d`) son enteros obligatorios de 0 a 2^40, y `suma_e` no pasa de `suma_w + 1`. Si no, no vale.
- Un recibo no válido, o que no cuenta por haber otro del mismo turno, ni se repasa ni se anula. Uno válido con `P(r) = 0` no se repasa, pero se puede anular.

**Quién arbitra.** Las claves de `arbitros` de `red.json` y los nueve puestos. El arbitraje de un puesto lleva su número en `puesto` y sus acuses solo cuentan si quien lo firma lo
ocupaba a esa hora. Hay una voz por clave de `red.json` y una por puesto, aunque cambie de manos.
- **Mandan seis puestos.** Lo que digan igual seis puestos distintos está por encima de todo. Menos de seis no cuentan para nada: ni avalan, ni anulan, ni desmienten. Seis puestos ya
  pueden pagar lo que quieran y menos no: así, arbitrar no da a nadie un poder que no tuviera. Si no hay seis iguales, deciden los de `red.json`.
- El programa de un puesto no gasta cálculo en esto mientras hable alguno de `red.json`. Empieza cuando callan 1 DIA. No es una regla de las cuentas.
- Si en `red.json` hay varios, se reparten el trabajo: el recibo `id` es del número `u64(SHA-256("rv1/reparto" ‖ id)[0:8]) mod n` de la lista. Por cada DIA que pase sin que nadie
  lo mire, lo puede coger también el siguiente. Los puestos no se reparten nada: miran todos lo mismo y en el mismo orden, porque hacen falta seis.

Lo que dicen los árbitros de un recibo. Cada voz dice una sola cosa: `mal` si lo dice de algún intento; si no, `bien` si lo dice de alguno. En un empate no manda nadie.
- El árbitro **anula** un recibo si dice `mal` de cualquiera de sus intentos. Con varios en `red.json`, si son más los que dicen `mal` que los que dicen `bien`.
- El árbitro **avala** un recibo no anulado si dice `bien` de `q(r)`. Con varios en `red.json`, si son más los `bien` que los `mal` de ese intento.
- El árbitro **desmiente** un dictamen del mismo intento si los veredictos son contrarios (`bien` y `mal`) o si las probabilidades por ficha no cuadran:
  `Σ|lp − lp'| > 15·n + 255`. Con varios en `red.json`, manda la mayoría de los que miraron ese intento.

**Repasadores señalados.** Un nodo queda señalado en una época si el árbitro desmiente alguno de sus dictámenes de esa época. No cuenta ninguno de sus dictámenes de esa época:
ni vota, ni confirma, ni pone en duda, ni cobra. Se señala el nodo, no la cuenta. No hay vueltas: primero se mira lo que dice el árbitro en toda la época, después se quitan los
dictámenes de los señalados y al final se cuenta:
- `votos(r)` = dictámenes `bien` menos dictámenes `mal`.
- **Confirmado**: no anulado, y avalado o con `votos > 0`.
- **En duda**: no anulado, ni avalado, con `votos <= 0` y al menos un dictamen o un arbitraje `mal` o `duda`. Si el árbitro lo miró y no lo dio por bueno, no es
  un recibo que nadie haya comprobado.

**Qué se cobra**, por cada nodo y época, con sus recibos en orden de id:
1. Un recibo anulado o en duda no cobra.
2. Si algún recibo suyo de la época está anulado, o si el nodo está señalado, los demás solo cobran si están avalados por el árbitro.
3. Si no, los confirmados cobran `P(r)`.
4. Los que nadie ha comprobado cobran `P(r)` mientras la suma de lo pagado por este punto no pase de 9 veces los puntos confirmados de ese nodo en la época. El que
   no cabe no cobra, y se sigue con el siguiente.

Un nodo sin nada confirmado no cobra nada. Quien inventa una parte no cobra, de media, más de lo que trabajó de verdad, y con voluntarios repasando cobra bastante menos. Pero
mientras repasa solo un árbitro que mira muy pocos recibos, el honrado tampoco cobra todo lo suyo, y ahí inventar la mitad entre muchas identidades de unos diez recibos da 1,6 veces más: `pruebas/trampas.py` lo mide.
Sin arreglar, en esa simulación y con la campaña definitiva: llevar a la IA, con un cambio pequeño, a escribir texto que casi se adivina entero (de 2,7 a 2,9 veces; 2 de ellas las da también
adivinar los ejercicios de verdad, que no es trampa) o texto libre (1,4 veces), y elegir entre 50 identidades la lista de ejercicios que mejor paga (de un 9 a un 23 % más).

**Repasos.** Un dictamen que vale, de un nodo no señalado, cobra `p` de `q(r)` si dice `bien` y el recibo cobra, o si dice `mal` y el recibo está anulado. La empresa tampoco
cobra por repasar: su dictamen cuenta como los demás. Los de cero puntos no salen en el resumen.

**El árbitro** repite `q(r)` alternando dos listas: los recibos en duda, y todos los demás por un orden que sale del azar público y pesa según `P(r)`
(de menor a mayor `u64(SHA-256("rv1/arbitro" ‖ azar ‖ id)[0:8]) / P(r)`). Deja para el final los de los nodos que ya tienen uno anulado o están señalados en la época. No da
preferencia a quien aún no tiene nada confirmado: si lo hiciera, bastaría con trabajar bien una vez. Un `mal` se repite entero antes de firmarlo, y se firma lo que salga la segunda
vez. Si se corta, sigue por donde iba (MOTOR, sección 6); lo que no llega a terminar no dice nada de nadie: el trabajo queda sin avalar, nunca «bueno». Castigos mayores (perder lo pendiente de otras épocas) apagados mientras `umbrales.castigos = false`.

**Entrada.** Todo el mundo puede darse de alta, pero lo que ocupa quien no tiene historia tiene un tope por turno en cada puesto (altas nuevas y bytes de recibos), para que
una avalancha de identidades nuevas no deje sin sitio a quien ya trabaja. Va con lo que dura el turno: en uno de 10 minutos, 500 altas nuevas, 2.000 cambios de alta y 64 MB de recibos sin comprimir. Cada puesto los
baja si el disco o la memoria de su servidor no dan para tanto, y las altas de quien ya tiene historia llevan su propio tope, más alto, y otro por cuenta y DIA. Entre todas las
cuentas con historia tienen reservada cada semana la mitad del servidor (memoria y disco), cada una la parte que le tocó de los puntos de la época de la que sale su historia, sin pasar de la cuarta parte del servidor; y en
cada turno, como mucho, lo que le falta repartido entre los de un día. Lo que pase de ahí va al sitio de los demás, que se reparte por redes de origen: la puerta le dice al puesto una marca de la red (`POST /v1/objetos?de=<16 cifras hexadecimales>`), que no dice cuál es y
solo vale si viene de una puerta de `red.json`; lo de cualquier otro cuenta como de la suya. Son topes de cada puesto y no cambian las cuentas: un objeto que seis acusan es final para todos, y los que lo rechazaron lo
copian. Cuando
al puesto le queda poco disco, el último sitio es solo de quien ya tiene historia. Un puesto no da acuse al dictamen de quien sabe que no tiene historia.

**Acuses.** Un puesto da acuse a lo primero que ve de cada clave única y nunca a dos objetos distintos con la misma:
nodo → (nodo, desde); recibo → (nodo, turno); dictamen → (nodo, recibo); vale → (cuenta, pregunta). El acuse solo dice
«lo guardo y llegó a tiempo»; la validez se decide en las cuentas. Un objeto final se puede entregar después, hasta
`inicioDeEpoca(e+1) + 10 DIA`; desde ahí los puestos solo se copian finales entre ellos, para acabar todos iguales.
Los puestos cambian de manos: qué acuses cuentan entonces, y cuándo se vuelve a abrir la entrega, está en la sección 9.

**Crédito.** Lo recargado por una cuenta (`Caja.cargado`, que solo crece) menos lo gastado en épocas ya pagadas. Un puesto
no da acuse a un vale si, junto a los que ya guarda de esa cuenta sin cobrar, pasa del crédito; los de una misma cuenta los
mira de uno en uno. Un vale con seis acuses se guarda siempre: la última palabra la tienen las cuentas (sección 5, punto 4).

## 5. Cuentas de una época

Se cierran cuando la época está madura: `ahora >= inicioDeEpoca(e+1) + 30 DIA` (algo después si la red acaba de cambiar de
manos: sección 9). Se cierran **todas**, también las que no tienen nada que pagar, y siempre en orden, la más antigua primero.

1. El puesto `(e + intento) mod 9` propone. Antes pide a los demás su lista de finales de la época y la une.
2. Resumen canónico, texto UTF‑8 con líneas terminadas en `\n`:
   - línea 1: `rv1/resumen e=<e> red=<liquidador> u=<u> uso=<uso> meta=<D> ref=<k>`, con `k` = época de referencia de la historia; `h` si es la historia con la que nació la red, `-` si no hay, `-<k>` si sus cuentas se han perdido
   - una línea por recibo final, en orden de id: `r <id> <nodo> <cuenta> <turno> <puntos>`
   - una línea por dictamen que cobra, en orden de id: `d <id> <nodo> <cuenta> <turno> <puntos>`
   - una línea por cuenta con vales finales, en orden de dirección: `c <cuenta> <cargado> <gastado>`
   - si en esta red se paga por enseñar, una línea con la carrera que se paga, `n <carrera> <ultimo> <nota> <M> <T> <u_e> <puesto>`, con `-` en lo que no haya, y
     una por cada cuenta que enseñó, en orden de dirección: `e <cuenta> <unidades>` («Lo que se enseña al modelo», más abajo). `<puesto>` es de cuál de los nueve es la semana, de 1 a 9: el que ocupaba, a la hora que
     lleva su primer apunte, la cuenta que lo firmó, si ese apunte cierra un paso. Es `-` si no ocupaba ninguno, y eso solo puede ser en una que se paga por su nota; y también si después la tomó otra mesa sin la gente («De quién es una semana», más abajo)
   - una línea por cuenta con pago, en orden de dirección: `p <cuenta> <puntos> <nuevas> <uso_pagado>`
   `datos = sha256(resumen)`. El de una época pagada está también en el aviso `Publicado` que tiene el mismo `id` que su `Finalizado`.
   Salen todos los recibos finales de la época, también los que valen 0. Sin alta en ese turno, la cuenta es `-`.
3. `U` = suma de puntos de recibos y dictámenes. Todo cuenta en la época del turno T del recibo. `nodos` = cuentas distintas con puntos.
   `D = max(U, U_epoca_anterior, meta_fichas, 1)`. `U_epoca_anterior` es la suma de los puntos de las líneas `p` del resumen con el que se pagó la época `e − 1`: 0 si no se
   pagó o si se cerró con un informe mínimo.
   `L = Moneda.presupuesto(e)` leído en cadena sin ningún informe pendiente; de una época ya pagada se rehace con `acunadoAntes(e)`.
   Con `perfil.ensenar`, `L` se parte en dos: `L_e = floor(L · parte / 1000)` para enseñar y `L_t = L − L_e` para lo demás. Sin él, `L_t = L` y `u_e = 0`.
   `u_t = floor(L_t · U / D)`, o 0 si `nodos < max(1, min_nodos_pago)`. `u = u_t + u_e`. Lo que no se crea en una parte no pasa a la otra: queda para otras semanas.
   **Si nadie enseña las cuentas de `e − 1`** cuando ya se han publicado las de `e`, `U_epoca_anterior` se saca de lo creado en `e`: `u` es `20` veces menos que lo que creció `Moneda.acunado` (los `acunadoAntes`
   de las dos épocas pagadas), `u_t` es lo que queda al quitarle `u_e` y `u_a`, y `D = floor(L_t · U / u_t)`. Solo vale si es mayor que `max(U, meta_fichas, 1)` y sale la raíz de la cadena. Así se rehace `e`,
   pero que ese número fuera el de `e − 1` ya no lo puede comprobar nadie, y hay que decirlo. Con `u_t = 0` no se puede sacar.
   **Informe mínimo.** Si sale `u = 0`, no se paga a nadie y la época se cierra con `u = 1`, `uso = 0`, ninguna línea `c` y una sola
   línea `p`: `p <fondo> 0 17 0`, donde `<fondo>` es el contrato Fondo (`contratos.fondo` de `red.json`, en minúsculas). Las líneas `r`, `d`, `n` y `e`, `meta` y `ref` salen
   como siempre. Solo si `L = 0`, cuando ya no quede nada por crear, no hay informe: `u = 0`, sin líneas `c` ni `p`.
4. Reparto de `17·u_t`: `nuevas_i = floor(17·u_t · puntos_i / U)`; lo que sobra se da de uno en uno, por orden de dirección. Igual `17·u_e`, con las unidades de cada cuenta. Quien
   está en las dos partes cobra la suma, en una sola línea `p`. Sus `puntos` son solo los de la primera, y 0 si `u_t = 0`: enseñar no da poder para repasar el trabajo de otros.
   **Lo gastado en preguntas.** Los vales finales de la época se cobran en orden de id, a `fichas · 1e18 / 2000` cada uno; de cada cuenta y pregunta, solo uno. Ninguna cuenta
   gasta más que su crédito, `cargado` menos lo que ya gastó según las líneas `c` de las épocas pagadas anteriores: del vale que no cabe entero se cobra lo que quede.
   `uso` es la suma.
   **Qué se destruye** lo dice la cadena: `abierta = Moneda.abiertaEn(inicioDeEpoca(e+1))`. Se lee al hacer las cuentas; han pasado al menos 30 DIA y ya no puede cambiar.
   - Si es falso (la moneda estaba cerrada al terminar la época; en un ensayo, siempre), se destruye todo lo gastado y `uso_pagado` es 0 en todas las hojas.
   - Si es verdadero, se destruye `floor(uso · 30 / 100)`. Lo demás es para las cuentas de quienes contestaron, en proporción a lo que se cobró de sus vales y con el mismo
     redondeo que las nuevas. La cuenta de quien contestó es la de su alta en ese turno, aunque sea con 0 huecos; si no tiene ninguna, ese vale no se cobra.

   Es lo mismo que hace la Caja (`quemaDe`), y tiene que serlo: si las hojas sumaran más que el bote, los últimos no cobrarían nunca.
   Los vales de una época que se cierra con el informe mínimo, o que no se paga, no se cobran nunca: ese saldo sigue siendo de quien los firmó.
   `cargado` es el que declara la propuesta en `cargados`: una entrada por cuenta con vales finales, en orden de dirección y ninguna más.
   Se acepta cualquier `cargado` entre lo que el puesto ya sabía antes de madurar la época y lo que dice hoy la cadena: vetar pide la prueba de un número falso, nunca una lectura posterior.
5. Hojas `(e, cuenta, nuevas, uso_pagado)` en `interno/merkle`, y una más, el sello: `(e, sello, 0, 0)`, con `sello` = últimos 20
   bytes de `SHA-256("rv1/sello" ‖ datos)` y `datos` en sus 32 bytes. No paga nada ni lo cobra nadie: ata la raíz, que es lo que
   queda en la cadena, al texto entero (puntos, recargas y gastos). Un resumen es el auténtico si y solo si la raíz que sale de
   él es la de la cadena. Firma EIP‑712 `Informe`.
   **La cola.** Para demostrar lo pagado y seguir haciendo cuentas basta el final del resumen, desde su última línea `r` o `d`: las líneas `c`, `n`, `e` y `p`. La cola es
   `rv1/cola e=<e> red=<liquidador> antes=<n> estado=<64 hex>\n` y los bytes que van detrás de los `n` primeros, con `n` múltiplo de 64 y `estado` lo que lleva el SHA‑256 tras
   ellos. Siguiendo esa cuenta sale `datos` y, con las líneas `p`, la raíz: se comprueba igual que el texto entero. Ocupa unos 80 bytes por cuenta que cobra (40 comprimida), y no
   170 por trabajo: con 1.000 cuentas, unos 2 MB al año.
6. Un puesto firma solo si tiene todos los objetos (si le falta alguno lo pide por id), si su propia lista
   de finales está incluida en la propuesta, si la carrera que se paga es la que tocaba y si su resumen es idéntico byte a byte.
7. Con 6 firmas cualquiera llama a `publicar`; tras 3 DIA cualquiera llama a `finalizar`; cualquiera cobra
   en nombre de cualquiera con `cobrar`. Un vigilante en cada servidor rehace las cuentas de lo publicado y, en cuanto ve que no
   coincide, reúne firmas de veto y lo manda con las tres primeras, sin esperar al final del plazo. Si el contrato lo rechaza porque un
   puesto acaba de cambiar de manos, vuelve a reunirlas con los titulares de ese momento.

**Por qué se cierran también las semanas sin gente.** Una época sin informe deja dos puertas abiertas. Si la primera sin pagar empezó hace más de 240 DIA, el
contrato deja pedir un puesto caducado a quien haya cobrado una sola semana en su vida. Y las que se quedaron atrás se pueden crear enteras más tarde, una cada 3 DIA:
es lo que se llevaría quien ocupara entonces los puestos. El informe mínimo crea 20 unidades (una moneda son 10^18) y cierra la semana para siempre. Hay una excepción: «Un atasco no se tapa con semanas vacías», más abajo.

**Lo que se pierde.** El trabajo de una semana que no llega al mínimo de cuentas no se cobra, ni entonces ni después, aunque estuviera bien hecho. Queda escrito en
el resumen, con sus puntos. Y cada informe mínimo cuenta como semana pagada cuando alguien pide un puesto caducado (hay que haber cobrado 3 de cada 5): tras muchas semanas sin
gente cuesta más llegar.

**En orden.** Nadie propone ni firma una época mientras otra madura anterior esté sin pagar, y publicarla es motivo de veto. Con una excepción, para que una sola época no
pare la red: el puesto que lleva 60 DIA intentando cerrar una pasa a la siguiente. Cuenta desde que pudo intentarlo, no el tiempo que estuvo apagado, y empieza de cero si un
puesto cambia de manos. Quien vigila admite ese salto cuando hace más de 60 DIA que esa época se podía cerrar.
- Si no consigue hacer sus cuentas, o no cobra nadie en ella, la da por perdida.
- Si hay a quien pagar y son otros los que no dejan, porque la vetan o no la firman, está **atascada**. No la da por perdida: guarda sus trabajos y, cuando no queda otra que
  cerrar, vuelve a insistir en la más antigua. Si se pagara antes una posterior, ya no se podría pagar.

**Un atasco no se tapa con semanas vacías.** Mientras haya una época atascada, ningún puesto propone ni firma un informe mínimo de otra posterior. Tres puestos podrían vetar
todas las semanas con trabajo y dejar pasar las vacías. Cada una cuenta como pagada: retrasa los 240 DIA y sube, hasta 26, las semanas que hay que haber cobrado para pedir un
puesto caducado y para sumar en un rescate (`red silla rescate`). Si más de la mitad de lo ganado fuera de gente con menos semanas, nadie podría echarlos nunca. Sin las vacías, a los 240 DIA basta con haber cobrado una, y sus puestos los puede ocupar otra persona cuando caduquen, si ha ganado más que ellos. Las épocas posteriores
con trabajo sí se siguen intentando: si alguna se paga, el atasco se ha acabado y las anteriores ya no se pagan. El puesto lo dice en su registro y en `problemas` de
`/v1/estado`. Cerrarlas de todas formas lo decide una persona, en cada servidor, con `--cerrar-vacias`.

Una época vetada y sin las ocho firmas que lo impedirían no se vuelve a publicar enseguida, porque cada vez cuesta comisión: tras el veto número n se esperan n DIA, siete como
mucho.

**Nunca por falta de datos.** Antes de proponer o firmar un informe mínimo, cada puesto compara su lista de finales con la de los demás. Quien no
contesta, o anuncia alguno que no enseña, no cuenta como comparado. Un trabajo final lo guardan
seis, así que entre seis que contesten está todo salvo que varios hayan perdido el disco. Como no corre prisa, si falta alguno por comparar se le espera 7 DIA más; después bastan
otros cinco. Con menos no se cierra nada.

Los mensajes de una época se guardan hasta 30 DIA después de cerrarla; los de una que sigue sin cerrar, todo el tiempo. El resumen, la propuesta, las altas y los vales, siempre.

Cualquiera repite todo con `red comprobar --epoca e`, que descarga los objetos de cualquier puesto. Dice `COINCIDE`, `NO COINCIDE` o, si no sale y nadie enseña las cuentas de otra época de la que depende (la
anterior, la de quien repasa o una en la que se gastó), `NO SE PUEDE COMPROBAR`: eso no quiere decir que estén mal, ni tampoco que estén bien.

### Lo que se enseña al modelo

`perfil.ensenar` = `{"parte","meta","receta","vocabulario"}`: de cada 1.000, cuántas unidades son para enseñar; con cuántas fichas a la semana se crean todas; qué carreras se pagan; y el
sha256 del `tokenizer.json` del modelo, con el que se vuelven a leer las respuestas. Sin él, o con `parte` = 0, las cuentas son las de antes, byte a byte.

**Una carrera** es una cadena de apuntes firmados (`mejora/enjambre/cadena.py`). Su identificador es el sha256 de sus ajustes, y cada apunte lleva el del anterior. Un apunte cierra un paso y
dice qué aportes entran, qué dijeron los repasos, a quién se echa y, de cada aporte, el sha256 de lo que escribió. Así, **dicho el último apunte, todo lo demás queda dicho.** La propuesta lo fija:

    "ensenado":{"carrera":"<sha256>","ultimo":"<sha256>","nota":"<sha256>"}      sin él, esa semana no se paga por enseñar

**Qué cuenta en la época `e`.** Los pasos cerrados en ella: los apuntes con `inicio(e) ≤ ms/1000 < inicio(e+1)`. Los repasos y las expulsiones cuentan hasta `ultimo`, que es el último apunte de antes de
`inicio(e+1) + 10 DIA`, cuando se cierra también la entrega de lo demás: así se paga con lo que se supo después, y en los otros 20 DIA los puestos tienen tiempo de juntarlo y comprobarlo.

**Unidades de una cuenta.** `B + min(S, B)`, con `B` las fichas que enseñan de sus aportes repasados y buenos y `S` las de los que no hacía falta repasar (`mejora/premios/LEEME.md`, reglas 1 a 4). `T` es la suma.
En `S` solo entra un aporte sin repasar si la cadena, hasta `ultimo`, lleva ya el azar de su sorteo, no le tocó y después del apunte con ese azar hay al menos dos pasos más. Si no, vale cero, igual que si le tocó y
nadie lo repasó: lo inventado en los últimos pasos se pagaría sin riesgo, porque no daría tiempo a que uno dijera que no cuadra y otro lo confirmara. El sorteo es el de la carrera, en el orden de la cadena: le toca si su número (los 52 primeros bits de `SHA-256("rv1/enjambre/suerte\n" ‖ azar ‖ "\nrepaso\n" ‖ id)`) es
menor que `repasar · 2^52`, si su peso va recortado, si la cuenta no tiene nada repasado y bueno (o se le pasó el plazo a un repaso) y no espera otro, o si `s + f > relevo.sin_repasar · b`: `f` son las fichas que enseña ese aporte, `b` las de los suyos que otro repasó y dio por buenos hasta ese momento, y `s` las de los suyos a los
que ya les salió el sorteo y no les tocó. Así `S` no pasa de `B` y quien trabaja cobra todo lo que hace; y quien inventa se juega siempre tanto como puede ganar. `f` la cuenta la mesa en lo que escribió el equipo y va en el
apunte (`fichas`). Un aporte que no pesa nada cuenta cero, y el de un recién llegado se cuenta una vez, cuando llega. Quien paga las vuelve a contar: **si un apunte dice otras fichas, ese aporte vale cero.** Las carreras
cuyos ajustes no traen `relevo.sin_repasar`, que son las de antes de esta regla, tienen en vez de eso la de como mucho nueve seguidos sin que toque, y se pagan con el mismo `min(S, B)`.
Vale cero todo lo de quien la carrera haya echado, y todo lo de esa semana de quien pusiera alguna nota que no es la del corrector. No cuentan las cuentas de la empresa ni, en una prueba cerrada, las que no
están en su lista. `M` son las milésimas de punto que mejoró el modelo según la nota de la semana, **menos las de la nota más alta de las 40 semanas anteriores que se compare con lo mismo** (con el mismo `antes`), entre 0 y
10.000; sin nota, 0. Así una mejora se paga una sola vez: mientras la IA de todos no cambia, cada nota vuelve a medir todo lo aprendido desde entonces.

    u_e = floor(L_e · min(T, meta) · (10000 + 3·M) / (40000 · meta))      y 0 si enseñaron menos de max(1, min_nodos_pago) cuentas

Si el modelo no mejora se crea la cuarta parte; con 10 puntos o más, todo.

**Qué carrera se paga.** Tiene que seguir la receta: el sha256 de sus ajustes sin lo que puede cambiar cada vez, en JSON sin espacios y con los nombres por orden. Lo que se quita: `id`, `azar`, `nombre`, `banco`,
`ejercicios`, `parte_de`, `sigue_a`, `huella`, `carreras`, `extras`, `relevo.primera`, `relevo.desde`, `relevo.hasta` y `relevo.final`; de `ajustes`, cuánto dura (`minutos`, `pasos_max`, `equipos_al_empezar`, `espera_equipos`) y a qué ritmo (`segundos`, `vuelta`, `huecos`, `atraso`,
`silencio`, `plazo`, `lr`, `subida`, `pasos`, `apartar`, `copia_cada`, `guardar`). Queda fijo lo que decide qué se paga: respuestas y su tamaño, cuánto se repasa y con qué se da por bueno, y el modelo. Y tiene que partir de donde puede (abajo).
En `extras.red` lleva escrito para qué red se abrió: la dirección de su contrato liquidador. Si dice otra, aquí ni se guarda ni se paga, y quien enseña pasa de largo. Si no lo dice, vale: las que abrieron programas
anteriores no lo llevan. Como el identificador de la carrera sale de toda su ficha, lo que firma cada uno queda atado a esa red.
- Si la semana tiene nota aprobada, es la carrera de la nota, y su cadena tiene que pasar por el apunte que se examinó.
- Si no la tiene, solo vale una de esa semana que abriera uno de los nueve puestos: su primer apunte cierra un paso y lo firma una cuenta que entonces ocupaba uno. Si hay varias, la que va antes (abajo). Sin nota nadie ha mirado si enseñó algo, y unas
  cuentas nuevas pueden avalarse entre sí: así, para cobrar la cuarta parte por una carrera inventada hace falta un puesto, y que esa semana vaya antes.

**Cuál va antes.** Con varias carreras de la IA de la red en la misma semana y sin nota, a todos les tiene que salir la misma, y quien tenga un puesto no puede pasar delante con nada de lo que escriba en la suya: ni con más trabajo ni con gente conocida, que
las dos cosas las apunta su mesa. Las horas, en milésimas y con enteros (`interno/libro/orden.go` y `turno.go`; en el segundo programa, `mejora/premios/semana.py`). `I(e)` y `F(e)` son el comienzo y el final de la semana `e`, y `c`, la veinteava parte de una
semana, tres horas como mucho.
1. *De qué semana es.* `D` es cuándo se abrió, `relevo.desde`: lo escribe quien la abre, y va dentro del identificador que firma con su primer paso. Es de la semana `e` si `I(e) ≤ D + c < F(e)`: la que se abre en el último rato de una ya es de la siguiente. Las de
   antes de que empiece la red son de la primera; una que no diga un entero mayor que cero no es de ninguna. Cada carrera es de una sola semana, y tiene que haber cerrado algún paso dentro de ella.
   La que cierra su primer paso antes de `D` no cuadra, y no cuenta: si no, quien tuvo un puesto podría hacer pasar por suya una de cada semana con un primer paso de entonces.
2. *El orden de los puestos.* `A` es el azar de la ronda pública de la hora `I(e) − c`. Para cada puesto `i`, de 0 a 8, `SHA-256("rv1/carreras/semana\n" ‖ A en hexadecimal y minúsculas ‖ "\n" ‖ i)`. Se ordenan de menor a mayor, byte a byte: el primero va el
   primero. Es por número de puesto y no por cuenta. Con `A` = 32 bytes a cero salen, contándolos desde 1, 5, 9, 4, 1, 2, 8, 3, 7 y 6; con 32 bytes `0xab`, 5, 4, 6, 7, 3, 1, 9, 2 y 8.
3. *Cuánto duró.* Su último paso de antes de `F(e)`, y de antes de la hora a la que se mira, menos `D`. Si antes tomó el mando otra mesa con los votos de la mitad del trabajo comprobado o menos, el último de antes de ese relevo. Lo dice el programa que
   comprueba la carrera (`enjambre.cadena comprobar`, el campo `pocos`: la hora del primero). En una carrera de la que se han ido todos basta para eso con el voto de una cuenta que trabajara algo: sin esto, el último del orden alargaba la que se apagó a las
   pocas horas, que iba antes, y se llevaba la semana de los que trabajaron en otra. Si a la mesa la votó más de la mitad, es la misma carrera, también en los primeros pasos.
4. *La lista.* Primero, las que duraron un DIA o más, por el sitio del puesto que las abrió; si son del mismo, antes la de quien lo ocupaba en el último segundo de la semana, después la que más duró, y después, la de identificador menor. Detrás, las que
   duraron menos: la que más duró; después, por el sitio; después, la de quien seguía en él; y después, la de identificador menor. Sin ese mínimo, una que se apaga a las pocas horas dejaría sin cobrar a los de la segunda. Y con él, a una honrada que llegó a
   durarlo solo la adelanta quien va antes en el sorteo. Y si no se mirara quién sigue en el puesto, aquel a quien se lo quitan a mitad de semana se la quedaría desde fuera, con una escrita después y con fecha de cuando lo tenía.
5. *La que vale.* La primera de la lista que cuadra y tiene trabajo comprobado. Si no cuadra, o no hay trabajo de nadie, la siguiente. Si le falta algún fichero se la espera (abajo) y después se pasa a la siguiente. De las que van detrás de la que vale no se
   espera nada. Si ninguna tiene trabajo, la primera que cuadre: paga cero, y no se examina. Hasta que una no se comprueba no se sabe si la tomaron así, y va donde iría si no: al saberlo solo puede ir más atrás.

Mientras la buena dure un DIA, un puesto malo se lleva así las semanas en las que va antes que el que la abrió, y ninguna más: una de cada nueve con un puesto, dos con dos y tres con tres (`docs/limites.md`).

**De quién es una semana.** Del puesto que abrió la carrera que se paga, el del último campo de la línea `n`: de ahí sale después quién tiene historia de enseñar y quién examina. Pero no es de ninguno, y va `-`, si antes de lo que se examina (el apunte de
su nota; si no hay, el último paso de la semana) tomó el mando otra mesa con los votos de la mitad del trabajo comprobado o menos (`pocos`), o con los de más en los primeros pasos, los que dice `relevo.joven` (10), cuando la mitad la junta cualquiera con unas
cuentas (`pronto`). Se paga igual, y no le da historia a nadie. Lo que venga detrás de ese relevo lo pudo escribir a solas quien la tomó. Contándola como de quien la abrió, al puesto que va el primero le bastaba con abrir de cebo una que no diera trabajo
a nadie: los demás servidores dejaban la del segundo por ella, él tomaba el mando de la del segundo, que era la que se pagaba, y se quedaba con su parte de la historia y con la del otro. Un relevo que votó más de la mitad no cambia nada.

**De dónde puede partir una carrera.** De lo ya aprendido que se usara en algún turno de la época (`parte_de`): el `parche` de un manifiesto en vigor, o nada si no lleva. El motor abre un fichero
(`parche.sha256`) y una carrera sigue desde otro con los mismos números, el que salió de entrenar: su sha256 va en `parche.aprendido`. O de donde llegó otra carrera que se podía pagar: así no se pierde lo que se
aprende mientras se decide cambiar el modelo de todos, que lleva semanas. Entonces dice a cuál sigue (`sigue_a`) y la `huella` con la que empieza, y vale si, en este orden:
1. En la cadena de `sigue_a` hay un paso con esa `huella`, cerrado antes que el primero de esta. Si hay varios, cuenta el primero. Si de `sigue_a` hay dos cadenas, vale cualquiera de las dos: quien abrió esta partió de la que tenía él. A quien le falte se la pide a los demás puestos (`apuntes?huella=…`). Sea `w` la época de ese paso.
2. La de `sigue_a` es la que se pagó en `w`: lo dice la línea `n` de sus cuentas, si ya están cerradas. **O**, si no, sigue la receta, la abrió uno de los nueve puestos (o es la de la nota de `w` y su cadena pasa por
   lo que se examinó), y ella misma parte en `w` de donde puede. Se miran así 8 carreras seguidas como mucho.

Que el fichero de `parte_de` dé esa `huella` lo comprueban al empezar la mesa y cada equipo, que lo tienen. Las carreras que abren solos los puestos siguen a la que la mesa de ese servidor llevó hasta el final, si es de la última semana; si no, a la que va antes de la semana más nueva, y de la que empieza, solo si ya ha durado un DIA. Nunca a la que cerró su último paso más tarde, que eso lo elige cualquiera de los nueve; ni a una de una semana posterior, o cuyo último paso todavía no haya pasado (con 300 segundos de margen, lo que admiten las mesas, o un cuarto de DIA si es menos). Y no siguen desde algo que vetaron tres, ni si las notas dicen que no mejora: la suya, si ya ha salido, o las dos últimas que se conozcan de la línea de carreras de la que viene, las dos con `mejora` 0. Entonces parten de lo que usa la red. Quien no tiene los registros de `sigue_a` no dice que no: los pide, y mientras espera.

**El final de una carrera.** Si tiene hora de acabar (`ajustes.minutos` o `relevo.hasta`) y dura al menos `5 · relevo.final` pasos, en un paso que empieza cuando le quedan menos de `final + 1` pasos de `ajustes.segundos`
no entra ningún aporte nuevo, venga de donde venga: solo los que ya esperaban a que se les comprobara. Un apunte que lleve otro no vale. `final` son 3. No cuenta para la receta, y a las carreras que no lo traen, que son
de antes de esta regla, no se les exige. La mesa sigue cerrando pasos aunque no llegue trabajo, mientras quede algo por sortear, algo por repasar o los dos pasos de después de un sorteo.

**Los registros.** Cada puesto los baja, sin que se lo pida nadie, de las mesas que conoce (`mesas` de `red.json` y `--mesas`) y de los demás puestos, y los enseña por su puerta. Comprueba los enlaces, las firmas y
los sha256; con `python -m enjambre.cadena comprobar`, que cada apunte cumple las reglas de la carrera, y vuelve a poner **todas** las notas. Si la cadena de otro se separa de la suya, se queda con la buena
según la regla de la propia carrera, que es la misma para todos (`python -m premios.ramas`), salvo que se separara hace más de 30 apuntes: entonces no cambia. Por encima de eso, si ya se ha pagado con una de las dos, o la nota aprobada de su
semana examinó una de las dos, se queda con esa. La que deja la guarda al lado mientras otra carrera que abriera un puesto haya partido de ella. El azar que publica cada apunte tiene que ser el
de drand, que cada puesto baja y comprueba por su cuenta. Hay topes: 100 GB en total, 48 carreras, doce seguidas de una misma cuenta y un plazo para cada respuesta; de las que no abrió un puesto ni nombra una nota, solo la cadena, cuatro a la vez.

**También los guarda cada puerta, lleve puestos o no**, y los da en `/v1/carreras` y `/v1/carrera/{id}/`: si los nueve puestos cambian de manos a la vez, quien llega los saca de ahí. De lo que está por pagar lo guarda
todo; de lo pagado, cinco semanas de cadena, para que la carrera siguiente pueda probar de dónde parte. Si no le cabe, primero las cadenas y después lo escrito, de lo más viejo a lo más nuevo. A una semana solo la da por
pagada si, además de decirlo la cadena, ya ha podido madurar. Los puestos le preguntan a unas cuantas puertas cada vez, al azar, y a quien le falte algo se le pide lo demás.

**En cuál se está.** Si hay varias en marcha, servidores, mesas y equipos van a la misma. Que la abrió un puesto lo prueba una firma suya: la de su primer paso o, si todavía no ha dado ninguno, la de su mesa cuando
contesta a `GET /cabeza?reto=…`. Que lo digan sus ajustes (`relevo.primera`) no prueba nada. A la hora que dice `relevo.hasta`, la carrera ha acabado, conteste su mesa o no.

De las de la IA de la red que se pagarían, se va a la que se va a pagar (`interno/ensenar/orden.go`). Por este orden:
1. La de esta semana antes que la de la siguiente, que ya se puede abrir en el último rato. De qué semana es lo dice cuándo se abrió, `relevo.desde`, igual que en las cuentas. Una de otra semana, o que ya tendría que haber acabado, va detrás de todas.
2. Las que se abrieron cuando a la semana le quedaba 1 DIA o más: las demás no llegan a durar lo que hace falta para que valga el orden de los puestos.
3. La del puesto que va antes en el orden de esa semana, que es el mismo con el que se paga (`libro.OrdenDeLaSemana`).
4. Si son del mismo puesto, la que se abrió antes; y después, la de identificador menor.

No cuenta nada de lo que diga su mesa: ni los pasos, ni cuánta gente hay en ella, ni si es conocida. La mesa puede ser la de un puesto malo. Se pregunta a las mesas de `red.json` y también a las que conocen las puertas: la que va antes puede estar solo ahí. Quien ve una sola no mira el orden. El azar se pide
a la vez a drand y a las puertas que se conocen (`GET /v1/azar/{ronda}`), porque hay quien enseña en casa y no llega a drand. Vale lo primero que llegue con la firma de esa ronda: una puerta puede no darlo, pero no dar otro. Quien no lo consigue de ninguno elige como en las de una aspirante.

**Quién la abre.** La de la IA de la red, los servidores de los nueve puestos, sin que nadie dé una orden (`interno/ensenar/solas.go`). Desde que acaba la de la semana anterior, una hora antes de que empiece la nueva, le toca al puesto que va en el sitio `k` de su orden, contando desde 0, a los `k · 5` minutos. No se cuenta a los que dicen que no
llevan mesa (`sin_mesa` en `GET /v1/carreras`). Un servidor con varios puestos usa el que va antes.
- *No se le pasa el turno.* Hasta mitad de semana, si vuelve tarde la abre igual, aunque esté en marcha la de uno que va detrás y aunque la esté siguiendo. Así, quien se adelante a los demás no se queda con sus semanas: todos pasan a la del que va antes. Desde mitad de semana solo se abre otra si no se ve ninguna.
  Tampoco se sigue entonces, si hay otra en marcha, con una propia que lleve más de una hora parada: como cuenta lo que dura desde que se abrió, con un paso más le quitaría a la otra lo de toda la semana.
- *Pasados los primeros 45 minutos* espera antes otros 5, y los de quienes van delante, contados desde que deja de ver una que vaya antes: puede ser un corte suyo. Un servidor recién encendido cuenta desde que se encendió.
- *Ver una* es que conteste su mesa, o que avance en los registros que enseñan los demás puestos: que haya cerrado un paso en la última hora. Quien vuelve a los dos días y no llega a su mesa no abre otra enseguida. Pero los registros solo hacen esperar un DIA: si en todo ese rato no ha contestado su mesa ni una vez, es como si no la viera, porque a la gente le pasará lo mismo. Si contesta una vez, se vuelve a contar desde ahí. Pasados los primeros 45 minutos, no abre hasta haber preguntado una vez a todos por sus registros.
- *Si se deja una por otra* se guarda entera un DIA. Si la nueva se pierde, porque su mesa se va en los primeros pasos y nadie puede relevarla, se vuelve a la de antes por donde iba. Después, y hasta que acaba la semana siguiente, quedan sus registros y lo último que aprendió, de tres como mucho: si al final es la que vale, es lo que se examina.

En el último rato de la semana, entre que se puede abrir la siguiente y que acaba la de ahora, los servidores no abren ninguna. Tampoco antes de la primera semana, hasta una hora antes de que empiece la red.

**Con varias de una aspirante**, que las abre cualquiera, no cuentan las que llevan menos de la mitad de pasos que otra, según las mesas de los puestos; de las demás, primero las que ya avanzan, la que cerró antes su primer paso; después, la que se abrió antes. Pero antes de eso se mira quién está en cada una. **Gente conocida** de una semana (`libro.Conocida`) es la que tiene historia de enseñar, con su media (apartado de las aspirantes), y mientras no la tenga nadie, la de la
lista con la que nace la red (`historia` de `red.json`), con sus puntos. Después, mientras falten puestos por abrir su primera semana, la lista ocupa su sitio, igualada a una semana normal, y pesa un poco menos cada semana hasta la 52. Con `n` épocas que cuentan, `N` la normal, `L` los puntos de la lista y `ΣL` su suma:

    conocida(cuenta) = su historia + ⌈L · N · (9 − n) · (52 − e) / (ΣL · 52 · n)⌉        el segundo sumando, solo si n < 9 y e < 52

Así, quien abre siempre desde que nace la red no es el único conocido: tiene una parte de nueve, y no todo. Se redondea hacia arriba porque, si no, con una semana de tres unidades dejaría a cero a toda la lista. No cambia lo que se cobra, que sale solo de la historia; ni quién examina, que va por puestos y no por la suma (sección 10). Cada persona está en una sola carrera: en la que más entregas ha firmado; si son las mismas, en la de la última; y si no ha entregado nada en ninguna, en la que abrió. El **apoyo** de una carrera es la suma de lo que enseñaba la gente conocida que está en ella, y se va a
la de más apoyo. Contra la carrera que abrió quien presentó a la aspirante (según la primera presentación que guardan más puertas) el apoyo de otra se cuenta sin la persona que más pesa, y vale cero si no llega a la décima parte de toda la gente conocida; y en empate, va primero la de quien la presentó. Cada ordenador
lo saca de las cuentas pagadas que guarda; si le faltan todas, no conoce a nadie. De quien no ha entregado nada en ninguna cuenta también lo que ve él: la mesa que lleva la suya, quién ha entrado en ella, y quien enseña, a sí mismo.

En las de cualquiera, un equipo cuyas mesas contestan que van por otra carrera busca al momento; si no contestan, a los tres minutos. Si en cinco minutos no consigue entrar, o si ya está dentro y en diez la mesa no contesta cuando le pide trabajo, se va a otra que se pague, y
en media hora no vuelve. A quien la mesa le dice que espere su turno no se le cuenta ese tiempo.

**Antes de firmar**, un puesto mira que la nota sea la aprobada, que esa carrera se pueda pagar, que `ultimo` sea de antes del cierre y que no le falte ningún apunte que él conociera (se perdona lo que supo
hace un momento, como con los trabajos), y, si no hay nota, que esa carrera sea de esa semana y que no conozca otra que vaya antes, o una con trabajo si la de la propuesta no tiene ninguno. Si a la propuesta le falta algo que él tiene, contesta 409 `faltan_registros` con el identificador de la carrera y, detrás, el del último apunte que tiene él, y quien
propone se la pide. Los números de la línea `n` salen de sus propias cuentas.

**Pasado el plazo, manda quien propone** (`interno/asiento/propone.go`). Quien abre una carrera puede firmar dos cadenas distintas y enseñar una a unos puestos y otra a los demás. Cada uno seguiría la suya, y nunca se juntarían seis firmas. Ninguna regla que compare las
dos lo arregla: todas las cuentas de esa carrera son suyas, así que puede tener preparadas mil, cada una mejor que la anterior, y enseñar una nueva a la mitad de los puestos antes de cada intento. Por eso, desde 3 DIA después de que la semana se pueda cerrar (el plazo de
«Si faltan registros»), quien revisa una propuesta:
1. *Hace las cuentas con la cadena que dice la propuesta*, aunque la suya sea otra, si cumple todo lo demás: se la pide a quien propone o, si no contesta, a los otros, comprueba sus reglas, el azar y todas las notas, y mira que esa carrera se pueda pagar. La guarda al lado; la que sigue él no cambia.
2. *Mira cuál va antes con las cadenas de quien propone.* Si para él va antes otra carrera, y de esa quien propone sigue una cadena distinta que también se podría pagar y con la que va detrás (no dura un DIA, o no tiene trabajo), firma. Si no, contesta `faltan_registros`. Quien propone hace caso
   si la suya no la puede pagar, porque le faltan ficheros o no cumple las reglas, o si a la que propone le falta el final: pide la del otro, la comprueba y propone esa.
3. *Dice siempre lo mismo.* Lo primero que le sale a un puesto pasado el plazo es lo que propone, y lo que exige a los demás, hasta que la semana se paga. Lo que le enseñen después no lo cambia, salvo una nota. A lo que le diga un mismo puesto cuando propone le hace caso dos veces por semana.
4. *Comprueba como mucho seis cadenas distintas de las suyas* por lo que proponga un mismo puesto en una semana. Lo que no dé tiempo a comprobar mientras dura la petición se acaba aparte, y vale para la vez siguiente.

El primer puesto honrado al que le toca lo paga, y el malo, cuando le toca, solo pierde su intento. Antes de ese plazo no cambia nada. Unas cuentas ya publicadas se miran igual: cuenta cuándo se publicaron. El plazo de esta regla es el de la red: no empieza de nuevo para quien acaba de ocupar un puesto.

**Si faltan registros** de una carrera que habría que pagar, o de una que va antes que la que se pagaría, se espera hasta 3 DIA más allá de la madurez o, si el puesto se ocupó después, desde que se ocupó; en ese caso se espera también si de esa semana no se conoce ninguna carrera. Con un DIA de segundos, que es solo de pruebas, son 20 DIA o un cuarto de hora, lo que sea menos. Después se paga la siguiente de la lista o, si no hay ninguna, la semana se cierra igual, con esa parte a cero: `n - - - 0 0 0 -`. Un puesto recién encendido no dice
que no hubo carrera hasta haber preguntado a todos. Con el fichero de la nota aprobada pasa lo mismo, y con el de cada una de las anteriores que se le pueden restar: si pasados esos 3 DIA no lo da nadie, la semana se cierra como si esa nota no
existiera. Para saber si una carrera puede partir de otra, no conseguir la nota de una semana ya cerrada no para nada.

Lo que escribieron los equipos se borra cuando se borran los trabajos de esa semana. Un servidor con poco disco no espera tanto: deja de guardar lo de una semana pagada, y lo de una que ya ha comprobado con todo
lo que entra en ella; lo que sacó de ahí se lo queda. Ocupa unos 0,43 bytes por ficha, comprimido.

## 6. Preguntas de personas

1. Quien pregunta crea `id` (32 bytes al azar, hex) y elige un contestador: uno de `red.json` o cualquiera con un anuncio vigente («Quién contesta», abajo).
2. Cierra `{"mensajes":[{"rol","texto"}],"max_fichas","t_mil"}` con `cifrado.Cerrar(clave_x, id, …)`. El cifrado no esconde el
   tamaño: antes de cerrar, el JSON se rellena con espacios al final hasta un múltiplo de 512 bytes, y con el relleno no pasa de 65.024.
3. `POST /v1/preguntas {"id","nodo","enc","ct"}` (base64url) a una puerta. 202 aceptada, 429 espera, 503 sin equipos, 404 `equipo_desconocido` si ese equipo no está en
   `red.json` ni se ha anunciado allí, 409 `repetida` si ya tiene otra distinta con ese número para ese equipo.
   Una puerta distingue las preguntas por número **y** equipo: con el número solo, quien lo viera pasar lo ocuparía en las demás con una respuesta o una pregunta
   suyas. Un 409 no es «ya la tenía»: el cliente cierra la pregunta con otro número, seis como mucho por equipo, y la primera puerta que vio el que ha salido mal
   pasa a ser la última durante una hora. Hace lo mismo si por todas partes llega algo que no se abre. Quien contesta no apunta el número de una pregunta que no puede abrir.
   Como mucho esperan dos preguntas de una misma red de origen (/24 o /48) por equipo, contando aparte las pagadas, y las de redes
   distintas salen por turnos: en cada vuelta, una de cada red, y antes quien no ha tenido turno en los últimos cinco minutos. Si en una puerta solo esperan
   redes que ya lo han tenido, las guarda de uno a cuatro segundos desde que el equipo queda libre, por si en otra puerta espera alguien que no. Quien pregunta
   mucho espera; no quita el sitio a los demás. Las puertas no se dicen unas a otras quién pregunta: la primera vez, quien lo hace por todas a la vez puede
   tener una respuesta seguida por cada una.
   **Por qué puerta.** La elige quien pregunta. No usa las que el equipo dice que son suyas (`suyas`, en su anuncio) ni las que solo nombra él. De las demás, la primera vez una al azar, y después la misma
   mientras conteste. Que el equipo espere en una no la descarta: si contara, le bastaría con anunciarlas todas menos la suya. Por una suya, quien contesta sabría qué se pregunta y además desde qué conexión:
   si no queda otra, el programa lo dice antes de mandar nada y hace falta que la persona diga que sí.
   **El relevo.** Si el equipo no espera en esa puerta, ella lleva la pregunta, cerrada como le ha llegado, a una de las de su anuncio: `POST /v1/preguntas?relevo=1`, a tres como mucho, y copia de vuelta el
   flujo (`GET …/flujo?relevo=1`). Con `relevo=1` no se lleva a una tercera. La primera puerta sabe desde dónde se pregunta y no qué; la segunda, ni una cosa ni la otra. De una puerta conocida se admiten
   ocho veces más preguntas que de una persona. A la que contesta `equipo_desconocido`, quien pregunta le enseña el anuncio y repite.
4. El contestador la recoge por sondeo, la abre, elige `sal` y devuelve trozos cifrados numerados. El sondeo dice en `puerta` el nombre con el que ha
   llegado a ella (el de su dirección, con puerto si lo lleva) y ninguna puerta admite el que es para otra: si no, una puerta tramposa repetiría en
   las honradas los que recibe y se quedaría con sus preguntas. Una puerta sabe su nombre por la conexión cifrada (el que se pidió al abrirla o, sin
   nombre, su dirección numérica); la cabecera `Host` solo vale sin cifrado, en la red de pruebas. Un servidor detrás de un reparto de direcciones no
   sabe la suya: en `red.json` tiene que ir por su nombre. El contestador sondea hasta doce puertas: ocho sitios son para las de `red.json` y las que
   apunta su dueño, y quedan siempre cuatro para las que encuentre en el `Registro` o le digan otras puertas. Si faltan de las primeras, su sitio pasa
   a las demás. De esas cuatro conserva sitio la que trae preguntas; las otras cambian cada media hora. Así, quien anuncie cientos de puertas no lo
   deja sin las buenas. La puerta de la que salió la última pregunta, si no es de las fijas, espera un segundo antes de poder dar otra. Una que
   entrega cuando se le ha dicho `libres: 0` cuenta como averiada, salvo lo que sigue.
   Mientras contesta, el equipo dice `libres: 0` y `pagadas: 1`: una pagada se le da en cuanto llega a cualquier puerta, y la pone la siguiente. Si esperase a
   quedar libre, se quedaría con lo primero que le diera una de sus puertas, y podría ser una sin pagar. Guarda una pagada como mucho; tras tres seguidas dice
   `pagadas: 0` hasta contestar una sin pagar o hasta estar cinco segundos libre, que es que no esperaba nadie. Que está pagada lo dice la puerta, así que a
   las que no son fijas no se les pide otra mientras contesta una pagada.
   Cuando cambia lo que le cabe, el equipo vuelve a pedir sin cortar la petición de antes: la puerta la cierra al llegarle la nueva, y si ya traía una pregunta, se
   contesta. También al cerrar, o al pasar a otra IA: antes termina las que tiene y las que le estuvieran dando. Mientras abre la nueva sigue pidiendo con
   `libres: 0`: las preguntas esperan en las puertas, tres minutos como mucho.
5. `GET /v1/preguntas/{id}/flujo?nodo=<equipo>&desde=n` (SSE). Sin `nodo` se da la que entró por esa puerta o, si no, la primera que llegó con ese número.
   Eventos: `sal {"sal"}`, `trozo {"n","ct","fin"}`, `error {"codigo"}`, `espera {"segundos"}`; comentario `: sigo` cada segundo. Los trozos cifrados se guardan 5 minutos.
   Texto claro de cada trozo: `{"t":"texto","fichas":n}` (las escritas hasta ahí); el último, `{"fin":"eog|largo|bucle","modelo":"…","fichas":n}` o, si el equipo
   no puede con ella, `{"fin":"error","codigo","detalle"}`. Cada trozo se rellena con espacios al final hasta un múltiplo de 64 bytes antes de
   cifrarlo: sin eso, los tamaños dirían el largo de cada palabra. Códigos de una puerta: `sin_equipos`, `llena`, `caducada`,
   `sin_respuesta`, `equipo_caido` y `demasiado_larga`. Solo el último trozo descifrado cuenta como respuesta del equipo: lo
   que diga una puerta es una pista.
6. Si la puerta cae, el cliente sigue por otra desde el último número. Quien pregunta y quien contesta prueban las puertas en
   el mismo orden, de menor a mayor `SHA-256(id ‖ "|" ‖ url sin barra final)`, y así se encuentran. Nunca se reenvía a otro responsable
   sin un nuevo permiso de la persona. Los textos solo viven en memoria. Ruido con marca pública (ver MOTOR).
7. Pagar para pasar antes, si la persona quiere: la pregunta lleva `"paga":{"cuenta","firma"}`, con `personal_sign` de la cuenta
   sobre `rv1/paga\n<liquidador>\n<id>\n<nodo>`. La puerta pide crédito para 1.024 fichas (0,512 monedas) por cada pregunta
   pagada sin terminar de esa cuenta, dos como mucho. Cuenta el crédito que reconocen al menos 6 puestos. Si no puede ser, 402
   `firma_paga`, `sin_credito` o `debe`, y la misma pregunta se puede enviar sin `paga`. Las pagadas salen antes, también que las que
   esperan en otras puertas (paso 4); después de tres seguidas que se hayan adelantado a alguien sale una sin pagar. La respuesta y la IA son las mismas.
8. Al terminar, la cuenta firma un vale por las fichas escritas, o por las leídas si se paró antes: nunca más de 1.024 ni más que
   los bytes del texto + 4. Si en 2 minutos no hay vale final, esa puerta no le deja pagar otra (`debe`) hasta que llegue o pase
   1 hora. No se debe una respuesta que falla o que acaba sin escribir nada (`vacia` en el último trozo), y se perdonan dos por hora
   que nadie llegó a leer.

### Quién contesta

**El anuncio.** `contestador {"v":1,"red","nodo","cuenta"?,"firma_cuenta"?,"clave_x","responsable","contacto","pais","puertas"?,"suyas"?,"ms"}`, firmado por la clave del equipo.
Los campos van en ese orden, sin espacios, y los opcionales no se escriben si están vacíos. Vale si lo cumple todo (`contestadores.Revisar`):
- quien firma es `nodo`, y `red` es esta;
- `ms` no va más de 2 minutos por delante ni tiene 24 h;
- no pasa de 2.048 letras en base64url: una lista llena de los más grandes pesa algo más de 1 MB;
- `responsable` (2 a 80 letras), `contacto` (2 a 160) y `pais` (dos mayúsculas) están escritos, sin letras que no se ven (`Default_Ignorable_Code_Point` y U+2800), sin
  espacios de más y sin mezclar alfabetos que se confunden;
- `clave_x` es una clave X25519 de 32 bytes con la que el cifrado protege algo;
- si dice `cuenta`, `firma_cuenta` es su firma de `rv1/cuenta\n<nodo>`, la misma que en un alta. Es donde cobra lo que gastan las personas en sus respuestas. Sin esa
  firma, cualquiera presumiría del trabajo de otro;
- `puertas`, doce como mucho, son `https`, públicas y sin carpetas (`https://nombre` o `https://nombre:puerto`, en minúsculas): en las que espera preguntas ahora y le admiten. Está firmado para que se le encuentre sin preguntar a todas, y para
  que una puerta no pueda decir que está donde no está;
- `suyas`, tres como mucho y con la misma forma: las puertas que lleva quien responde del equipo. Quien pregunta no entra por ellas sin que la persona lo acepte. No se puede comprobar que las diga todas.

En una prueba cerrada, además, la cuenta tiene que estar en `cuentas_admitidas`. El de `ms` mayor sustituye al anterior. El equipo firma otro cada 8 h o cuando cambian
sus puertas, y lo entrega a cada una en la que espera. Los de `red.json` se anuncian igual, y para ellos no es obligatorio.

**Quién es quién.** El nombre lo elige quien se anuncia: no demuestra nada. A un responsable lo identifica su `cuenta` o, si no dice ninguna, `nodo`; con la misma cuenta
y el mismo país, varios equipos son del mismo. A los de `red.json` los identifica su nombre allí, y sus claves son las de allí. El código que se enseña son
las diez primeras cifras de su dirección y las diez últimas. Si dos nombres se leen igual (sin mayúsculas, acentos ni signos, y cambiando cada letra por la corriente a la
que se parece según la tabla de Unicode, UTS #39) se marcan **los dos**, porque nadie sabe desde fuera cuál es el bueno. No se marca al de `red.json` ni al que la persona
ya eligió.

**El reparto.** Las puertas se copian los anuncios cada minuto (cada 2 s en local), de ocho puertas al azar en cada vuelta, y cada una comprueba todo por su cuenta. Una
puede esconder uno, pero no inventarlo ni cambiarle la clave: basta con que otra lo enseñe. Al copiar dicen dónde están (`?soy=`): la otra las visita una vez y las
recuerda si saludan con su firma y con ese nombre. Así una puerta nueva se da a conocer sin apuntarse en el `Registro`.

**Un servidor cuenta como uno** (`enlace.Servidor`), tenga los nombres y los puertos que tenga: es su red de internet (/24 o /48) y, si no se sabe, su dominio. De uno solo
se recuerdan tres puertas. Una puerta recuerda 300 que le han dicho; si están todas ocupadas, la que llega entra en el sitio de una del servidor que más tenga o, si todos
tienen las mismas, de una al azar. A quien pregunta le dice cien, cada vez otras.

**Que nadie llene la lista.** Cada puerta guarda 512 anuncios como mucho y 16 de una misma cuenta. 256 sitios pueden ser de equipos «nuevos»: ocho por red de origen (/24 o
/48) y 64 por cada servidor del que se copian. Quien ya tiene trabajo pagado (`Caja.semanas(cuenta) > 0`) puede ocupar hasta 384, 32 por red de origen: los otros 128 son
siempre para quien acaba de llegar. Los topes valen al entrar y también al cambiar de cuenta o empezar a contar como alguien con trabajo pagado. Si no hay sitio, el que
llega entra en el de uno que lleve más de veinte segundos sin estar conectado allí; si lo están todos, pierde uno quien más tenga (la red o el servidor, entre los nuevos; la
cuenta, entre los demás), y solo si nadie tiene más que él se contesta 429.

La cadena se lee para saber quién tiene trabajo pagado con dos topes: ocho cuentas seguidas por red de origen y otra cada cinco minutos y, entre todos, 40 seguidas y otra
cada dos segundos. Así quien inventa cuentas gasta sus lecturas, no las de los demás. A quien vino copiado de otra puerta, o cuando no quedaban lecturas, se le mira después:
al traer él mismo su anuncio o, sin prisa, cada minuto.

**Que nadie llene la memoria** (`puerta/sitio.go`). Las respuestas a preguntas que no entraron por una puerta las puede inventar cualquiera. Tienen un sitio aparte, un octavo
de la memoria, con un tope por red de origen (2 MB de 256) y por equipo (16, o 64 si tiene trabajo pagado). Lo que entra por esa puerta para equipos nuevos no pasa de la
mitad, y un octavo queda siempre para los de `red.json`. Al llegar a un tope se tira lo más viejo de la red de origen que más ocupe, antes lo que nadie lee y lo que ya ha
acabado. Quien aparece tiene menos sitio, nunca la puerta cerrada.

**Encontrar la red.** Quien pregunta conoce las puertas que ya le han servido (guardadas), las de `red.json`, las que apunta la persona, las del `Registro` y las que
nombran otras puertas y los propios equipos. Las prueba por ese orden, antes las que contestan, y de diez que pregunta a la vez solo seis pueden ser de `red.json` si
conoce otras: si todas esas se callaran a alguien, basta con que otra lo enseñe. Antes una de cada servidor, y si contestan menos de tres servidores busca más. Ninguna hace
falta que sea de fiar. Tampoco una con miles de equipos falsos tapa lo que enseñan las demás: de cada puerta se miran 600, se recuerdan 2.048 y, si no caben, se olvida uno
del servidor que más ha traído, nunca el elegido. Con más de 30 conectados, salen por turnos de los servidores que los enseñan. A una lista larga se la espera hasta diez
segundos mientras vaya llegando.

**El `Registro`.** Apuntar una puerta cuesta céntimos y cualquiera puede apuntar miles que no existen. Por eso ningún programa usa las primeras de la lista: las lee todas (si
pasan de 3.000, las últimas y páginas al azar), saluda a cien a la vez con segundo y medio de espera, se queda con las que firman su nombre, de servidores distintos, y
recuerda un día en el disco cuáles no contestan.

**Elegir.** Se pregunta a quien eligió la persona. Solo ella lo cambia: lo elegido se vuelve a leer del disco antes de cada pregunta, así que vale lo último que dijo en
cualquier programa abierto con la misma carpeta, también para un puente que ya estuviera en marcha. Un número de la lista solo vale si alguien va a ver el nombre y decir que
sí; en una orden que pregunta sola hace falta el código. Si no ha elegido, la página propone al primero de `red.json`, y `red preguntar` enseña la lista y no pregunta a nadie.
Antes de la primera pregunta a cada responsable, ella lo acepta. Si no contesta, se le dice y se le cuenta cuántos otros hay; **nunca** se cierra la pregunta para otro
sin que ella lo elija. Se guarda lo que aceptó: si el mismo responsable cambia de nombre o de contacto, se le vuelve a preguntar. Antes de elegir ve nombre, contacto,
país, si viene en `red.json`, el código de su dirección y desde cuándo lo conocen, como poco, más de la mitad de los servidores que han contestado, y nunca
menos de dos (nadie lo firma), con el aviso de que quien contesta lee la pregunta y nadie ha comprobado quién es. Lo hablado con un responsable no se envía a otro.

**Lo que no se comprueba.** Qué IA usa de verdad quien contesta, qué hace con lo que lee y si es quien dice.

## 7. API HTTP

Errores: `{"error":"codigo","detalle":"texto claro en español"}`. Cuerpos hasta 64 KB salvo recibos (gzip, 2 MB
sin comprimir). Límite por IP. CORS abierto en lo público. Ninguna conexión saliente a direcciones internas.

**Cuerpos.** Puertas y puestos los reciben igual (`enlace.Entrada`), sin fiarse de lo que anuncian. Un cuerpo ocupa memoria según llega. Tiene 5 o 6 s para
empezar y uno más por cada 16 KB recibidos; con menos ritmo se corta, y también si se para esos 5 o 6 s. Se descomprime cuando ha llegado entero, si cabe en una
memoria común con tope; si no, 503 (`llena` en una puerta, `ocupado` en un puesto) y se prueba en otro sitio. El gzip lleva un solo miembro y dice bien su
tamaño. Una red de origen no puede llenar esa memoria, y una cuarta parte es solo para cuerpos de hasta 64 KB ya abiertos, como las preguntas. Lo que manda una
red, ya abierto, no pasa de 30 MB seguidos y 600 KB por segundo en una puerta, o 60 MB y 1 MB por segundo y cuatro envíos a la vez en un puesto; si pasa, 429.
Los servidores de las puertas de `red.json` no tienen esos límites y sí una memoria aparte, que en un puesto comparten con los otros puestos: un ataque de fuera
no frena los trabajos que traen las puertas ni las propuestas (hasta 96 MB abiertas: la lista de un millón de finales). Un servidor admite 256 conexiones por
dirección de internet y 8.000 en total; al llegar al tope cierra las paradas más antiguas. Las direcciones solo están en memoria y no se escriben en ningún
registro.

**Puerta**
- `GET /v1/hola?reto=<hex>` → `{"sobre"}` de tipo hola firmado por la puerta. Con `&nombre=1` lleva también `puerta`, el nombre por el que se la ha llamado:
  dos direcciones que saludan con la misma firma son la misma puerta solo si cada saludo dice el suyo. Si no, una puerta podría repetir el saludo de otra
  para que dejaran de usarla.
- `GET /v1/red` → `{"red":<red.json>,"modelo":"<sha256 del manifiesto con el que se contesta ahora>","ahora_ms","turno","version"}`
- `GET /v1/ficheros/{sha256}` → manifiesto, campaña o banco (contenido fijado por su resumen). También la última versión del programa que han aprobado los
  puestos: su ficha y sus paquetes (sección 10). Estos salen del disco, admiten `Range` y no se dan más de 64 a la vez: 503 `llena`.
- `POST /v1/objetos` `{"sobre":Sobre}` (nodo, recibo, dictamen, vale) → la puerta lo reparte a los 9 puestos →
  `{"id","acuses":[Sobre…]}` (puede traer menos de 6; el nodo reintenta por otra puerta).
- `POST /v1/finales` `Final` → `{"guardado_en":n}`; con `?con=objeto` lleva además `"sobre"`, el objeto entero (sección 9).
- `GET /v1/colas` → `{"puestos":n,"epocas":{"<e>":m}}`: cuántos puestos contestan y cuántos tienen las cuentas de cada época pagada.
  `GET /v1/epocas/{e}/cola` → `{"cola"}`; `POST /v1/epocas/{e}/cola {"cola"}` (hasta 8 MB) → `{"guardado_en":n}`. Quien la recibe comprueba la raíz en la cadena.
- `GET /v1/arbitrajes/{e}/{nodo}?desde=<ms>` → `{"piezas":[Final con "sobre"]}`: lo que dicen los árbitros de los trabajos de ese nodo, con sus acuses.
- `GET /v1/sillas` → `{"sillas":[{"silla","quien","desde","url","sobre"}]}`; `POST /v1/sillas {"sobre"}` → `{"nuevo"}` (sección 9).
- `GET /v1/contestadores[?soy=<url>]` → `{"contestadores":[{"nodo","sobre","desde_ms","en_linea","espera_s"}],"puertas":[…]}`: los anuncios vigentes, primero
  los de quien tiene trabajo pagado, y otras puertas que han contestado a esta en la última hora (cien como mucho, cada vez otras). `sobre` es `null` en los de `red.json` que no se han
  anunciado. Solo está firmado `sobre`. `POST /v1/contestadores {"sobre"}` → `{"nuevo"}`; lo puede traer cualquiera. Errores: `tamano`, `mensaje`, `forma`,
  `otra_red`, `firma`, `hora`, `caducado`, `datos`, `clave_x`, `cuenta`, `cerrada`, `puertas`, `viejo`, y con 429 `por_red`, `por_cuenta` y `lista_llena`.
- `GET /v1/mesas` → `{"sobres":[Sobre],"mesas":["http://…"]}`: dónde hay mesas de carreras abiertas (`mejora/enjambre`), para quien quiera enseñar. `mesas` es lo
  mismo ya abierto. `POST /v1/mesas {"sobre"}` → `{"nuevo"}`: sobre de tipo `mesa`, `{"v":1,"red","carrera":"<64 hex>","url","ms"}`, firmado por la cuenta de la mesa. Vale 40
  minutos y el más nuevo de una cuenta sustituye al anterior. Las puertas se los copian. Topes: 4 por red de origen, 100 copiados de un mismo servidor y 400 en total. Errores:
  `tamano`, `mensaje`, `forma`, `otra_red`, `hora`, `caducado`, `direccion` (no se puede llegar desde internet), `viejo`, y con 429 `por_red` y `lista_llena`. Que una mesa esté
  ahí no la hace de fiar: quien entra comprueba que enseña justo esa carrera, y después sus firmas y su cadena de pasos.
- `GET /v1/azar/{ronda}` → `{"round","signature"}`, como lo da drand: el azar del que sale el orden de los puestos en las carreras (sección 5), para quien no llega a drand. Solo las rondas de la semana de ahora, de la de antes y de la siguiente, si ya han salido;
  con las demás, 404 `ronda`. Si la puerta no lo consigue, 503 `azar`. Quien lo recibe comprueba la firma.
- `GET /v1/repasos/{turno}/{nodo}` → `{"repasos":[{"recibo":Sobre,"j","a","acuses":[Sobre…],"puestos":n}]}` (recibos de `turno` que le tocan). Lleva además `"sin_alta":true` si seis puestos dicen que ese nodo no está de alta en `turno` + 1.
  Dos copias de una misma cartera son el mismo nodo, y la que se apaga firma la baja de las dos: la que sigue lo sabe así, y firma otra alta.
  `acuses` lleva el de cada puesto que ofrece ese recibo, comprobado por la puerta; `puestos` es cuántos son. Con menos de 3 no se ofrece. Quien
  repasa los comprueba también: al menos 3 de puestos distintos (`enlace.Acuses`). Así ni una puerta ni uno o dos puestos pueden darle
  trabajo inventado. Un puesto que aún no sabe la historia contesta 425 `sin_historia`.
- `POST /v1/sondeo` `{"sobre"}` de tipo sondeo `{"v","red","puerta","ms","libres","pagadas"?}` → espera hasta 25 s →
  200 `{"pregunta":{"id","enc","ct"},"pagada"?}` o 204. 409 `otra_puerta` si no es para ella. Con otro sondeo del mismo equipo, el de antes acaba en 204.
- `POST /v1/preguntas`, `GET /v1/preguntas/{id}/flujo`, `POST /v1/preguntas/{id}/trozos`
  (`{"sobre"}` de tipo trozos `{"v","red","id","sal","desde","trozos":[{"ct","fin","vacia"}]}`, repetible sin daño).
- `POST /v1/recargas` `{"de","valor","desde","hasta","numero","firma"}` → `{"tx"}`, o 202 con `"sin_confirmar":true` si la cadena
  tarda. Autorización ERC‑3009 firmada por `de`; el destino es siempre la Caja y no tiene vuelta atrás. De 1 a 1.000 monedas. La
  comisión la pone la puerta: 3 por cuenta y hora, 30 por red de origen y día, 300 por puerta y día, y ninguna si a su cartera
  le quedan menos de 0,0002 ETH. Repetir la misma no hace daño.
- `GET /v1/cuentas/{dir}` → `{"pendiente_fichas","estimado","listo","cobrado","credito","pagos":[{"epoca","nuevas","uso","prueba"}]}`
  (`credito`: el que reconocen 6 puestos, o `null` si no se sabe).
- `GET /v1/estado` → datos de la página Estado (forma exacta en `web/API_ESTADO.md`). `GET /v1/salud` → `ok`. Resto de rutas: web estática.

**Puesto** (servido bajo `/a1` … `/a9` por el mismo servidor)
- `POST /v1/objetos` → `{"acuse":Sobre}`; `POST /v1/finales`, `GET` y `POST /v1/sillas`, como la puerta; `GET /v1/objetos/{id}` → Sobre;
  `GET /v1/finales?epoca=e` → `{"ids":[…]}`; `GET /v1/finales/{id}` → Final;
  `GET /v1/repasos/{turno}/{nodo}` → como el de la puerta, con un solo acuse por recibo: el suyo, y `sin_alta` según lo que tiene él;
  `POST /v1/propuestas {"sobre"}` → `{"firma":"0x…"}` o 409 con el motivo;
  `POST /v1/vetos {"id"}` → `{"firma"}`; `GET /v1/epocas/{e}/resumen` → texto; `GET /v1/altas?turno=T`;
  `GET /v1/creditos/{dir}` → `{"credito"}`; `GET /v1/vales/{cuenta}/{pregunta}` → `{"id","final","turno","fichas"}` o 404;
  `GET /v1/acciones` → `{"acciones":[{"id","accion","firma","veto","por_que"}]}` (sección 10).
  `GET /v1/colas` → `{"epocas":[…]}`; `GET` y `POST /v1/epocas/{e}/cola` y `GET /v1/arbitrajes/{e}/{nodo}`, como la puerta.
  `GET /v1/carreras` → `{"carreras":[{"id","nombre","apuntes","ultimo","fin"}]}`: las que guarda. Llevan además `"de_cualquiera":true` las de aspirantes y las que no abrió un puesto, y `"primera":true` las de aspirantes que se guardan enteras; de cada lista se piden primero las que no llevan ninguna de las dos. Lo mismo contesta cualquier puerta, lleve puestos o no, en `/v1/carreras`. Bajo `/v1/carrera/{id}/` contesta como una mesa que solo se lee: `config`, `manifiesto.json`,
  `banco.jsonl`, `apuntes?desde=n[&solo=ids]` (200 de una vez; con `&apunte=<sha256>` o `&huella=<sha256>`, de las cadenas que tenga de esa carrera, la que pasa por ahí, y 404 si ninguna: vale también para `apuntes.jsonl`), `fichero?ruta=respuestas/<nombre>.json`, y también `mesa.json`, `apuntes.jsonl` y `respuestas/<nombre>.json`.
  Un arbitraje con `puesto` solo entra si quien lo firma lo ocupa y el recibo del que habla ya es final aquí: 403 `arbitro`, 409 `sin_recibo`.

## 8. Orden de programas

`red app` (interfaz local 127.0.0.1:7788), `red versiones` (qué versiones hay, quién responde de cada una y `--bajar`), `red nodo`, `red servidor` (puerta + puestos + árbitro + contestador
según opciones), `red puente` (formato OpenAI en 127.0.0.1:7789/v1; con `--pagar`, sus preguntas gastan monedas), `red comprobar --epoca N`,
`red arbitro` (repite trabajos en un ordenador sin puesto ni puerta), `red contesta --responsable R --contacto C --pais PP` (contesta a personas, sin permiso y sin estar en `red.json`),
`red responsables ver|elegir|olvidar` (quién puede contestar y a quién se acepta), `red preguntar` (una pregunta suelta), `red cuentas` (guarda las cuentas de todas las épocas pagadas; `red nodo` y `red app` ya lo hacen),
`red cartera crear|ver|exportar|cobrar|recargar|enviar`, `red moneda ver|abrir` (abrir: solo la empresa), `red desplegar --perfil P`, `red detectar FICHERO`,
`red silla ver|pedir|ocupar|aceptar` (los nueve puestos), `red silla accion redactar|firmar|enviar|ver|vetar|ejecutar` y `red silla rescate redactar|firmar|ver|enviar|vetar` (sección 10), `red puertas ver|añadir|quitar` (puertas a mano),
`red simular`. La mayoría admite `--red red.json` y `--datos DIR`; lo dice `red ORDEN --help`. Salida: 0 bien, 1 fallo, 2 uso.
`red cartera recargar` usa una puerta si la cartera no tiene ETH. `red servidor --sin-recargas` deja de pagar esa comisión.

Red de pruebas local: anvil en 8545, servidores en 8101‑8103, azar `falso:<semilla>` solo con perfil `local`.

## 9. Sillas: puestos que cambian de manos

**Quién.** Quién ocupa cada puesto y desde cuándo lo dice solo el contrato: `Liquidador.cambios(desde, n)` da la lista entera,
en orden; solo crece y sus nueve primeras líneas son los titulares iniciales. `red.json` es la primera pista: vale mientras un
programa no haya podido leer la cadena ni una vez. Si después deja de poder, sigue con lo último que leyó, que guarda en su
disco, y lo dice. Una cuenta ocupa el puesto desde el segundo `desde` de su línea, incluido, hasta el `desde` de la línea
siguiente del mismo puesto, sin incluir. Los nueve primeros cuentan desde siempre.

**Qué acuses cuentan.** Un acuse con hora `ms` cuenta si se cumple todo esto:
1. quien lo firma ocupaba un puesto en el segundo `floor(ms / 1000)`: es el voto de ese puesto;
2. no pasa del plazo de su objeto (sección 3). Los arbitrajes, hasta `inicioDeEpoca(e+1) + 10 DIA`; si la época se vuelve a abrir porque han cambiado seis puestos, hasta
   `t6 + 10 DIA`, contando solo los cambios anteriores a esa hora;
3. a esa hora el objeto podía existir. Recibos y vales de T: desde `instante(T·N) − 2 s`. Dictámenes y arbitrajes sobre un recibo
   de T: desde `instante((T+1)·N + 2) − 2 s`. Altas: desde `instante((desde − n)·N)`, con `n` = 1.000 turnos, o los de la época 0
   si son más. Así quien ya dejó su puesto no puede dar por bueno el trabajo de hoy poniendo una hora vieja.

Hay un voto por puesto, no por cuenta: si dos titulares del mismo puesto firmaron lo mismo, vale el más temprano. Un acuse que
no cuenta no estorba: se ignora y nunca ocupa el sitio de otro bueno. Las cuentas de una época piden una historia leída como
pronto al acabar su espera de 30 DIA; los cambios posteriores ya no las alteran.

**Dónde.** Quien ocupa un puesto firma `silla {"v":1,"red","silla":0..8,"url","ms"}` con la clave de su cuenta. Vale si quien firma
es el titular de ahora, `ms` no es anterior a cuando se sentó ni va más de 2 minutos por delante, y `url` es `https`, pública, de
200 letras como mucho y sin barra final, parámetros ni contraseña. Nunca se visita una dirección interna, tampoco cuando lo es
detrás de un nombre. De un mismo titular manda el anuncio de `ms` mayor; otro distinto con el mismo `ms` se rechaza. Si el puesto
cambia de manos, el anuncio anterior se olvida. Sin anuncio, la dirección de `red.json` solo vale para el titular inicial.
Puertas y puestos se copian los anuncios cada minuto (cada 2 s en local), y cada programa comprueba por su cuenta la firma y el
titular. Una puerta puede esconder un anuncio, pero no inventarlo: basta con que otra lo enseñe. Errores de `POST /v1/sillas`:
`tamano`, `mensaje`, `forma`, `otra_red`, `silla`, `hora`, `url`, `titular`, `viejo`.

**Quien se sienta** no firma nada más que su anuncio hasta copiar lo que tienen los demás, desde la última época pagada hasta la
que viene. Deben contestarle al menos otros 5; mientras tanto responde 503 `preparando`. **Quien pierde su puesto** deja de
firmar: 409 `silla`. Dos servidores con la misma clave darían acuses distintos: se queda el que se anunció el último y el otro
cierra el puesto y lo dice. Informes y vetos solo llevan firmas de los titulares de ese momento, porque así lo exige el contrato.

**Si cambian seis o más.** Si seis de los nueve titulares de ahora se sentaron después de empezar la época `e`, puede que ninguno viera
sus trabajos. Sea `t6` cuándo se sentó el sexto:
- la entrega de `e` vuelve a estar abierta hasta `t6 + 10 DIA`, y sus cuentas se cierran desde `t6 + 12 DIA` si es más tarde que
  su maduración. La hora de los acuses sigue mandando: solo cuentan los de quienes ocupaban los puestos entonces;
- cada nodo guarda sus altas, las pruebas de las 10 últimas épocas en las que trabajó y lo que dijeron los árbitros de sus trabajos, y lo entrega otra vez, repartido en la
  primera cuarta parte del plazo. Prueba solo con los acuses y, si a los puestos les falta el objeto (`sin_objeto`), lo manda
  entero: `POST /v1/finales?con=objeto`, un `Final` con `"sobre"`. De una época ya pagada cuyas cuentas tienen, contestan 409
  `tarde`: no hace falta más;
- cada nodo guarda también la cola de las cuentas de **todas** las épocas pagadas, y la de las que están publicadas y esperan el plazo para vetarlas: los puestos la enseñan desde entonces. Mira cada 6 horas si las tienen al menos seis puestos y, si no, se las da. Lo mismo hace `red cuentas`,
  que cualquiera puede dejar en marcha sin ayudar con la IA y sin cartera;
- las que aun así no enseñe nadie se rehacen con los trabajos vueltos a entregar, si dan la raíz que está en la cadena. Si a los 12 DIA tampoco, se dan por perdidas (sección 4) y para la
  época siguiente `U_epoca_anterior = 0`, salvo que ya estuviera publicada: entonces sale de lo que se creó en ella (sección 5);
- arbitran los puestos nuevos, si callan los árbitros de `red.json`: también lo pendiente, dentro del mismo plazo. Hacen falta seis puestos con una IA detrás. Un servidor que lleva
  varios calcula una vez y firma por todos (`red servidor --arbitro`); quien tenga el puesto en un servidor pequeño puede arbitrar desde su ordenador (`red arbitro --cartera DIR`).

**Ocupar un puesto.** Se puede pedir (`aspirar`) si su titular lleva 60 DIA sin dar señales o si se le acabó el plazo, con los méritos
que pide el contrato, y ocupar 7 DIA después. Una cuenta, un puesto. `red servidor --cartera DIR` lleva los puestos de esas
carteras y, con `--pedir-sillas`, pide uno en cuanto queda libre y lo ocupa en cuanto se cumplen los 7 DIA. Las puertas que no están en `red.json` se apuntan a mano
(`red puertas añadir URL`), se leen del contrato `Registro`, donde `red servidor --anunciar NOMBRE` tiene al día la suya, o las nombran otras
puertas (sección 6); estar ahí no las hace de fiar. En la red de pruebas de una sola máquina, `p8101.127-0-0-1.local` en el `Registro` es `http://127.0.0.1:8101`. Los datos de un puesto van en `DIR/<10 primeros dígitos del Liquidador>/`: cada red, los suyos.

**Lo que no se puede impedir.** El contrato distingue cuentas, no personas: una misma persona puede ocupar varios puestos con varias
cuentas. `GET /v1/estado` y `red silla ver` enseñan cuántos no son de la empresa: con 4 no puede pagar sola; con 7, ni frenar.
Tampoco que seis titulares de antes, de acuerdo, firmen con fecha de entonces trabajos falsos de su propio periodo mientras siga
abierta la entrega: es el mismo poder que tenían cuando ocupaban los puestos, y no alcanza a nada posterior.

## 10. Decisiones de los nueve puestos

Además de los pagos, los puestos deciden cinco cosas y ninguna más: qué trabajos se hacen y con qué modelo (una *vigencia*), la nota de cada semana
(cuánto ha mejorado el modelo), qué versión del programa se ofrece a todos, quién ocupa un puesto y en qué se gasta el fondo común. El contrato pide 6 firmas para anunciar una acción (`programar`), la enseña 7 DIA y
después cualquiera la hace durante 28 DIA. Hasta que se haga, 3 puestos la paran (`vetarAccion`). Con 8 firmas se confirma una que
se vetó, y esa ya no se puede parar.

**El fichero.** Una sola forma de escribirlo; dan igual los espacios y nada más:

    {"v":1,"red":"<Liquidador, en minúsculas>",
     "vigencia":{"numero":1,"sha256":"…","direccion":"https://…"}      una
     "puesto":{"numero":1..9,"sale":"0x…","entra":"0x…"}               de las
     "pago":{"a":"0x…","monedas":"1200,5"}                             cinco
     "version":{"numero":1,"sha256":"…","direccion":"https://…"}
     "nota":{"semana":0,"sha256":"…","direccion":"https://…"}
     "motivo":"en una línea, hasta 300 letras","tras_veto":true,"caduca":"2027-02-01T10:00:00Z"}

`tras_veto` solo aparece si es cierto. De ahí sale siempre la misma acción del contrato: `Registro.aprobar(keccak256("rv1/vigencia/<n>"),
sha256, direccion)`, lo mismo con `rv1/version/<n>` y `rv1/nota/<semana>`, `Liquidador.nombrar(numero−1, sale, entra)` o el envío de la Moneda desde el Fondo. `sal = SHA-256("rv1/accion\n" ‖
fichero sin espacios)`: quien firma, firma también el motivo. Se firma el resumen EIP-712 que da `Liquidador.resumenAccion`; el
identificador es el de la operación en el Fondo.

**Firmar.** Cada puesto comprueba por su cuenta, con la cadena y las puertas, y no firma si: la acción es de otra red o caduca más allá de
14 DIA; el contrato la rechazaría ahora mismo; ya firmó otra sobre el mismo asunto que todavía se puede anunciar, o hay otra
anunciada y en pie; quien entra no lo ha aceptado (`presente`, vale 60 DIA); no hay tantas monedas en el fondo, o la moneda seguirá
cerrada cuando toque pagar. Guarda la firma en su disco antes de enseñarla. Si lo guardado está dañado, no firma nada más.

**Quién decide.** Los puestos de un servidor firman solo lo que lleva `decisiones` en la última orden firmada por su dueño:
`{"permitidas":[<fichero>…],"vetar":["0x<id>"…],"aunque_no_cumpla":["<sha256 de una vigencia>"…]}`. El cuidador lo deja en `decisiones.json` y el servidor lo lee sin reiniciarse.
Hay una excepción, «Mejoras» (abajo), y se puede apagar.
Con `--vetar-lo-que-no-conozca`, sus puestos vetan cualquier acción que no esté ahí un DIA después de verla por primera vez, o antes si a su
aviso le queda menos. Un servidor hace solo las acciones que conoce cuando acaba su aviso, y si una de sus llaves es la que entra en
un puesto, lo acepta. Quien tiene su propio puesto firma con `red silla accion firmar FICHERO`.

**Anunciar y parar.** Lo paga cualquier cartera: `red silla accion enviar` pide `GET /v1/acciones` a los nueve puestos, descarta la firma que no
sea sobre esa acción y de quien ocupa ahora ese puesto, y con 6 la anuncia. Una mala haría fallar el envío entero.

**Cambiar un puesto.** El contrato deja un cambio cada 7 DIA entre los nueve. Pasar tres puestos a otro servidor tarda 21 DIA desde que
se anuncian, aunque se anuncien juntos. La llave de quien sale deja de valer en el mismo segundo.

**Rescate.** Desde el DIA 548, cuentas que suman más de la mitad de todo lo ganado trabajando pueden cambiar los nueve puestos con
`Liquidador.relevar` (CONTRATOS.md): inmediato y sin veto. Solo suman las que han cobrado 3 de cada 5 semanas pagadas,
26 como mucho; una, si la siguiente sin pagar empezó hace más de 240 DIA. No pasa por ningún servidor de la empresa, porque hace falta justo cuando los puestos fallan.

1. `red silla rescate redactar --puesto N=0xCUENTA …` propone los nueve: los que no se dicen siguen con quien los tiene, dentro de la
   propuesta. Si alguno quedara fuera (`--solo-esos`), una persona propuesta podría sentarse antes en él y hacer que fallara todo.
   Avisa de quién no ha dicho que sí (`red silla aceptar`), porque el contrato no lo comprueba. Escribe un texto de unas 270 letras:
   `rescate1.` + base64url sin relleno de `nuevos (9×20 bytes) ‖ caduca (u64) ‖ numero (u32) ‖ suma`, con `suma = SHA-256(liquidador ‖ lo
   anterior)[0:6]`, que nota si está cortado o es de otra red. `numero` es `Liquidador.relevos()`.
2. Ese texto se reparte por donde sea. Cada persona hace `red silla rescate firmar TEXTO` en su ordenador: explica la propuesta, pregunta
   y escribe una línea, `cuenta firma`. No envía nada ni cuesta nada. No firma una propuesta que valga más de 60 DIA, contados desde hoy o
   desde el DIA 548. El contrato mira ese plazo al entregar, no al firmar: con una fecha lejana, alguien podría guardar la firma durante
   años. Avisa si la propuesta no cambia ningún puesto, y a quien le faltan semanas, de que su firma todavía no suma.
3. Alguien junta las líneas en un fichero. `ver TEXTO FICHERO` aparta las que no valen y dice cuánto suman, con las mismas reglas que el
   contrato. Solo suma lo ya cobrado en el momento de entregar: lo pendiente hay que cobrarlo antes. Una línea falsa a nombre de alguien
   no tapa la suya buena. Si una cuenta es una cartera de contrato, le pregunta a ella si la firma vale, sin enviar nada.
4. `enviar TEXTO FICHERO` solo entrega si suman la mitad, por orden de dirección y en tandas de 400 firmas. Si se corta, al repetirla sigue
   donde se quedó.
5. Si hay cuentas falsas publicadas y sin pagar, tres de los que acaban de entrar hacen `red silla rescate vetar`, que escribe una línea
   con su veto, y alguien las entrega con `red silla rescate vetar FICHERO`. Se hace a mano porque el servidor de un puesto recién ocupado
   no firma nada hasta haber copiado los datos de otros cinco.

Contra tres puestos que frenan los pagos no hay prisa. Contra siete que firman cuentas falsas, los cinco pasos tienen que acabar en los
3 DIA que tarda en pagarse la primera semana falsa: conviene tener escrito de antes a quién se propondría y por dónde se repartiría.

Las cuentas leen un relevo como cualquier otro cambio de puestos, pero a quien sigue en el mismo no le pasa nada: es el mismo periodo que
antes, su servidor sigue firmando y la dirección que anunció sigue valiendo. Así, aunque se propongan los nueve, la red solo cambia de manos si
en seis o más entra otra persona. Entonces se vuelve a abrir 10 DIA la entrega de los trabajos, y se espera hasta 12 DIA para cerrar las semanas
que ya tocaban. Cambiarse de puesto entre dos personas cuenta como dos entradas.

Un año después de un relevo los nueve puestos caducan a la vez, y quien fue echado conserva todo lo que ganó. Si sigue ahí, hay que repetirlo
antes de ese día.

**Vigencias.** `{"v":1,"red":"…","n":1,"desde":T,"trabajos":[{"tipo":"intentos","campana":"<sha256>","manifiesto":"<sha256>","factor_mil":1000}]}`, sin
espacios ni campos de más. La 0 es la de `red.json`; las demás van sin huecos y se buscan en el Registro por su número. Vale la que se aprobó
al menos 1 DIA antes de su primer turno, es de esta red y empieza después de la anterior; las demás se saltan, igual para todos. El
trabajo de un turno se hace y se juzga con la última que empieza en ese turno o antes. Antes de firmarla, un puesto mira que su número
sea el siguiente, que empiece entre 9 y 60 DIA después de caducar las firmas, que el modelo tenga licencia Apache-2.0 o MIT y una plantilla
conocida, y que la campaña, el manifiesto y el banco se bajen de las puertas y cuadren entre sí. Si hace varios trabajos a la vez, todos tienen
que usar el mismo modelo: el sorteo de los repasos no mira cuál tiene cada ordenador.

**Mejoras.** Una vigencia con el mismo modelo que la anterior y otro `parche` hace que lo aprendido en una carrera pase a ser el modelo de todos. La escribe cualquiera con `red silla accion redactar mejora
--carrera ID`: saca lo aprendido de las puertas o de una mesa, lo pasa al fichero que abre el motor (`interno/aprendido`: los mismos bytes en cualquier ordenador, y los mismos que `convert_lora_to_gguf.py` de
llama.cpp b13368 con números de 16 bits) y deja hechos la ficha, las campañas, la vigencia y la acción. En una red que paga por enseñar, un puesto no la firma si no se cumple todo esto:
1. Hay una nota aprobada de justo ese `parche.aprendido`, con `mejora` mayor que cero, y su `antes` es lo que usa ahora la red.
2. Haciendo otra vez el fichero del motor a partir de `parche.aprendido` sale `parche.sha256`, byte a byte. La puerta de ese servidor tiene ya los dos.
3. La huella de lo aprendido es la que dice la cadena de esa carrera en el apunte de la nota, si el puesto conserva los registros.

Quien lleva el servidor puede permitir una que no lo cumpla, pero tiene que decirlo aparte (`aunque_no_cumpla`).

**Sin que la pida nadie.** Salvo con `--mejoras-solas no`, los puestos de un servidor firman también una que nadie les ha permitido. Tiene que cumplir más cosas: que tengan los registros de la carrera comprobados, que la carrera
se pudiera pagar, que de la vigencia anterior a esta no cambie nada más que `parche`, que le sume algo nuevo al modelo, que tres puestos no hayan vetado antes sumarle eso mismo ni algo por lo que pasó mientras se
aprendía (se compara la huella de los números, no el fichero, y se mira también en las carreras a las que sigue, hasta llegar a lo que usa ahora la red), y no ser de las que confirman algo vetado (`tras_veto`). Si esa
semana u otra después ha ganado una aspirante, va ella (más abajo, «El relevo de la IA»). Y en una red pública los puestos no proponen ni firman solos una con menos de 5.000 milésimas en su nota (`ensenar.minimo` del perfil lo cambia): cada cambio borra lo que aún no
se había pagado. Lo
demás solo lo permite una persona, y también si no se puede saber: cada servidor apunta qué sumaba cada cambio en cuanto se anuncia, por si después quitan los ficheros. Y tiene que ser, letra por letra, la que escribiría el propio programa. La propone un puesto cada vez, en su puerta: cada 4 DIA desde que se aprobó la nota hay una `ronda`, empieza el puesto
`(−ronda) mod 9`, y cada DIA/4 le toca al siguiente. Sus firmas caducan cuando acaba la ronda y empieza a valer en cuanto se puede. Quien la recibe la escribe por su cuenta y compara. Así nadie elige ni el motivo ni
la fecha, y un puesto malo no puede enseñar una distinta a cada uno para que no se junten seis firmas. Con seis, la anuncian ellos. Y no vetan una que cumpla todo lo anterior, aunque la haya redactado otra persona.
Desde ahí todo es como siempre: 7 DIA de aviso, y 3 puestos la paran. Viene encendido en todas las redes, también en la definitiva.

**Quién guarda lo aprendido.** Cada puerta guarda y da por su sha256 (`GET /v1/ficheros/<sha256>`) los dos ficheros de cada mejora, `parche.sha256` y `parche.aprendido`: primero los de la vigencia de ahora y las que
vienen; después los de las permitidas y las anunciadas, lo examinado por una nota buena que aún no se usa, y los de antes, hasta 2 GB. Con lo que se examina, 4 GB como mucho: si no caben, se va lo más viejo, y nunca lo que nombra un examen abierto. Los busca en las otras puertas, junto a las `fuentes` de la ficha, junto al examen
de la nota y en las mesas. Un servidor que firma una nota guarda desde ese momento la nota y lo que examina. Y cada puerta, lleve puestos o no, guarda y da igual **la nota de cada semana y su examen** desde que se
anuncia: las de las últimas 60 semanas y la de la mejora que se usa; de exámenes, 512 MB como mucho, y faltan antes los más viejos. Así se puede cerrar esa semana, y repetir la nota, aunque desaparezca quien la publicó. Quien baja un modelo prueba primero las `fuentes` y después las puertas que conoce.

**Las cuentas de una vigencia.** Todo lo del turno T sale de la suya: qué ejercicio toca, cómo se hace y se repite cada intento, cuántas fichas
caben y los números con los que se juzga. Da igual que se repase, se arbitre o se cobre cuando ya vale otra. Un recibo de T vale si su `campana`
es la de uno de los trabajos de esa vigencia y su `manifiesto`, el de ese mismo trabajo, letra por letra. Cada intento vale
`floor(p · factor_mil / 1000)`, con la `p` de la sección 4, y así cuenta en todo: en `P(r)`, en el sorteo de qué se repasa y en lo que cobra quien
repasa. De un ordenador cuenta un solo recibo por turno, sea del trabajo que sea. Quien ha leído el Registro a la hora `h` sabe seguro con qué se
trabaja en los turnos que empiezan antes de `h + 1 DIA`. Un puesto no firma una época sin saberlo de todos sus turnos, ni una que tenga alguno con un
tipo de trabajo que no conoce: mejor parar que pagar mal.

**La nota de una semana.** `{"v":1,"red":"…","semana":7,"carrera":"…","apunte":"…","antes":"…","despues":"…","ronda":R,"examen":"…","donde":"https://…","mejora":M}`, en ese orden, sin espacios ni campos
de más; `antes` es lo aprendido con lo que se compara, y falta si es el modelo tal como lo dejó quien lo hizo. `examen` es el sha256 de un paquete con las preguntas y **todas** las respuestas, y `donde`, dónde está. Solo cuenta la que se aprueba antes de que madure
su época: desde entonces a todos les sale la misma. Lo escribe `python -m premios.nota preparar`.
Antes de firmarla, un puesto mira que la semana haya acabado y no tenga ya nota, que dé tiempo a aprobarla (`caduca + 8 DIA ≤ madurez`), que `antes` sea lo que usaba la red en algún turno de esa semana, o lo que ya se
haya aprobado que use después; que la ronda de drand sea posterior al apunte que se examina, y repite la
cuenta: fabrica otra vez las preguntas con el azar de esa ronda, vuelve a corregir todas las respuestas y la mejora tiene que salir igual. `M` es el extremo bajo del margen del 95 % en lo que se practica, con
preguntas nuevas, en milésimas de punto y sin decimales; si no pasa de cero, 0. Detrás de `mejora` puede llevar `"empeora":true`: en lo que nadie practica contesta claramente peor, y por eso `M` es 0. Lo que un puesto sin tarjeta no puede ver es si las respuestas son de verdad de ese modelo. Están publicadas, y quien tenga una puede
repetirlas: hay 7 DIA para pararla.

**La nota que pone la propia red.** Nadie la pide y nadie la prepara. Con `F` el final de la semana (los plazos, en `interno/examenes/encargo.go`):

1. *Qué se examina.* **Primero se cierra todo y después sale el azar.** A `C = F + 4 DIA`, cada puesto fija qué carrera pagaría esa semana sin nota. Cuenta de cada cadena solo lo cerrado antes de `F + 1 DIA`, y de eso, solo lo que él ya conocía en `C`. Se examina su último paso: el final si ya ha acabado
   y, si sigue, el último de antes de `F`. Lo que enseñe alguien después de `C` no cambia nada, diga la fecha que diga: ni otro paso, ni otra carrera, ni una aspirante que nadie había visto. `antes` es lo aprendido de la última vigencia aprobada antes de `F + 1 DIA` que enseñe a la misma IA.
   La ronda `R` es la primera de después de `C`. Hasta el 2 de enero de 2027 era la primera de después de `F + 1 DIA`, y lo que se examinaba podía cambiar hasta que había nota: quien llevaba la carrera lo elegía sabiendo ya las preguntas y a quién le tocaba. Las preguntas son las
   del perfil (`ensenar.preguntas`; si no lo dice, 1.500 en una red pública y 120 en las demás), de lo que practicaba esa carrera, y además otras de lo que no practica nadie nunca (`ensenar.fuera`: 390 y 60), que
   también salen de `R`: la mitad en español, y como mucho una de cada uno de sus 90 tipos, y las demás de las 12 tareas reservadas. Si la IA de la red fue una aspirante, el encargo la nombra en `ia`; si su
   carrera practicaba otra cosa esa semana, va en `tareas`. A casi todos los puestos les sale lo mismo; si no, acaban en lo mismo como dice el punto 2. Si a la carrera que va antes le falta algo y ya hay otra buena,
   se la espera 3 DIA, hasta `C`, y después se examina la otra. De las que van detrás no se espera nada.
   **Si se podrían pagar varias, se examina la que va antes (sección 5, «Cuál va antes»), y no lo decide ninguna persona.** Se dice en la página Estado, hasta que hay nota: cuántas carreras tienen trabajo comprobado, qué puesto abrió cada una y cuál vale. Un puesto
   puede inventarse una en la que solo enseñan cuentas suyas, y las semanas en las que va antes vale esa. Por eso se puede corregir: tres puestos vetan su nota y seis firman a mano la de otra. Si la que han firmado seis es la de una de las que compiten, los demás no
   la vetan solos. Y lo que se aprendió en ella no pasa solo a ser el modelo de todos: también lo tienen que firmar. No se elige por la gente conocida que hay en cada una: en la inventada se puede copiar lo que esa gente firmó en otra, o apuntarle más trabajo del
   que hizo un rato que pasó por ella, y quien tuviera una vez más de la mitad del peso se quedaría con las semanas de los demás.
2. *Los nueve acaban en lo mismo.* Un puesto malo puede enseñar algo a la mitad un segundo antes de `C`: los otros ocho quedan cuatro y cuatro, y él le dice a cada uno lo suyo. Lo que tiene que coincidir es todo: el encargo, el azar, a quién le toca, cuántas van por tandas y de qué fila sale cada una. Su nombre, la *huella*, es el sha256 de
   `{"encargo":…,"azar":"…","orden":[…],"conocidas":n,"de":[…]}`. Desde `C` se va por vueltas de medio DIA, o de 24 segundos si es más, contando desde 0. En cada una:
   - **En la primera mitad,** cada puesto enseña en `GET /v1/examenes`, en `fijan`, la vuelta en la que está y lo que tiene (`tiene`), y lee lo de los otros ocho. Solo cuenta lo de la misma vuelta, y solo si enseña también lo que quiere decir esa huella (`que`). Al que no se haya podido leer se le lee en la segunda.
   - **En la mitad** mira qué es lo que más se repite, contándose él, y cuántas veces. Si hay empate, lo suyo. Lo enseña también (`repite`).
   - **Después sale el azar:** la primera ronda de drand posterior a la mitad. Los 8 últimos bytes de `H("rey")` con ese azar, como número y módulo 9, dicen qué puesto es el rey de esa vuelta; 0 es el puesto 1.
   - **Se queda** con lo que más se repite si lo enseñan **siete**, o **seis** si alguno de los nueve no dice nada. Si no, con lo que dice el rey en `repite`. Si el rey no contesta antes de que acabe la vuelta, sigue con lo que tenía.
   - **Lo del rey solo se coge** si lo enseñan tres puestos en esa vuelta, porque alguno honrado lo habrá comprobado, o si lo puede comprobar él: que esa carrera se pudiera pagar esa semana hasta ese paso, y que de ahí salgan el mismo encargo y el mismo sorteo. Y entonces, además, tiene que haberlo enseñado otro puesto, que no sea el rey, en los cinco primeros
     minutos desde `C` (o en la primera mitad de la vuelta, si dura menos). Si no, el rey podría sacar una carrera hecha con las preguntas ya sabidas.

   A nadie se le llama hasta que un puesto ve esos siete o seis iguales, contándose: en una red sana, al minuto o dos de `C`. Las preguntas y el sorteo no dependen de en qué vuelta se acuerde. Quien no tenía nada en `C`, porque estaba apagado, coge lo de los demás en cuanto ve los que hacen falta. No se fija nada para siempre: se vuelve a mirar en cada vuelta. Lo que se
   hubiera examinado de otra cosa no cuenta.
   Con siete iguales de nueve, o seis si falta alguno, al menos cinco son de puestos honrados aunque haya dos malos. Son más de la mitad, así que un rey honrado ve lo mismo, y dice eso. Basta una vuelta con un rey honrado y encendido, y cuando todos los honrados coinciden ya no los mueve nadie. Calculado con las funciones de verdad y con los malos haciendo en cada vuelta lo que
   más les conviene: se tarda entre 1,2 y 1,6 vueltas de media con uno malo, también con dos apagados, 1,5 con dos malos, y 2,25 si además hay uno apagado; y no queda ninguna semana sin acuerdo de las 36 vueltas que hay (`interno/examenes/acuerdo_test.go`). Pidiendo siempre seis, dos malos de acuerdo lo paraban para siempre. Y quedándose para siempre con lo que enseñen seis bastaba con uno.
   Las aspirantes van igual, **cada una por su lado** y con el mismo rey: así un puesto malo que enseñe a cada uno una aspirante distinta no para a las que tienen todos. De la que no es de las suyas, un puesto dice que no (`-`, o `"todas":true` y no nombrarla), y eso también cuenta como una respuesta. Si la conoce y todavía no ha podido comprobarla, no dice nada.
3. *Quién contesta.* Primero, la gente conocida de la semana, 18 cuentas como mucho, **por vueltas entre los puestos**. Cada puesto es una fila (`libro.PorPuestos`): las cuentas que enseñaron en la época suya que cuenta para la historia de enseñar (apartado de las aspirantes), con lo que hizo cada una en ella:
   lo mayor de lo que dicen sus líneas `e` y `x`, sin recortar. Las que no son de ninguno no cuentan. Y cada puesto que todavía no tiene ninguna es una fila con la lista con la que nace la red y sus puntos, mientras la semana que se examina sea menor que 52. Si no cuenta ninguna época, hay una sola fila, la lista.
   En cada vuelta se baraja el orden de las filas, y de cada una sale la primera cuenta que no haya salido ya. Se para al llegar a 18, o cuando no queda nadie en ninguna.

   Con `H(t) = sha256("rv1/examen/" ‖ t ‖ azar de R ‖ aspirante ‖ semana)`, con el nombre de la aspirante en sus 64 letras, o nada si se examina a la IA de la red, y la semana en 4 bytes, el mayor primero, y `H(t, c)` lo mismo con los 20 bytes de la cuenta `c` detrás. Qué carrera es no entra: su identificador lo elige
   quien la abre, y probando nombres le salían dos de los tres que examinan en todas sus semanas, la mitad de las veces con 124 intentos o menos:
   - cada fila tiene un nombre `f`: `puesto 1` … `puesto 9`; `lista 1` … `lista 9`, la lista en el sitio de ese puesto; y `lista`, si está sola;
   - dentro de una fila van por el orden de `-ln(z)/hizo`, de menor a mayor, y si empatan, la cuenta menor. `z` está entre 0 y 1: los primeros 8 bytes de `H(f, c)` sin los 11 bits de abajo, más un medio, entre 2^53;
   - en la vuelta `v`, contando desde 0 y también las vueltas en las que no sale nadie, las filas van por el orden de `H(f ‖ "/vuelta " ‖ v)`, byte a byte y de menor a mayor, con `v` en cifras;
   - `lista 1` … `lista 9` entran en esa vuelta solo si los 8 últimos bytes de ese mismo resumen, como número y módulo 52, dan menos de `52 − semana`. Es lo que pesa la lista: entera al nacer la red, y cada semana un poco menos.

   No van por el peso de cada una porque la gente se va: lo que pesaba quien ya no está se repartía entre los que contestan, y un puesto malo contesta siempre. Con el 15 % del peso, y yéndose el 4 % de la gente cada semana, eran suyos dos de los tres exámenes 12 de cada cien semanas; con el 10 %, 31. Así, de su puesto sale una cuenta
   por vuelta, sigan o no las de los demás, y en la nota entra una de cada puesto como mucho (punto 5): 0 y 0,4 (`interno/examenes/red_viva_test.go`; lo que no arregla, en `docs/limites.md`). `pruebas/sorteo2.py --examen` es la misma cuenta, escrita aparte.

   Detrás va el **relleno**: las demás con unidades comprobadas esa semana en esa carrera, por el orden de `-ln(z)/unidades`, hasta 30 entre todas, con la `z` de `H("relleno", c)`: es otro sorteo, para que los conocidos a los que no se ha llegado no vuelvan a tener la misma mala suerte.
   Lo de esa semana no decide solo porque quien abre la carrera puede apuntar a cuentas suyas el trabajo que quiera: se examinaría a sí mismo. Y el relleno hace falta porque con el sorteo lleno de quien ya no está no habría nota, sin nota no hay
   historia, y la semana siguiente se llamaría a los mismos. Si se conoce a menos cuentas de las que hacen falta para que haya nota (dos; para una aspirante, tres) no hay relleno: van todas por tandas, las conocidas delante.
   La historia se lee cuando se han cerrado las épocas de las que sale. Mientras un puesto no la consiga no dice nada de esa semana. Solo si las cuentas de una época pagada se han perdido (12 DIA buscándolas, y seis puestos que contestan que no las tienen) se hace como si nadie tuviera historia. Si acaba
   cambiando el sorteo y no el encargo, se quedan los exámenes de quien siga en él.
   *Cuándo se le llama.* Los plazos cuentan desde `C`, que es cuando se sabe qué se examina: con esconder los ficheros de una carrera suya, un puesto les quitaba el tiempo a los primeros. Las tandas son de tres cuentas. A la tanda `j`, contando desde 0, se la llama en `C + j·P`,
   y tiene hasta `C + (j+1)·P`. `P` es 2 DIA, o 10 minutos si es más, sin pasar de tres quintos del tiempo que hay de `F + 1` a `F + 18 DIA`. Al relleno se le llama entero en `F + 18 DIA − 2·P`, y nunca antes de `C`.
   Quien examina empieza cuando cinco puestos le dicen que le toca. El que ve en la cadena la nota de esa semana, anunciada o aprobada, pone `con_nota` en lo que enseña y ya no cuenta para eso: serían horas de tarjeta para nada. A quien ya estaba contestando se le coge. Si tres puestos la paran, se vuelve a llamar a los que tocan a esa hora. Lo mismo con las cuentas de `sobran`, que ya no pueden entrar en la nota: las del relleno, si han contestado bastantes de gente conocida, y las que
   salieron de un puesto detrás de otra que ya ha contestado.
4. *Qué entregan.* Un fichero de líneas. La primera es el encargo con `"cuenta"` al final. Detrás, una por pregunta y por orden: `{"antes":{"fichas":n,"final":"eog","texto":"…"},"despues":{…},"id":"P-0001"}`. En las de fuera, en vez de `antes`, `fabrica`: el
   modelo tal como lo dejó quien lo hizo. Con la IA de ahora no se verían muchas bajadas pequeñas seguidas. Se contesta sin azar,
   sin pensar en voz alta y con 2.048 fichas como mucho. Lo firman con la clave de cobro: `rv1/examen\nred: …\nsemana: …\ncarrera: …\nsha256: …`. Va comprimido a los puestos, en
   `POST /v1/examenes/<semana>?cuenta=…&sha256=…&firma=…`. Un puesto solo coge el de quien ya ha sido llamado, uno por cuenta, de 16 MB como mucho; en las tandas, también el de las tres cuentas siguientes, por si otro puesto ha contado un repaso más. No enseña lo que contestó nadie hasta que
   están los tres primeros, y los ha corregido y valen, o acaba el plazo de la primera tanda: si no, se copiaría.
   **Si una cuenta da a cada puesto un examen distinto, a los nueve les queda el mismo.** Cada uno mira el que enseñan los demás, si es distinto del suyo y está firmado por ella: tres como mucho de cada cuenta, semana y servidor, para que nadie les haga corregir sin parar. El que vale quita al que no. De dos que valen cuenta el que menos supera; si es lo mismo, el que
   menos mejora, y después el de sha256 menor. Así, dando dos solo se puede bajar lo que uno dice, y eso ya se podía hacer dando solo ese. Antes se quedaba el primero que llegara a cada puesto, aunque no valiera: dando el bueno a cuatro y uno malo a cinco, una sola cuenta dejaba la semana sin nota.
5. *Qué exámenes entran.* De los que valen, y por este orden:
   - los tres primeros del sorteo, en cuanto están. Si solo se conoce a dos cuentas, las dos;
   - si no, al acabar el plazo de cada tanda, los tres mejor puestos de las que ya han acabado. El de alguien a quien todavía no le tocaba no se pone por delante de nadie: quien se inventa las respuestas contesta en el acto;
   - desde `F + 18 DIA`, los que haya de gente conocida, de la tanda que sean, hasta tres, y bastan dos;
   - y solo si no llegan a dos, entra detrás el relleno: hasta tres si de gente conocida no ha contestado nadie, y uno si ha contestado uno. Entonces vale el menor de los dos. Cuando entraban dos, al puesto que abría la carrera le convenía callar: con otro honrado, su cuenta conocida hacía de segunda y mandaba el menor; sin ella entraban dos cuentas suyas.

   **De cada fila cuenta uno**, el mejor puesto en el sorteo, si las cuentas que han salido vienen de tres filas o más. En dos vueltas salen dos de cada puesto, y cuando se ha ido casi toda la gente de los demás, los dos del malo, que contestan siempre, eran dos de los tres. Si solo abren uno o dos puestos no se
   mira: no habría nunca tres.

   Menos en el primer caso, no se propone ni se firma hasta 10 minutos después del plazo (o medio DIA, si es menos): hasta entonces puede que uno esté en un solo servidor. De tres, `M` es la del medio; de dos, la menor; con uno
   no hay nota. Si en las de fuera el extremo alto del margen del 95 % (lo aprendido menos el de fábrica) queda por debajo de cero, la mejora de ese examen es 0; si les pasa a dos de tres, o a uno de dos, la nota lleva
   `empeora`. El paquete lleva `encargo.json`, `firmas.json` y los exámenes; la cuenta la repite `python -m premios.nota comprobar`.
6. *Quién la firma.* Los puestos la proponen por turnos, en rondas de 4 DIA que empiezan en `F + 1 DIA`. Uno firma sin permiso de su dueño solo si es la de este encargo, sale la cuenta, a todos los que
   examinan les tocaba y es la que sale de los exámenes que trae y de los que él ya conocía: no le falta ninguno que fuera antes, no lleva el que no cuenta de una cuenta que ha dado dos, no le sobra relleno y se ha esperado a quien había que esperar. Y tiene que estar escrita letra por letra como la escribiría el programa. Se aprueba con el mismo
   aviso y el mismo veto que las demás. Los otros tres vetan la que no cumpla lo mismo a la hora en que se anunció; ahí solo cuenta como callado un examen que conocieran un DIA antes. A quien le
   falte algo para comprobarla la vuelve a mirar, y no la veta hasta el último DIA de aviso. La que prepara una persona sigue valiendo si la permite el dueño de seis puestos.

`--notas-solas no` lo apaga en un servidor. Entonces sus puestos no las firman, y vetan las que no les permita su dueño, como cualquier otra decisión: con tres puestos así no sale ninguna sola. Viene encendido en todas las redes: la nota solo decide cuánto se crea. Que lo aprendido pase a ser la IA de todos es otra decisión, la de `--mejoras-solas`, que también viene encendida.

**El examen y la nota de una aspirante.** Otra IA que alguien ha presentado (`interno/aspirantes`; su nombre es el sha256 de su fichero) hace el mismo examen. Es otro encargo de la misma semana, y su nota se aprueba aparte,
con el nombre `rv1/nota/<aspirante>/<semana>`: ninguna para a la de la red ni a las otras. Se examinan tres por semana como mucho (`asiento.ParaExaminarAspirantes`). Lo que cambia:
- *El encargo* lleva además, si no están vacíos, `aspirante`, `sus_tareas` (lo que practicaba su carrera, si no es lo que dice su fichero), `suyas`, `usa` (lo aprendido que usa la red), `de_la_red` (lo que ha aprendido su
  carrera esa semana, si es otra cosa), `partida_es`, `fabrica_es` y `respaldo` (de cada cuenta que enseñó en la carrera de la aspirante, sus unidades en ella, y como mucho las que tiene en la historia de enseñar). `carrera`, `apunte`, `huella` y `despues` son de la aspirante, y `antes`, aquello de lo que partió.
- *Las preguntas* son las mismas de la IA de la red, y `suyas` más de las tareas y niveles que practica ella y la red no: tantas por tarea como de las de la red, redondeando al más cercano, y en total no más que las de la red.
- *Quién contesta:* el mismo sorteo, con el nombre de la aspirante en todos los resúmenes: primero la gente conocida, por vueltas entre los puestos y doce como mucho, y detrás el relleno, las demás cuentas que han enseñado esa semana **a la IA de la red**, hasta 18 en total. Así, cuando la gente se va a
  enseñar a una aspirante, los pocos que quedan no examinan a todas. Las tandas son de seis, porque habrá quien no tenga sitio para otro modelo, y valen los tres primeros. Pero **hacen falta tres exámenes siempre**, también al acabarse el plazo, **y de relleno entra uno como mucho**. Si no los hay, esa semana no tiene nota.
  Sin esos topes, a una que casi nadie puede abrir la examinaría solo la gente de quien la propuso. Si no la puede abrir nadie más que él, quien hace siempre el 5 % de lo que se enseña pone solo la nota el 7 % de las semanas; con el 10 %, el 27. Quien tiene un puesto y no enseña en las semanas de los demás, ninguna;
  si además hace el 5 % de lo que se enseña, el 21 %, y el 45 % de las que abre él, porque entonces el relleno es suyo. Mientras no se conoce a nadie y van todas por tandas, doce como mucho, el 2 y el 12 % con el 5 y el 10 % del trabajo (con las reglas de la IA de la red serían el 73 y el 97 %). Es una simulación, con 40
  personas honradas (`interno/examenes/aspirantes_test.go`). En las rutas de los exámenes se añade `aspirante=<nombre>`.
- *Cada línea* lleva `suya`, `red` (la IA de la red), `carrera` (lo que ha aprendido su carrera; falta si no hay `de_la_red`) y `partida` (aquello de lo que partió ella; falta si `partida_es` dice que es lo mismo que contesta
  `red` o `carrera`). Si partió de algo ya aprendido, también `fabrica`: su modelo tal como es (falta si `fabrica_es` dice que es lo mismo que contesta `red`). En las de fuera, solo `suya` y `red`.
- *La nota* lleva detrás de `mejora` su `aspirante`, `supera` y `respaldo`, el del encargo. `supera` es el menor de los extremos bajos de `suya − red` y `suya − carrera`; `mejora`, el menor de `supera`, el de `suya − partida` y, si
  la hay, el de `suya − fabrica`: ni a un modelo que ya venía mejor, ni a uno que partió de algo estropeado a propósito se les paga lo que no han aprendido aquí. Las dos son 0 si el extremo alto de `suya − red` queda por
  debajo de cero en las de fuera, o en las que practica la IA de la red, sin contar las `suyas`, que las elige ella. Cada una es la del medio de tres.
- *La dirección* en la que se aprueba acaba en `?aspirante=<nombre>`: con lo que hay en la cadena se sabe de cuál es, sin conocerlas todas.

**El relevo de la IA.** Salvo con `--mejoras-solas no`, los puestos hacen que una aspirante pase a ser la IA de la red. No lo decide nadie: sale de las notas aprobadas de las últimas 8 semanas, empezando por la más nueva. Una nota solo cuenta más que otra de antes si tiene al menos la mitad de su `respaldo`: si no, con una semana en que nadie de los de siempre enseñara a la que ha ganado, cualquiera se lo quitaría. En la misma semana gana la que tenga más
`respaldo`; después, mayor `supera`, y después, menor nombre, entre las que cumplen esto: `supera` ≥ 5.000; si es otro modelo (otro sha256 de los pesos), también en la semana anterior; pide como mucho 24 GB de tarjeta; se la comparó con lo que usa
ahora la red, o con lo que aprendió esa misma semana su carrera si es eso lo que usa ahora, y si no, así fue en el examen de la semana anterior, en el que también superó por 5.000 o más: una red que mejora cada poco no tapa a otra IA que es
mejor; en ninguna nota más nueva, con al menos la mitad de `respaldo`, baja de 5.000; y tres puestos no la han parado antes. Un puesto que mira un relevo o una mejora cuando ya están anunciados cuenta solo las notas aprobadas hasta el anuncio: el aviso dura una semana, y mientras corre siempre se aprueba alguna más. La vigencia lleva `"aspirante"` en su primer trabajo de `intentos`, la ficha de ella con lo aprendido
en `parche`, en un fichero que se llama `red-<8 letras de su nombre>-1.gguf`, y los mismos trabajos de antes. Empieza en el primer turno de una semana, la primera que dé tiempo. Lo demás, como las mejoras: por turnos, letra por
letra, 7 DIA de aviso y 3 vetos. Antes de proponer nada se espera a la nota de las aspirantes de esa semana, y como mucho 2 DIA desde la que ya hay; los turnos cuentan desde
que acaba la espera.

**Versiones del programa.** Cada una se cuenta en un fichero público, su *ficha*, que escribe `herramientas/paquete publicar`:

    {"v":1,"version":"0.2.0","caduca":T,"notas":"en una línea, hasta 1000 letras","minima":"0.1.5",
     "ficheros":[{"sistema":"linux-amd64","clase":"tgz","nombre":"red-0.2.0-linux-x64.tar.gz","bytes":n,"sha256":"…","fuentes":["https://…"]}]}

El programa ofrece una si lleva dentro tres claves ed25519 y dos de ellas firman su ficha (el de la red de verdad no lleva ninguna), **o** si los puestos han aprobado el sha256 de la ficha en
el Registro con el nombre `rv1/version/<n>`. `n` cuenta las aprobadas, sin huecos, y vale la última; el número que ve la gente está en la ficha.
Uno de los ficheros es el código con el que se ha hecho (`"sistema":"codigo","clase":"codigo"`): sin él, los puestos no la firman.
El nombre de cada paquete sale de lo demás y no puede ser otro: `red-<version>-<sistema>.<extensión>`, con `mac` por `darwin` y `x64` por `amd64`, y la
extensión de su clase (`instalador` → `exe`, `tgz` → `tar.gz`, `app` y `zip` → `zip`, `deb` → `deb`; una clase nueva, su propio nombre); el del código es
`red-<version>-codigo.tar.gz`. No hay dos iguales. Cada ordenador elige por el sistema y la clase, y quien firma compara por el nombre: si no casaran,
se podría colar en Linux algo que parece de Windows.
Solo hay una forma de escribir la que aprueban los puestos; dan igual los espacios y nada más. Lo aprobado no caduca: `caduca` solo cuenta con las
claves. Un programa que no lleva claves hace caso solo a los puestos, así que cualquiera puede publicar otra sin las nuestras.

- Dice siempre quién responde de cada una. Si los dos caminos dan el mismo paquete, es una sola. Si no, se enseñan las dos, primero la de los
  puestos: quien robara las claves podría anunciar la 99999, y no debe tapar a la otra. Dice también cuántos de los nueve puestos eran entonces los
  de `red.json`: con nueve, los dos caminos son la misma gente.
- Nunca instala nada sin que alguien lo pulse, e instala justo el sha256 que se enseñaba. No acepta una más vieja que la que tiene, ni que la más alta
  que haya visto por ese mismo camino, ni un Registro con menos aprobadas que antes.
- `minima` dice que las anteriores ya no pueden trabajar. Solo cuenta si la aprueban los puestos; si la firman las claves, es un aviso.
- Antes de firmar una, un puesto mira que `n` sea el siguiente, que la ficha se baje de su dirección y que su versión sea más alta que la anterior, con
  el primer número como mucho uno más (la primera de todas, 99 como mucho). Si no encuentra la ficha de la anterior lo dice y no firma, salvo que la
  persona lo pida (`--sin-anterior`). Si lleva `minima`, no puede faltar ningún paquete que trajera la anterior. Y **baja cada paquete** y comprueba su
  sha256; el puesto de un servidor se fía de lo que ha bajado su propia puerta. Qué hace el programa no lo puede mirar: con el mismo código,
  `herramientas/construir.sh` da los mismos bytes, y `red silla accion firmar --construida CARPETA` los compara.
- El código que viaja son los ficheros que conoce git o, sin git, los de `FICHEROS.txt`, que va dentro (`herramientas/codigo.sh`). Se compila esa misma
  copia. Con cualquier otro fichero en la carpeta, no se construye.
- La dirección y las `fuentes` son pistas. Todas las puertas leen el Registro y lo anunciado: en el primer DIA desde que se anuncia
  copian la ficha y los paquetes (600 MB cada uno como mucho, y 1 GB entre todos), y los dan por su sha256. Una puerta no enseña la ficha hasta que lo tiene
  todo. Guarda la última aprobada, la que ofrece su página, las que permite su dueño y las anunciadas, por ese orden y hasta 2 GB; lo demás, también lo
  vetado, lo borra. Si su dueño no dice otra cosa, su `/descargas.json` es la última aprobada, y nunca una más vieja que la que ya daba.
- Un servidor con puestos no hace la aprobación si su propia puerta no tiene la versión entera al acabar los 7 DIA, y se lo dice a su dueño.
- Se baja de donde se publicó, de al lado de la ficha o de cualquier puerta. La fuente que dé menos de 32 KB por segundo durante 10 segundos pierde el
  turno, y no se vuelve a ella mientras quede otra. Primero van las puertas que ya se conocían. Nadie visita por esto una dirección interna, tampoco tras
  una redirección.

**El cambio en marcha.** Nadie tiene que hacer nada. El programa baja el modelo nuevo en la hora siguiente a saber que se ha aprobado; un servidor, además,
lo abre un momento, para saber a tiempo si allí funciona. En el primer turno con él, dedica el primer
cuarto a los repasos del turno anterior, que se hacen con el de antes; después lo cierra, abre el nuevo y hace sus tareas. Nunca hay dos en la memoria.
Quien contesta termina la respuesta que tiene a medias, cambia y sigue. El modelo viejo se borra del disco; un árbitro lo guarda hasta que se cierran las
cuentas de lo que se hizo con él, y mientras le quede trabajo de los dos no cambia de uno a otro más de una vez por hora (DIA/24). Si el nuevo no cabe en un ordenador, el
programa lo dice, se da de baja y solo entrega lo que quedara por entregar. Para contestar se usa el modelo de la vigencia del turno en que se pregunta. Quien todavía no lo puede abrir, porque no lo
ha podido bajar o porque no arranca, sigue contestando con el de antes, que no borra, y lo intenta otra vez; cada respuesta lleva el sha256 del manifiesto con el que se ha hecho. Trabajar con el de antes no
vale: quien trabaja espera. Un servidor coge lo aprendido de lo que guarda su propia puerta, si ya lo tiene, con su sha256 comprobado. Se baja solo por https; en una red de prueba, donde las puertas pueden no
tener certificado, también por http.

## 11. Aspirantes: otras IA que alguien propone

Una **aspirante** es otra IA para la red: un modelo abierto, qué practica y con qué ajustes. La presenta cualquiera y le enseña quien quiere, sin pedir permiso. Cada semana hace el mismo examen que la IA de la red. Si la
supera con claridad, ocupa su sitio. Mientras no haya ninguna, todo lo de las secciones anteriores sale igual byte a byte.

**El fichero** (`interno/aspirantes`, `mejora/aspirantes.py`). JSON con los campos por este orden, sin espacios y con las letras tal cual; su nombre es su sha256 y ocupa 64 KB como mucho:

    {"v":1,"nombre":"…","manifiesto":"<texto>","config":"<texto>","vocabulario":"<sha256>","serie":"<texto>","tareas":"<texto>","receta":"<sha256>",
     "pide":{"tarjeta_gb":24,"memoria_gb":31},"parte_de":"<sha256>","fuentes":["https://…"],"cuaderno":"<sha256>"}      los tres últimos, si los hay

`manifiesto`, `config`, `serie` y `tareas` son otros JSON metidos como texto, para que su sha256 sea el del fichero de verdad: el manifiesto del modelo sin `parche`, el `config.json` original, los ajustes de sus carreras
(`{"ajustes":{…},"relevo":{…},"ejercicios":n}`) y lo que practica (`{"tarea":[niveles]}`, por orden). `receta` es la de la sección 5, y sale de lo anterior. La licencia del modelo es Apache-2.0 o MIT, y el modelo, de una clase que el
programa sabe enseñar; una clase nueva pide otra versión. `serie` está escrita igual que la del programa (`mejora/datos/grande/de_serie.json`), y quien la presenta solo elige, con un tope, `formato`, `objetivos`, `r` (4 a 64),
`lr` (0,000001 a 0,001), `max_fichas` (512 a 2.048), `segundos` (60 a 3.600), `huecos` (64 a 65.536), `plazo` (60 a 14.400), `equipos_al_empezar` (1 a 10) y `ejercicios` (2.000 a 24.000). Lo demás decide qué se paga: cuánto se repasa y con
qué se da por bueno un trabajo. A los modelos minúsculos de las pruebas, de `origen` `solo-pruebas` y 64 MB como mucho, solo se les miran los ejercicios.

**Dónde están.** Dos viajan dentro del programa. Las demás las guardan las puertas y se las copian: `POST /v1/aspirantes` con `{"sobre":…,"fichero":"…"}`, y el sobre, de tipo `aspirante`, lleva `{"v":1,"red":"…","aspirante":"<sha256>","ms":…}`
firmado por quien la presenta. `GET /v1/aspirantes` da la lista, y el fichero sale en `/v1/ficheros/{sha}`. `GET /v1/ias` es para la página: de la IA que contesta y de cada una que aspira, su modelo, qué pide, qué practica, quién le enseña, su última nota y, de las que aspiran, por cuánto tienen que ganar (`minimo`, en milésimas de punto). Una por cuenta y DIA, 200 como mucho; se olvida la que lleva 28 DIA sin carrera, menos las que nombre una vigencia. La lista dice
de cada una cuándo se supo por última vez de una carrera suya (`usada`): así llega a una puerta nueva la que tiene gente aunque se presentara hace más. Con la lista llena se quita, de las que nadie enseña, la más vieja de quien más haya traído.

**Los cuadernos.** De cada carrera que un servidor comprueba, cuando ha acabado su semana, saca las soluciones que se dieron por buenas y lo son (`mejora/enjambre/cuaderno_comun.py`): JSON por líneas, 8 MB como mucho, y su nombre es su
sha256. `GET /v1/cuadernos` da `{"cuadernos":[{"semana":…,"carrera":"…","aspirante":"…","modelo":"…","sha256":"…","soluciones":…,"ejercicios":…,"bytes":…}]}`, el más nuevo el primero, y `GET /v1/cuadernos/{sha}`, uno. Las puertas se los
copian: de otras se admiten cuatro por semana, y ninguno de una carrera de la que ya se tiene uno hecho aquí; 300 MB en total, comprimidos, y antes se tiran los de otras y los más viejos. No cambia ningún pago. Una puerta no responde de lo que dice uno:
cada línea lleva `tarea`, `nivel` y `semilla`, con los que quien lo baja fabrica el ejercicio y corrige la solución.

**Cuál es la IA de la red.** La dice la vigencia en vigor en el primer turno de cada semana: `trabajos[0].aspirante`, su nombre. Sin ese campo es la de `red.json`, que también puede llevar `aspirante` si la red nació con una. Una vigencia que
cambia ese campo empieza en el primer turno de una semana. La receta y el vocabulario con los que se paga y se corrige una semana son los de la IA de la red **de esa semana**: si la red cambia de IA, lo enseñado y sin cobrar se paga igual.

**Sus carreras** llevan `aspirante` en sus ajustes; no cambia la receta. La puede abrir cualquier cuenta. Si una semana hay varias de la misma, cuenta la de más *apoyo* de la gente conocida (sección de las carreras), con el trabajo ya comprobado y cada cuenta solo en la que más ha hecho; después, la de
más unidades, y después, la de identificador menor. Quién la presentó no se mira: no es igual en todas las puertas. **Respaldo**: la suma, para sus cuentas, de lo menor entre sus unidades en ella y las que tienen en la *historia de enseñar*. Cuentas nuevas y
trabajo se pueden inventar; eso no. Una carrera de una aspirante tiene que llevar `final` en `relevo`: sin él, lo que firmó alguien en otra se podría copiar en ella. Y como la receta la
escribe quien la presenta, los ajustes que deciden qué se paga tienen que ser además los de todas: el sha256 de `ajustes` y `relevo`, sin lo que no cuenta para la receta y sin `r`, `objetivos`, `formato` ni `max_fichas`, es el campo `reglas` de
`mejora/datos/grande/receta.json`. Cada una sigue solo a otra de la misma, y la
primera parte de `parte_de` o del modelo tal como es. La mesa que abre una abre también la de cada semana (`red mesa --abrir --aspirante`); si se va, la abre otra de las que la copiaban cuando pasan entre 20 y 40 minutos sin que nadie lo haga.

**La historia de enseñar** de la época `e` es lo que solía enseñar cada cuenta. Sale de las cuentas pagadas ≤ e − 7 con nota en las que alguien cobró por enseñar, que son las que tienen `u_e` > 0 y una nota en la línea `n`, o `u_e` = 0 y una línea `a`. De esas
cuenta **la última de cada puesto**, el que dice el último campo de su línea `n`; las que dicen `-` no cuentan. Se va hacia atrás desde e − 7 hasta tener las de los nueve, y como mucho hasta la e − 59: un año. Si no hay ninguna, nadie tiene historia. Para cada
cuenta es la media, sin decimales, de lo que cuenta cada una de ellas:

    en una época w:  e = sus unidades de la línea e, si u_e > 0;  x = las de su línea x        y 0 si no está
    T_w = la suma, para todas las cuentas, de max(e, x)
    N   = de las n épocas que cuentan, ordenadas por T_w de menor a mayor y contando desde 0, la T_w de la ⌊(n − 1)/2⌋        (de nueve, la quinta; de ocho, la cuarta; de dos, la menor)
    lo de una época = max(e, x)                         si 2·T_w <= 3·N
                      max(⌊e·3·N / (2·T_w)⌋, x)         si 2·T_w >  3·N

- **Una época sin nota se paga, pero no da historia.** Se paga la cuarta parte a la carrera que va antes, y nadie ha mirado si enseñó algo: las semanas en las que le toca ir antes, uno de los nueve puestos se la puede inventar entera. Con esa historia mandaría después en quién examina a las
  aspirantes, en lo que se cobra por ellas, en a qué carrera va cada uno y en el sorteo de los puestos de otra red. Si dejan de salir notas, la historia se queda como
  estaba, y se vuelve a mover siete épocas después de la primera que la tenga. Si en una época así cobró además una aspirante, tampoco cuenta lo suyo: contando solo eso, quien enseña a la IA de la red perdería su peso sin haberlo dejado.
- **De cada puesto, una.** En la que abre él la carrera, un puesto puede apuntar a cuentas suyas el trabajo que quiera y conseguir la nota. Hasta el 2 de enero de 2027, además, nadie miraba si le tocaba abrirla y podía abrirlas todas. Contando las últimas, fueran de quien fueran, a las quince épocas la historia
  era suya entera. Así tiene una de nueve, abra las que abra. Lo que no impide es que la gente de esas semanas se vaya yendo mientras él sigue (`docs/limites.md`).
- **Caducan al año.** Si no, en cuanto cinco de los nueve puestos dejaban de llevar mesa, lo que se hacía cuando la red era pequeña seguía siendo lo normal para siempre; y quien perdía un puesto conservaba su parte sin fin si el siguiente no llevaba mesa. A
  cambio, si durante un año fueran de un mismo puesto todas las semanas con nota, toda la historia sería suya. Lo impide el orden de cada semana, mientras abra alguno más («Cuál va antes»).
- **Ninguna pesa más de vez y media una normal,** se apunte en ella lo que se apunte. Con un puesto de los nueve se tiene así el 15 % de la historia, y el 20 % la vez que más (medido con 300 redes inventadas: `interno/libro/peso_test.go`). No hay escalón: una unidad más de
  trabajo no le quita a nadie de golpe la mitad del peso. Lo de la línea `x` no se baja nunca: ya no pasa de la historia que tenía cada cuenta, y bajándolo, quien enseña a una aspirante la iría perdiendo.
- La normal es la del medio. Si son pares, la menor de las dos del medio: con la mayor, a quien tuviera justo la mitad de los puestos que abren le bastaba con hinchar sus semanas para que lo normal fuera lo suyo, y se quedaba con más del 90 % de la historia; así
  tiene alrededor del 60 %. A cambio, a una red que crece se la recorta algo más mientras falten puestos por abrir, y si la mitad de las semanas están casi vacías, a todos les queda casi nada. Deja de servir si son suyas más de la mitad de las que cuentan.
- La media, y no la mejor de ellas: si no, juntar en una semana el trabajo de nueve daría nueve veces más peso que repartirlo.
- Lo mayor de las dos líneas, y no la suma: lo que hay en la carrera de una aspirante lo escribe quien la lleva, que puede apuntar a una cuenta suya toda la historia que tenga. Sumado, la historia crecería cada vez. Así, enseñar a
  la aspirante que cobra la conserva, y solo la aumenta enseñar a la IA de la red.
- Si una de esas épocas está pagada y nadie tiene sus cuentas, no se sabe quién tiene historia: ni se inventa ni cuenta como cero. Vuelve a saberse cuando los nueve puestos han abierto otra más nueva o, si alguno no abre, cuando esa cumple el año.

**Cuánto se guarda de esas carreras.** De la cadena de cada una, 32 MB: hasta el último paso que quepa del que su mesa guarda copia de lo aprendido (uno de cada `copia_cada`). Con la misma cadena, todos los puestos la cortan en el mismo paso, y se examina
hasta ahí. De las cadenas de todas, 256 MB, o la dieciseisava parte de la memoria si es menos. Si no caben, se van primero las de semanas ya cerradas, empezando por la más vieja, y después las que menos pesan; para una en la que no hay nadie con
historia no se quita ninguna cerrada en la que sí lo haya. De lo que escriben los equipos, 25 GB, o la cuarta parte del disco libre al arrancar si es más, y 90 como mucho; al llenarse deja de guardarse lo ya comprobado. El puesto al que no le cabe la
que tocaría examinar calla: no pide que se examine otra, y su nota ni la firma ni la para. Si la nota no sale al repetir la cuenta sí la para, que para eso no hacen falta los registros.

**Con qué se practica**, en cualquier carrera, no lo elige quien la abre. Lo miran cada equipo antes de entrar y cada puesto antes de pagar (`mejora/enjambre/ejercicios.py`, `niveles.py`):
- El azar de los ejercicios es el de la ronda pública que dice el nombre de la carrera («ronda N»), que tiene como mucho 15 minutos al abrirla. Con ese azar y la lista de lo que practica se fabrican otra vez, y tienen que ser los mismos (`banco`).
- La lista es la de su IA (`tareas` de su fichero) en una carrera que no sigue a otra. Si sigue a otra, los ajustes llevan la suya: `tareas` y `sondeo`, `{"tarea":[niveles]}`, que tampoco cambian la receta. Sale de las respuestas de la carrera a la que
  sigue, contando solo las de aportes que otro equipo rehízo y dio por buenos con todas las notas iguales, en pasos cerrados dentro de su semana, hasta un DIA antes de que acabe y no después del paso del que se parte. Cuentas con enteros.
- De lo que ya se practicaba se quita el nivel que se acierta más de 85 veces de cada 100 o se corta 10 o más. De lo que se sondeaba entra el que se acierta entre 15 y 75 y se corta menos de 10. Con menos de 64 respuestas no se cambia nada de lo que se
  practicaba, ni entra nada. Si quedan menos de tres tareas, sigue la lista de antes.
- Se sondean ocho parejas de tarea y nivel de las que ni se practican ni se acaban de sondear, sin las reservadas para el examen: las de menor `sha256("rv1/niveles\n<azar>\n<tarea>\n<nivel>")`. Uno de cada diez ejercicios es de sondeo. El examen no pregunta por ellas.
- El puesto que ya no tiene los registros de la carrera anterior lo dice y no lo mira. Los que los tienen no pagan una lista que no sea la que sale.

**El examen.** El de la red es el de siempre y no sabe nada de aspirantes. El de una aspirante es otro encargo de la misma semana y de la misma ronda, con `aspirante`. La que a `F + 4 DIA` no se había enseñado a los puestos no se examina esa semana. Sus preguntas: `P`, las mismas que contesta la red; `Q`, de las tareas y niveles que ella
practica y la red no, `round(preguntas · tareas de más / tareas de la red)` y como mucho `preguntas`; y `fuera`, de lo que nadie practica. Quien examina contesta con cuatro IA en su ordenador, a cada pregunta con todas: *suya*, lo que ella ha aprendido;
*red*, la IA que usa la red; *carrera*, lo que ha aprendido esa semana la carrera de la red; y *partida*, aquello de lo que partió ella. Las que coinciden se contestan una vez.
- `supera`: el menor de los extremos bajos del margen de suya − red y suya − carrera, en `P` y `Q`. `mejora`: el menor de `supera` y el extremo bajo de suya − partida. En milésimas de punto, y 0 si no pasan de cero.
- Las dos son 0 si en `fuera` el extremo alto de suya − red queda por debajo de cero.
- Examina la gente conocida, siempre tres cuentas, y si no llega, una de ellas puede ser de las que han enseñado esa semana **a la IA de la red** (sección 10). Se examinan tres aspirantes por semana como mucho: primero las de más respaldo, contando
  lo de cada cuenta solo en la que más ha enseñado, y mientras nadie tenga historia, con los puntos de la lista con la que nace la red; después, las de más unidades. El respaldo que va en el encargo y en la nota sale siempre de la historia: las primeras semanas es cero. Si la época e − 7 no se ha cerrado todavía, se espera.

**Su nota** es una nota como las demás, con `aspirante`, `supera` y `respaldo` al final, y se aprueba aparte: `keccak256("rv1/nota/<aspirante>/<semana>")`. Ninguna para a la de la red ni a las otras.

**Lo que se le paga.** Como mucho a una por semana, de las que tienen nota aprobada a tiempo. Con `P` lo que toca a enseñar esa semana y `u_e` lo que se crea por la carrera de la red, para cada una:

    s2  = el mayor `supera` de las demás que tengan al menos su respaldo, o 0
    M   = min(mejora sin lo ya dicho por sus notas, supera − max(s2, ya), 10000)
    u_a = min(floor(P · respaldo · 3 · M / (meta · 40000)), P − u_e)      y 0 si le enseñaron menos de max(1, min_nodos_pago) cuentas

`ya` son los puntos por encima de la IA de la red que ya se han pagado, a la aspirante que sea: por encima de ella no se pagan más puntos de los que hay. Sin esto, lo mismo se podría presentar con otro nombre cada semana, y cobrarlo
otra vez entero. Se cuenta con las líneas `n` y `a` de las cuentas pagadas, por orden, de las semanas seguidas hacia atrás en que la IA de la red era la misma, y como mucho 40. Lo que mejora ella acerca a todas, y se descuenta:

    ya = 0;  en cada una de esas semanas:  ya = max(0, ya − M de su línea n) + M de su línea a        (0 si no la hay)
    en la que se paga:                     ya = max(0, ya − M de su línea n)

Si una de esas semanas está pagada y nadie tiene sus cuentas, no se puede saber qué toca a una aspirante; nunca es cero.

Se reparte entre sus cuentas por lo que pone cada una en el respaldo, no por sus unidades: quien no tiene historia de enseñar no cobra. Si no, quien abre la carrera se llevaría lo de los demás apuntando de más a cuentas suyas.
Cobra la de mayor `u_a` y, en empate, la de nombre menor. Lo que aprende una es público: con esto, copiarlo en otra no da nada, y tampoco se lo quita a la primera, aunque a la copia le salga una nota algo mejor. De cualquiera cuenta solo
lo que hay hasta el apunte de su nota, que es `ultimo`: lo de después lo escribe quien lleva la carrera, y podría enseñar a cada puesto un final distinto. Para saber cuál cobra bastan las notas; los registros, solo los de esa.
No hay parte fija: enseñar a una que no gana no se paga, porque sin esa regla bastaría con inventarse una. Va en el resumen detrás de las líneas `e`, solo si `u_a` > 0, y en la propuesta, dentro de `ensenado`:

    a <aspirante> <carrera> <ultimo> <nota> <M> <T> <la época más nueva de la historia> <cuántas épocas> <respaldo> <u_a>
    x <cuenta> <lo que pone en el respaldo>                    por orden de dirección, sin las que ponen cero; suman el respaldo
    "aspirante":{"id":"<sha256>","carrera":"<sha256>","ultimo":"<sha256>","nota":"<sha256>"}

Lo de la carrera de la red no espera nunca por una aspirante: si pasados 3 DIA desde la madurez faltan sus registros o los puestos no se ponen de acuerdo sobre ella, la semana se cierra sin sus líneas.

**El relevo.** Los puestos lo proponen y lo firman solos, con siete DIA de aviso y tres que pueden pararlo:
- La misma IA cambia a lo que ha aprendido su carrera cuando `mejora` llega a 5.000. Si esa semana se le enseñó menos de la cuarta parte de lo que suma la historia de todas las cuentas, no cambia sola: esa nota paga, pero la pueden haber puesto los pocos que quedaban, y
  lo tiene que permitir una persona. En la historia están también quienes se pasaron a la aspirante que cobra: sin ellos, a los tres meses los que quedan ya no parecerían pocos. Sin historia no se mira.
- Otra IA ocupa su sitio si `supera` llega a 5.000; si es otro modelo, dos semanas seguidas. No puede pedir más de 24 GB de tarjeta. Entre varias, la de más respaldo; después, la de mayor `supera`, y después, la de nombre menor. Una nota más nueva solo quita lo ganado, o el sitio, si trae al menos la mitad del respaldo de la que ganó.
- Lo que aprendió la de antes no se borra: queda en las puertas, y sus carreras pueden seguir como las de una aspirante.
