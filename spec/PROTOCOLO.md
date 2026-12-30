# Protocolo rv1

Documento técnico. No es una oferta ni un libro blanco. Este fichero manda sobre cualquier otro.
Los tipos exactos están en `interno/tipos`, los relojes en `interno/perfil`, los sorteos en
`interno/sorteo`. Prohibido usar números con decimales en lo que dos ordenadores deban calcular igual.

## 1. Papeles

- **Nodo**: ordenador que ayuda. Solo abre conexiones de salida por HTTPS.
- **Puerta**: servidor de entrada. Cualquiera puede montar una. No firma pagos ni guarda preguntas.
- **Puesto** (9): guarda recibos, da acuses, rehace las cuentas y firma el informe de cada época.
- **Árbitro**: repite trabajos con su propio motor, alternando los que alguien pone en duda y todos los demás. Los que dice `red.json` y, si callan, los nueve puestos.
- **Contestador**: equipo identificado que responde a personas. Hoy, solo de la empresa, y no gana monedas.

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
informe mínimo (sección 5). Así, unas semanas sin gente no borran la historia de quien ya trabajó. Si no hay ninguna, o si sus cuentas se han perdido, `H` está vacía y repasa solo el árbitro. Con `S` = suma de `H` y las cuentas en orden de dirección, para `i = 0..255` y hasta tener tres:
`h = SHA-256("rv1/repaso" ‖ azar ‖ id ‖ u16(i))`; sale la primera cuenta cuya suma acumulada pasa de `u64(h[0:8]) mod S`. Se salta si es la cuenta del recibo
(la de su alta en T), si ya salió o si no tiene nodos de alta en T+1 con huecos > 0. De esos nodos, en orden de dirección, toca el número `u64(h[8:16]) mod cuántos`.

La cadena no dice los puntos, pero guarda la raíz de los pagos, que ata el texto entero (sección 5, punto 5): da igual quién enseñe unas cuentas, o dan esa raíz o no son esas. Un
puesto al que le falten las pide a los demás y las acepta de cualquiera. Las guardan todos los nodos (sección 9): basta con que las conserve una persona. Mientras una época `<= e − 7`
aún se pueda pagar, o no aparezcan las cuentas de la de referencia, no se sabe `H(e)`: no se ofrecen repasos ni se cierra `e`.
**Cuentas perdidas.** Un puesto que lleva 12 DIA buscando unas cuentas, con otros cinco al menos contestando y sin que las enseñe ninguno, las da por perdidas: `H(e)` queda vacía, el
resumen de `e` dice `ref=-<k>` y en esa época solo cuenta lo que digan los árbitros. Lo decide cada puesto por sí mismo y hacen falta seis en el mismo caso: con que las enseñe uno, no
pasa. No da historia ni puntos a nadie, y quien arbitra entonces ya podía pagar lo que quisiera. Si aparecen más tarde, valen para las épocas aún sin cerrar.

Los tres pueden repasar, y los tres cobran. `GET /v1/repasos/{T}/{nodo}` devuelve lo que le toca a un nodo; la puerta une las respuestas de los 9.
Nadie pierde nada por no repasar. Un nodo dedica a repasar como mucho una cuarta parte de su tiempo.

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
mientras repasa solo un árbitro que mira muy pocos recibos, el honrado tampoco cobra todo lo suyo, y ahí inventar puede salir mejor: `pruebas/trampas.py` lo mide.
Sin arreglar, en esa simulación: llevar a la IA, con cambios pequeños, a escribir texto que casi se adivina entero (de 2,7 a 2,8 veces) y elegir entre muchas identidades la lista de
ejercicios que mejor paga (de un 22 a un 34 % más; con un banco de ejercicios parecidos, nada).

**Repasos.** Un dictamen que vale, de un nodo no señalado, cobra `p` de `q(r)` si dice `bien` y el recibo cobra, o si dice `mal` y el recibo está anulado. La empresa tampoco
cobra por repasar: su dictamen cuenta como los demás. Los de cero puntos no salen en el resumen.

**El árbitro** repite `q(r)` alternando dos listas: los recibos en duda, y todos los demás por un orden que sale del azar público y pesa según `P(r)`
(de menor a mayor `u64(SHA-256("rv1/arbitro" ‖ azar ‖ id)[0:8]) / P(r)`). Deja para el final los de los nodos que ya tienen uno anulado o están señalados en la época. No da
preferencia a quien aún no tiene nada confirmado: si lo hiciera, bastaría con trabajar bien una vez. Un `mal` se repite entero antes de firmarlo, y se firma lo que salga la segunda
vez. Si se corta, sigue por donde iba (MOTOR, sección 6); lo que no llega a terminar no dice nada de nadie: el trabajo queda sin avalar, nunca «bueno». Castigos mayores (perder lo pendiente de otras épocas) apagados mientras `umbrales.castigos = false`.

**Entrada.** Todo el mundo puede darse de alta, pero lo que ocupa quien no tiene historia tiene un tope por turno en cada puesto (altas nuevas y bytes de recibos), para que
una avalancha de identidades nuevas no deje sin sitio a quien ya trabaja. Va con lo que dura el turno: en uno de 10 minutos, 500 altas nuevas, 2.000 cambios de alta y 64 MB de recibos sin comprimir. Cuando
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
   - línea 1: `rv1/resumen e=<e> red=<liquidador> u=<u> uso=<uso> meta=<D> ref=<k>`, con `k` = época de referencia de la historia; `-` si no hay, `-<k>` si sus cuentas se han perdido
   - una línea por recibo final, en orden de id: `r <id> <nodo> <cuenta> <turno> <puntos>`
   - una línea por dictamen que cobra, en orden de id: `d <id> <nodo> <cuenta> <turno> <puntos>`
   - una línea por cuenta con vales finales, en orden de dirección: `c <cuenta> <cargado> <gastado>`
   - una línea por cuenta con pago, en orden de dirección: `p <cuenta> <puntos> <nuevas> <uso_pagado>`
   `datos = sha256(resumen)`. El de una época pagada está también en el aviso `Publicado` que tiene el mismo `id` que su `Finalizado`.
   Salen todos los recibos finales de la época, también los que valen 0. Sin alta en ese turno, la cuenta es `-`.
3. `U` = suma de puntos de recibos y dictámenes. Todo cuenta en la época del turno T del recibo. `nodos` = cuentas distintas con puntos.
   `D = max(U, U_epoca_anterior, meta_fichas, 1)`. `U_epoca_anterior` es la suma de los puntos de las líneas `p` del resumen con el que se pagó la época `e − 1`: 0 si no se
   pagó o si se cerró con un informe mínimo.
   `L = Moneda.presupuesto(e)` leído en cadena sin ningún informe pendiente; de una época ya pagada se rehace con `acunadoAntes(e)`.
   `u = floor(L · U / D)`.
   **Informe mínimo.** Si `nodos < max(1, min_nodos_pago)` o sale `u = 0`, no se paga a nadie y la época se cierra con `u = 1`, `uso = 0`, ninguna línea `c` y una sola
   línea `p`: `p <fondo> 0 17 0`, donde `<fondo>` es el contrato Fondo (`contratos.fondo` de `red.json`, en minúsculas). Las líneas `r` y `d`, `meta` y `ref` salen
   como siempre. Solo si `L = 0`, cuando ya no quede nada por crear, no hay informe: `u = 0`, sin líneas `c` ni `p`.
4. Reparto de `17·u`: `nuevas_i = floor(17u · puntos_i / U)`; lo que sobra se da de uno en uno, por orden de dirección.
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
   **La cola.** Para demostrar lo pagado y seguir haciendo cuentas basta el final del resumen, desde su última línea `r` o `d`: las líneas `c` y `p`. La cola es
   `rv1/cola e=<e> red=<liquidador> antes=<n> estado=<64 hex>\n` y los bytes que van detrás de los `n` primeros, con `n` múltiplo de 64 y `estado` lo que lleva el SHA‑256 tras
   ellos. Siguiendo esa cuenta sale `datos` y, con las líneas `p`, la raíz: se comprueba igual que el texto entero. Ocupa unos 80 bytes por cuenta que cobra (40 comprimida), y no
   170 por trabajo: con 1.000 cuentas, unos 2 MB al año.
6. Un puesto firma solo si tiene todos los objetos (si le falta alguno lo pide por id), si su propia lista
   de finales está incluida en la propuesta y si su resumen es idéntico byte a byte.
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

Cualquiera repite todo con `red comprobar --epoca e`, que descarga los objetos de cualquier puesto.

## 6. Preguntas de personas

1. Quien pregunta crea `id` (32 bytes al azar, hex) y elige un contestador del directorio de `red.json`.
2. Cierra `{"mensajes":[{"rol","texto"}],"max_fichas","t_mil"}` con `cifrado.Cerrar(clave_x, id, …)`. El cifrado no esconde el
   tamaño: antes de cerrar, el JSON se rellena con espacios al final hasta un múltiplo de 512 bytes, y con el relleno no pasa de 65.024.
3. `POST /v1/preguntas {"id","nodo","enc","ct"}` (base64url) a una puerta. 202 aceptada, 429 espera, 503 sin equipos.
   Como mucho esperan dos preguntas de una misma red de origen (/24 o /48) por equipo, contando aparte las pagadas, y las de redes
   distintas salen por turnos: en cada vuelta, una de cada red, y antes quien no ha tenido turno en los últimos cinco minutos. Si en una puerta solo esperan
   redes que ya lo han tenido, las guarda de uno a cuatro segundos desde que el equipo queda libre, por si en otra puerta espera alguien que no. Quien pregunta
   mucho espera; no quita el sitio a los demás. Las puertas no se dicen unas a otras quién pregunta: la primera vez, quien lo hace por todas a la vez puede
   tener una respuesta seguida por cada una.
4. El contestador la recoge por sondeo, la abre, elige `sal` y devuelve trozos cifrados numerados. El sondeo dice en `puerta` el nombre con
   el que ha llegado a ella (el de su dirección, con puerto si lo lleva) y ninguna puerta admite el que es para otra: si no, una puerta tramposa
   repetiría en las honradas los que recibe y se quedaría con sus preguntas. Una puerta sabe su nombre por la conexión cifrada (el que se pidió al
   abrirla o, sin nombre, su dirección numérica); la cabecera `Host` solo vale sin cifrado, en la red de pruebas. Un servidor detrás de un reparto de
   direcciones no sabe la suya: en `red.json` tiene que ir por su nombre. El contestador solo sondea las puertas de `red.json`.
5. `GET /v1/preguntas/{id}/flujo?desde=n` (SSE). Eventos: `sal {"sal"}`, `trozo {"n","ct","fin"}`, `error {"codigo"}`,
   `espera {"segundos"}`; comentario `: sigo` cada segundo. Los trozos cifrados se guardan 5 minutos.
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
   `firma_paga`, `sin_credito` o `debe`, y la misma pregunta se puede enviar sin `paga`. Las pagadas salen antes; después de tres
   seguidas sale una sin pagar. La respuesta y la IA son las mismas.
8. Al terminar, la cuenta firma un vale por las fichas escritas, o por las leídas si se paró antes: nunca más de 1.024 ni más que
   los bytes del texto + 4. Si en 2 minutos no hay vale final, esa puerta no le deja pagar otra (`debe`) hasta que llegue o pase
   1 hora. No se debe una respuesta que falla o que acaba sin escribir nada (`vacia` en el último trozo), y se perdonan dos por hora
   que nadie llegó a leer.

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
- `GET /v1/ficheros/{sha256}` → manifiesto, campaña o banco (contenido fijado por su resumen).
- `POST /v1/objetos` `{"sobre":Sobre}` (nodo, recibo, dictamen, vale) → la puerta lo reparte a los 9 puestos →
  `{"id","acuses":[Sobre…]}` (puede traer menos de 6; el nodo reintenta por otra puerta).
- `POST /v1/finales` `Final` → `{"guardado_en":n}`; con `?con=objeto` lleva además `"sobre"`, el objeto entero (sección 9).
- `GET /v1/colas` → `{"puestos":n,"epocas":{"<e>":m}}`: cuántos puestos contestan y cuántos tienen las cuentas de cada época pagada.
  `GET /v1/epocas/{e}/cola` → `{"cola"}`; `POST /v1/epocas/{e}/cola {"cola"}` (hasta 8 MB) → `{"guardado_en":n}`. Quien la recibe comprueba la raíz en la cadena.
- `GET /v1/arbitrajes/{e}/{nodo}?desde=<ms>` → `{"piezas":[Final con "sobre"]}`: lo que dicen los árbitros de los trabajos de ese nodo, con sus acuses.
- `GET /v1/sillas` → `{"sillas":[{"silla","quien","desde","url","sobre"}]}`; `POST /v1/sillas {"sobre"}` → `{"nuevo"}` (sección 9).
- `GET /v1/repasos/{turno}/{nodo}` → `{"repasos":[{"recibo":Sobre,"j","a","acuses":[Sobre…],"puestos":n}]}` (recibos de `turno` que le tocan).
  `acuses` lleva el de cada puesto que ofrece ese recibo, comprobado por la puerta; `puestos` es cuántos son. Con menos de 3 no se ofrece. Quien
  repasa los comprueba también: al menos 3 de puestos distintos (`enlace.Acuses`). Así ni una puerta ni uno o dos puestos pueden darle
  trabajo inventado. Un puesto que aún no sabe la historia contesta 425 `sin_historia`.
- `POST /v1/sondeo` `{"sobre"}` de tipo sondeo `{"v","red","puerta","ms","libres"}` → espera hasta 25 s →
  200 `{"pregunta":{"id","enc","ct"}}` o 204. 409 `otra_puerta` si no es para ella.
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
  `GET /v1/repasos/{turno}/{nodo}` → como el de la puerta, con un solo acuse por recibo: el suyo;
  `POST /v1/propuestas {"sobre"}` → `{"firma":"0x…"}` o 409 con el motivo;
  `POST /v1/vetos {"id"}` → `{"firma"}`; `GET /v1/epocas/{e}/resumen` → texto; `GET /v1/altas?turno=T`;
  `GET /v1/creditos/{dir}` → `{"credito"}`; `GET /v1/vales/{cuenta}/{pregunta}` → `{"id","final","turno","fichas"}` o 404;
  `GET /v1/acciones` → `{"acciones":[{"id","accion","firma","veto","por_que"}]}` (sección 10).
  `GET /v1/colas` → `{"epocas":[…]}`; `GET` y `POST /v1/epocas/{e}/cola` y `GET /v1/arbitrajes/{e}/{nodo}`, como la puerta.
  Un arbitraje con `puesto` solo entra si quien lo firma lo ocupa y el recibo del que habla ya es final aquí: 403 `arbitro`, 409 `sin_recibo`.

## 8. Orden de programas

`red app` (interfaz local 127.0.0.1:7788), `red nodo`, `red servidor` (puerta + puestos + árbitro + contestador
según opciones), `red puente` (formato OpenAI en 127.0.0.1:7789/v1; con `--pagar`, sus preguntas gastan monedas), `red comprobar --epoca N`,
`red arbitro` (repite trabajos en un ordenador sin puesto ni puerta), `red cuentas` (guarda las cuentas de todas las épocas pagadas; `red nodo` y `red app` ya lo hacen),
`red cartera crear|ver|exportar|cobrar|recargar|enviar`, `red moneda ver|abrir` (abrir: solo la empresa), `red desplegar --perfil P`, `red detectar FICHERO`,
`red silla ver|pedir|ocupar|aceptar` (los nueve puestos), `red silla accion redactar|firmar|enviar|ver|vetar|ejecutar` y `red silla rescate redactar|firmar|ver|enviar|vetar` (sección 10), `red puertas ver|añadir|quitar` (puertas a mano),
`red simular`. Opciones comunes: `--red red.json`, `--datos DIR`. Salida: 0 bien, 1 fallo, 2 uso.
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
- cada nodo guarda también la cola de las cuentas de **todas** las épocas pagadas. Mira cada 6 horas si las tienen al menos seis puestos y, si no, se las da. Lo mismo hace `red cuentas`,
  que cualquiera puede dejar en marcha sin ayudar con la IA y sin cartera;
- las que aun así no enseñe nadie se rehacen con los trabajos vueltos a entregar, si dan la raíz que está en la cadena. Si a los 12 DIA tampoco, se dan por perdidas (sección 4) y para la
  época siguiente `U_epoca_anterior = 0`;
- arbitran los puestos nuevos, si callan los árbitros de `red.json`: también lo pendiente, dentro del mismo plazo. Hacen falta seis puestos con una IA detrás. Un servidor que lleva
  varios calcula una vez y firma por todos (`red servidor --arbitro`); quien tenga el puesto en un servidor pequeño puede arbitrar desde su ordenador (`red arbitro --cartera DIR`).

**Ocupar un puesto.** Se puede pedir (`aspirar`) si su titular lleva 60 DIA sin dar señales o si se le acabó el plazo, con los méritos
que pide el contrato, y ocupar 7 DIA después. Una cuenta, un puesto. `red servidor --cartera DIR` lleva los puestos de esas
carteras y, con `--pedir-sillas`, pide uno en cuanto queda libre y lo ocupa en cuanto se cumplen los 7 DIA. Las puertas que no están en `red.json` se apuntan a mano
(`red puertas añadir URL`) o se leen del contrato `Registro`, donde `red servidor --anunciar NOMBRE` tiene al día la suya; estar
ahí no las hace de fiar. Los datos de un puesto van en `DIR/<10 primeros dígitos del Liquidador>/`: cada red, los suyos.

**Lo que no se puede impedir.** El contrato distingue cuentas, no personas: una misma persona puede ocupar varios puestos con varias
cuentas. `GET /v1/estado` y `red silla ver` enseñan cuántos no son de la empresa: con 4 no puede pagar sola; con 7, ni frenar.
Tampoco que seis titulares de antes, de acuerdo, firmen con fecha de entonces trabajos falsos de su propio periodo mientras siga
abierta la entrega: es el mismo poder que tenían cuando ocupaban los puestos, y no alcanza a nada posterior.

## 10. Decisiones de los nueve puestos

Además de los pagos, los puestos deciden tres cosas y ninguna más: qué trabajos se hacen y con qué modelo (una *vigencia*), quién
ocupa un puesto y en qué se gasta el fondo común. El contrato pide 6 firmas para anunciar una acción (`programar`), la enseña 7 DIA y
después cualquiera la hace durante 28 DIA. Hasta que se haga, 3 puestos la paran (`vetarAccion`). Con 8 firmas se confirma una que
se vetó, y esa ya no se puede parar.

**El fichero.** Una sola forma de escribirlo; dan igual los espacios y nada más:

    {"v":1,"red":"<Liquidador, en minúsculas>",
     "vigencia":{"numero":1,"sha256":"…","direccion":"https://…"}      uno
     "puesto":{"numero":1..9,"sale":"0x…","entra":"0x…"}               de los
     "pago":{"a":"0x…","monedas":"1200,5"}                             tres
     "motivo":"en una línea, hasta 300 letras","tras_veto":true,"caduca":"2027-02-01T10:00:00Z"}

`tras_veto` solo aparece si es cierto. De ahí sale siempre la misma acción del contrato: `Registro.aprobar(keccak256("rv1/vigencia/<n>"),
sha256, direccion)`, `Liquidador.nombrar(numero−1, sale, entra)` o el envío de la Moneda desde el Fondo. `sal = SHA-256("rv1/accion\n" ‖
fichero sin espacios)`: quien firma, firma también el motivo. Se firma el resumen EIP-712 que da `Liquidador.resumenAccion`; el
identificador es el de la operación en el Fondo.

**Firmar.** Cada puesto comprueba por su cuenta, con la cadena y las puertas, y no firma si: la acción es de otra red o caduca más allá de
14 DIA; el contrato la rechazaría ahora mismo; ya firmó otra sobre el mismo asunto que todavía se puede anunciar, o hay otra
anunciada y en pie; quien entra no lo ha aceptado (`presente`, vale 60 DIA); no hay tantas monedas en el fondo, o la moneda seguirá
cerrada cuando toque pagar. Guarda la firma en su disco antes de enseñarla. Si lo guardado está dañado, no firma nada más.

**Quién decide.** Los puestos de un servidor firman solo lo que lleva `decisiones` en la última orden firmada por su dueño:
`{"permitidas":[<fichero>…],"vetar":["0x<id>"…]}`. El cuidador lo deja en `decisiones.json` y el servidor lo lee sin reiniciarse.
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

**Las cuentas de una vigencia.** Todo lo del turno T sale de la suya: qué ejercicio toca, cómo se hace y se repite cada intento, cuántas fichas
caben y los números con los que se juzga. Da igual que se repase, se arbitre o se cobre cuando ya vale otra. Un recibo de T vale si su `campana`
es la de uno de los trabajos de esa vigencia y su `manifiesto`, el de ese mismo trabajo, letra por letra. Cada intento vale
`floor(p · factor_mil / 1000)`, con la `p` de la sección 4, y así cuenta en todo: en `P(r)`, en el sorteo de qué se repasa y en lo que cobra quien
repasa. De un ordenador cuenta un solo recibo por turno, sea del trabajo que sea. Quien ha leído el Registro a la hora `h` sabe seguro con qué se
trabaja en los turnos que empiezan antes de `h + 1 DIA`. Un puesto no firma una época sin saberlo de todos sus turnos, ni una que tenga alguno con un
tipo de trabajo que no conoce: mejor parar que pagar mal.

**El cambio en marcha.** Nadie tiene que hacer nada. El programa baja el modelo nuevo en la hora siguiente a saber que se ha aprobado; un servidor, además,
lo abre un momento, para saber a tiempo si allí funciona. En el primer turno con él, dedica el primer
cuarto a los repasos del turno anterior, que se hacen con el de antes; después lo cierra, abre el nuevo y hace sus tareas. Nunca hay dos en la memoria.
Quien contesta termina la respuesta que tiene a medias, cambia y sigue. El modelo viejo se borra del disco; un árbitro lo guarda hasta que se cierran las
cuentas de lo que se hizo con él, y mientras le quede trabajo de los dos no cambia de uno a otro más de una vez por hora (DIA/24). Si el nuevo no cabe en un ordenador, el
programa lo dice, se da de baja y solo entrega lo que quedara por entregar. Para contestar se usa el modelo de la vigencia del turno en que se pregunta.
