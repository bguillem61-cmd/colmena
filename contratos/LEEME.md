# Contratos

**Estado: en pruebas. Ninguna persona ni empresa de fuera los ha revisado.** Los ha escrito una IA y otra IA ha intentado
romperlos. Eso no sustituye a una auditoría externa. La moneda será la definitiva desde el primer día y un contrato no se
puede corregir después de crearlo, así que la auditoría hace falta antes. Hoy no existe ninguna moneda.

Las reglas exactas están en [`../spec/CONTRATOS.md`](../spec/CONTRATOS.md). Aquí se cuentan con palabras sencillas.

## Qué hace cada uno

| Contrato | Para qué sirve |
|---|---|
| `Liquidador` | Nueve sillas publican las cuentas de cada semana y proponen lo que hace el Fondo. Al nacer crea los cuatro siguientes. |
| `Moneda` | Lleva los saldos. Solo crea monedas el Liquidador, una vez por semana, con un límite semanal y un tope total. |
| `Caja` | Guarda lo que se debe a quien trabajó y lo que las personas recargan para usar la IA. Paga solo a la cuenta de la lista. |
| `Boveda` | Guarda la parte de la empresa. Cada moneda sale 365 DIA después de crearse. |
| `Fondo` | Guarda la parte común. Todo lo que hace se anuncia 7 DIA antes. |
| `Registro` | Lista pública de puertas y de ficheros aprobados. Va aparte, no guarda monedas y se puede sustituir. |

Un solo envío crea los cinco primeros, y quien lo hace no se queda con ningún permiso.

`DIA` es la única unidad de tiempo: 86.400 segundos en una red normal y unos pocos en una prueba. `FIN` dice qué clase de
moneda es: con 0 es normal; con una fecha es de **ensayo**: no se abre nunca y ese día deja de funcionar.

## La moneda nace cerrada

La moneda es la definitiva desde el primer día, pero nace **cerrada**. Mientras lo está:

- Se gana trabajando, se cobra, se guarda, se gasta en la IA y se destruye.
- No se puede enviar a otra persona, ni a uno mismo, ni dar permiso a nadie para moverla.
- Lo gastado en la IA se destruye entero. Cuando esté abierta se destruirá el 30 % y el 70 % será de quien contestó.

La fecha en que se abre queda escrita al nacer (`apertura`): como mucho, 365 DIA después del comienzo.

**Qué puede hacer la empresa.** Una sola cosa y una sola vez: adelantar esa fecha con `abrir()`. Queda a la vista de todos y la
moneda se abre 7 DIA después.

**Qué no puede hacer**, ni ella ni nadie:

- Retrasar la fecha, anular el aviso o volver a cerrar la moneda.
- Abrirla de golpe, sin los 7 DIA, o abrirla solo para algunas personas.
- Cobrar antes su parte. Sus monedas salen 365 DIA después de crearse, esté la moneda abierta o cerrada.
- Cambiar lo que se destruye de una semana en cuanto pasa su primer segundo. Cuenta cómo estaba la moneda al terminar esa
  semana, aunque sus cuentas se paguen meses después.

**Si la empresa desaparece** o pierde su llave, la moneda se abre sola en la fecha escrita. Nadie tiene que hacer nada.

**La dirección de la empresa no cambia nunca.** Quien robe su llave puede adelantar la apertura (se vería 7 DIA antes, pero no
se podría parar) y se lleva su 10 % para siempre. Si la llave se pierde, ese 10 % no sale nunca. Por eso tiene que ser un
contrato, una cartera de varias firmas: cambia de llaves sin cambiar de dirección. El programa no crea la moneda definitiva
con otra cosa.

**Lo que el candado no impide.** Los contratos ven cuentas, no personas. Alguien puede entregar a otra persona la llave de su
cuenta, o trabajar poniendo para cobrar la cuenta de otro. Un contrato que cobra puede cambiar de dueño con lo que tenga
dentro; por eso, mientras la moneda está cerrada, el programa solo admite para cobrar cuentas normales. También se puede
firmar hoy un envío que valdrá cuando la moneda se abra: los programas no dejan hacerlo. Quien lo haya firmado por su cuenta
lo anula gastando su número con una recarga firmada de cero monedas.

## El camino de una semana de trabajo

1. La semana dura 7 DIA. Después se esperan 30 DIA para comprobar el trabajo.
2. Seis de las nueve sillas firman las cuentas. Cualquiera puede publicarlas.
3. Durante 3 DIA, tres sillas pueden vetarlas. Tras un veto hacen falta firmas nuevas; con ocho, ya no se pueden vetar.
4. Cualquiera las finaliza. Se crean las monedas: 85 % para quien trabajó, 10 % para la empresa y 5 % para el Fondo.
5. Cualquiera puede cobrar en nombre de otro. Las monedas llegan siempre a la cuenta de la lista.

La primera semana se crea como mucho 1/3000 de lo que falta hasta el tope. El límite sube poco a poco hasta 1/300 desde la
semana 52. Sube con el calendario, aunque no trabaje nadie: si el primer año estuviera vacío, la primera semana pagada podría
crear diez veces más.

Lo que una semana pagada deja sin crear no se crea luego de golpe: vuelve a lo que falta hasta el tope y sube un poco el límite
de las siguientes. Una semana sin pagar sí se puede pagar entera más tarde, y van una cada 3 DIA: tras un año parada, lo de 52
semanas se crearía en 156 DIA.

## Qué trabajos puede pagar esto

Cualquiera. Los contratos no saben qué trabajo pagan. Cada semana reciben una lista de «a esta cuenta, tantas monedas»,
firmada por seis sillas, y la huella de las cuentas enteras, que explican por qué trabajo. Hoy es resolver ejercicios y
repasarlos; mañana puede ser otro, sin tocar ningún contrato. Las reglas de cada trabajo y el reparto entre todos se
aprueban en el `Registro`, con 7 DIA de aviso. Lo aprobado no cambia nunca: cada versión lleva su número (`reparto/1`,
`reparto/2`...) y las viejas siguen ahí, con su hora. Por ejemplo:

| Trabajo | Cómo se pagaría |
|---|---|
| Aprender: mandar cambios de un modelo | Cada semana, según lo que mejora. Si solo se sabe al final, un adelanto por semana y el resto después |
| Examinar modelos con preguntas nuevas | Una cantidad por cada examen que coincida con los de otros |
| Probar variaciones y quedarse con la mejor | Algo para quien prueba y un premio para quien acierta. Una sola cuenta puede llevarse casi todo |
| Guardar ficheros | Una mota por cada prueba superada, juntadas hasta que compense cobrarlas |
| Contestar, traducir o entrenar por encargo | Con lo que pagan las personas cuando la moneda esté abierta; mientras esté cerrada, con monedas nuevas |
| Aportar datos o programas que se usan durante años | Una cantidad cada semana mientras se usen |
| El trabajo de un equipo o de un centro de cálculo | A cada persona, o a una cuenta común, que puede ser un contrato que reparte |
| Algo que un contrato nuevo sepa comprobar solo | A ese contrato, que paga según sus reglas |

Lo que condiciona a todos los trabajos, los de hoy y los de mañana:

- **Se paga por semanas y tarde.** Nada se cobra antes de 33 DIA desde que termina su semana. Lo que tarde más en
  comprobarse se paga en las cuentas de una semana posterior.
- **Hay un límite por semana para todos juntos.** Un trabajo grande se paga a plazos.
- **Un trabajo de meses se paga por trozos, semana a semana.** Pagado de golpe al final cuenta como una sola semana, y quien lo
  hizo tendría menos mérito para pedir una silla que quien cobra una mota cada semana. Lo que sale de lo que pagan las
  personas no da mérito: hay que añadirle algo de monedas nuevas.
- **Cada cuenta cobra una vez por semana.** Si hace varios trabajos, se suman: una segunda hoja no se podría cobrar.
- **El reparto 85, 10 y 5 es el mismo para todos.**
- **Firman las mismas nueve sillas.** Si hay dudas sobre un trabajo, se saca de las cuentas de esa semana y se paga más
  adelante. Si no, un veto pararía también los demás.
- **Una semana cobrada cuenta como semana trabajada, aunque sea una mota.** Lo que paga muy poco debe juntarse hasta una
  cantidad mínima, para que no salga casi gratis poder pedir una silla.
- **Con la moneda cerrada, un contrato puede cobrar pero no repartir**, y el Fondo tampoco paga a nadie. Hasta que se abra,
  todo va en la lista semanal, una hoja por persona.
- **No hay fianzas.** Lo que responde de una trampa es lo que queda por cobrar. Con la moneda abierta, un contrato nuevo
  puede guardar fianzas sin cambiar nada de esto.

## Las nueve sillas

Una silla no se queda nunca vacía: su titular la usa hasta que otra persona la ocupa. Se puede pedir sin permiso de nadie:

- **Si está callada** (60 DIA sin firmar ni dar señales), basta con haber cobrado una semana.
- **Si le ha caducado el plazo**, hay que haber cobrado 3 de cada 5 semanas pagadas, como mucho 26, y tener más mérito que su
  titular. Si la siguiente semana sin pagar empezó hace más de 240 DIA, basta con haber cobrado una y tener más mérito que él.

Si la piden varias personas, es para la de más mérito. **El mérito** cuenta primero las semanas cobradas, pero solo hasta esas 3
de cada 5. Entre quienes llegan, decide cuánto ha ganado cada cual en toda su vida. Así no basta con estar siempre y no hacer
casi nada, ni con mucha potencia durante unos días. Quien llega tarde tiene que superar todo lo que ganó el titular.

Quien la pide espera 7 DIA a la vista de todos y tiene otros 7 para ocuparla. Si se le pasan, tiene que volver a pedirla. Y si
su titular cobra lo que tenía pendiente, vuelve a tener más mérito y da señales, también. Se sienta por 365 DIA.

El Fondo puede cambiar a un titular que no ganó su silla trabajando, una vez cada 7 DIA y solo por alguien que lo haya aceptado.

**Desde el DIA 548, la mayoría del trabajo puede cambiar las sillas que quiera.** Basta con que firmen cuentas que suman más de la
mitad de todo lo ganado trabajando desde el principio. Se cumple en el momento, por 365 DIA, y nadie lo puede vetar. Es la salida
cuando unas pocas sillas lo bloquean todo o se quedan con la red. Firmar no cuesta nada; quien entrega las firmas paga la comisión, y
puede hacerlo en varias veces. Se hace con `red silla rescate`:

- **Solo suma quien ha cobrado 3 de cada 5 semanas pagadas, como mucho 26:** lo mismo que se pide para una silla caducada. Si no,
  alguien que llegara el último mes con mucha potencia podría llevarse las nueve. También vale la misma excepción: si la red lleva
  parada más de 240 DIA basta una, porque nadie puede cobrar las que le falten. La firma de quien no llega no estropea nada: no cuenta
  y ya está. Lo que se pide en cada momento se lee en `semanasPedidas()`.
- **Lo que está sin cobrar no suma a favor de nadie, pero sí cuenta en el total.** Quien tenga algo pendiente debe cobrarlo antes de
  que se entreguen las firmas. Se puede cobrar aunque los pagos nuevos estén frenados.
- **Empieza el DIA 548, no antes.** Hasta entonces, si la empresa da señales, nadie de fuera tiene más de cuatro sillas: con ellas se
  puede frenar, pero no pagarse a uno mismo. Si empezara el 365, quien tuviera la mitad del trabajo mandaría medio año antes.
- Las firmas valen 60 DIA como mucho. Cuando se cumple un relevo, dejan de valer todas las que hubiera de antes.
- Hay que proponer las nueve sillas, también las que se quedan como están. Si se deja alguna fuera, cualquiera de las personas
  propuestas puede sentarse antes en ella y hacer que falle todo: nadie puede tener dos.
- El contrato no pregunta a las personas propuestas si quieren. La orden avisa de quién no ha dicho que sí.

Los contratos guardan dos listas que solo crecen: `cambios`, quién ha tenido cada silla y desde cuándo, y `acciones`, todo lo que
se ha anunciado para el Fondo. Quien no pudo mirar los avisos a tiempo lo encuentra ahí.

**Quien tenga una silla debe:**

- **Dar señales cada pocas semanas** con `presente`, aunque firme siempre. Quien entrega las cuentas elige qué seis firmas lleva
  y puede dejar fuera la suya. Si pasa 60 DIA sin señales, otra persona puede quedarse con su silla durante un año. El programa
  lo hace solo a los 45.
- **Mandar un veto el primer día, no el último.** Si una de las firmas es de una silla que acaba de cambiar de dueño, el veto
  entero falla y hay que repetirlo con la firma nueva. Por eso también conviene ocupar las sillas pedidas en cuanto se puede.
- **Si alguien pide su silla, cobrar todo lo pendiente y dar señales**, no solo cobrar lo justo: quien la pide puede tener
  semanas guardadas sin cobrar.
- **Firmar solo cuentas que sumen lo justo.** Los contratos no pueden comprobarlo. Si las cuentas de una semana suman más que lo
  que hay para repartir, los últimos no cobran nunca; si suman menos, lo que sobra se queda ahí.
- **No firmar una semana mientras la anterior siga sin pagar.** Quien tenga esas firmas podría publicarla antes, y la semana
  saltada ya no se podría pagar. Se arregla vetando a tiempo.
- **Poner una fecha cercana al firmar una acción del Fondo**, 14 DIA como mucho. El contrato acepta cualquiera. Las firmas que no
  se envían dejan de valer en la fecha que llevan escrita; antes, se anulan gastando su `sal` con otra acción que no haga nada.
- **No tener esa llave en una cartera de navegador** (el motivo está más abajo, en EIP-7702).

## Lo que nadie puede hacer

Ni la empresa, ni las nueve sillas juntas, ni quien los desplegó:

- Crear más de 1.000.000.000 de monedas en total, pasar del límite de una semana o pagar dos veces la misma.
- Cambiar el reparto, los plazos, el número de firmas o el código. No hay forma de parar la moneda.
- Quitarle monedas a otra persona o congelar su cuenta.
- Adelantar las monedas de la empresa o enviarlas a otro sitio.
- Con la moneda cerrada, pasar monedas de una persona a otra. En un ensayo, nunca.
- Volver a cerrar la moneda o impedir que se abra en su fecha.
- Usar el Fondo sin avisar 7 DIA antes, anunciar una acción con firmas caducadas, guardarse una ya anunciada más de 28 DIA o dar
  permiso sobre sus monedas.
- Cambiar o borrar lo que ya está aprobado en el Registro, o lo que cuentan `cambios` y `acciones`.
- Echar con un nombramiento a quien ganó su silla trabajando, o nombrar a alguien sin su consentimiento.
- Parar un relevo que han firmado cuentas con más de la mitad de lo ganado, o hacer uno con la mitad justa o menos.
- Dejar una silla vacía o dar dos a la misma cuenta.

## Lo que sí puede pasar

### Con las sillas

- **Los contratos no saben si un trabajo es bueno.** Solo comprueban firmas y límites. Seis sillas compinchadas pueden
  publicar cuentas falsas. Si nadie las veta a tiempo se pagan y no se recuperan. Pueden llevarse hasta el límite de
  cada semana, lo recargado sin usar y, avisando antes, el Fondo. Con la moneda cerrada, lo recargado y el Fondo no se los
  pueden llevar; solo destruirlos.
- **Al principio las nueve sillas son de la empresa.** Cuatro caducan a los 365 DIA, tres a los 548 y dos a los 731. Solo
  cambian de manos si las pide alguien que haya trabajado bastante.
- **Tres sillas hostiles paran los pagos, y las otras seis no pueden echarlas.** Mientras tanto no se llevan nada. Antes del DIA 365
  pueden ser tres llaves robadas; por eso ningún ordenador debe llevar más de dos sillas. Después bastan tres cuentas que hayan
  ganado cada una un poco más que cualquier otra: con 40 personas que trabajan lo mismo, un 7 % del trabajo; con 100, un 3 %. Con la
  red parada nadie gana mérito, así que nadie se las quita. **La salida es la mayoría, desde el DIA 548.** Un bloqueo que empiece el
  372, en cuanto se pueden sentar, dura casi seis meses. Si más de la mitad de lo ganado es de gente que lleva poco, uno más: hasta el
  576, cuando la red lleva 240 DIA parada. No hay prisa: lo que suma cada cual no cambia, y después se pagan todas las semanas que quedaron
  atrás, una cada 3 DIA. Eso, si las vetan todas. Si dejan pasar una posterior con trabajo, las anteriores ya no se pueden pagar.
- **Las semanas vacías pueden tapar esas salidas.** Cada una cuenta como pagada: retrasa los 240 DIA y sube hasta 26 las semanas que
  se piden, para una silla caducada y para sumar en el relevo. Tres sillas que veten todas las semanas con trabajo y dejen pasar las
  vacías seguirían ahí años después si más de la mitad de lo ganado es de gente que lleva poco. El contrato no lo impide. Lo impiden
  los programas: mientras haya una semana con trabajo sin pagar porque otras sillas no dejan, no cierran ninguna vacía posterior sin
  que lo decida una persona.
- **Tres llaves de la empresa robadas y, además, un mes de mucha potencia se llevan la red.** Por separado no, pero juntas sí, el DIA
  548. La potencia da más de la mitad de lo ganado, y las tres llaves paran la red 240 DIA: entonces basta con haber cobrado una
  semana. Nadie lo puede impedir, porque los demás ya no suman la mitad. Cuanto antes la paren, menos potencia hace falta durante ese
  mes: en la semana 40, seis veces la de todos los demás juntos; en la 10, el doble. Solo sirve si ninguna de esas tres sillas caduca
  el 365. Por eso cada ordenador debe llevar, como mucho, una de las cinco que caducan después: así hay que robar tres ordenadores.
- **Siete sillas hostiles se quedan con la red, y ahí sí hay prisa.** Con siete cuentas como esas (un 15 % del trabajo con 40
  personas, un 7 % con 100) tienen cuatro a los 372 DIA y siete a los 555. Desde entonces se pagan a sí mismas, hasta unos 2,8
  millones de monedas por semana, y todo eso cuenta como ganado. Cuando suma más que lo de la gente, la mayoría es suya para
  siempre:

  | Lo que se había creado hasta entonces, de lo que se podía | Semanas falsas que les bastan |
  |---|---|
  | 1 % | 1 |
  | 5 % | 3 |
  | 10 % | 6 |
  | 50 % | 28 |
  | 100 % | 61 |

  **Qué hacer:** reunir las firmas dentro de los 3 DIA que tarda en pagarse la primera semana falsa. En cuanto se cumple el
  relevo, tres de las sillas nuevas la vetan a mano con `red silla rescate vetar`. Mejor aún, no esperar a que tengan siete: entre el
  DIA 548 y el 555 ya hay relevo y todavía no las tienen.
- **Quien tenga más de la mitad del trabajo manda desde el DIA 548**, en las nueve sillas, sin aviso y sin veto. Las cuentas de la
  empresa no suman ahí: por trabajar no ganan nada. Esa regla está en las cuentas de cada semana, que cualquiera puede rehacer;
  el contrato no la conoce, ni sabe si alguien usa otras cuentas. No hace falta haber estado desde el principio. Esto es lo que tiene
  que poner alguien que llega más tarde para pasar de la mitad justo el DIA 548, frente a todos los demás juntos:

  | Semanas trabajando a tope | Si la red tiene sitio de sobra | Si crea todo lo que puede desde el principio |
  |---|---|---|
  | 4 | 12,3 veces su potencia | no puede |
  | 13 | 3,8 veces | no puede |
  | 26 | 1,9 veces | 150 veces |
  | 52 | 1,1 veces | 1,3 veces |
  | 73, todas | la misma | la misma |

  Con menos de 26 semanas cobradas no suma nada. Pero **las semanas se cumplen trabajando muy poco en cada una**: quien cobre una
  miseria durante cinco meses y ponga 12,3 veces la potencia de los demás solo el último, también lo consigue. Si además reparte ese mes en
  tres cuentas, lo hace antes del DIA 330 y para los pagos en cuanto puede sentarse, el 372, le bastan unas 7 veces: lo de los demás deja
  de crecer.
- **Una red joven que se para sola queda en manos de quien más ganó, aunque fuera en una semana.** Con pocas semanas pagadas y 240 DIA sin
  pagar, cualquiera que haya cobrado una suma para la mayoría. El DIA 548 puede llevarse las nueve sillas, también las que no han caducado.
  Lo evita un solo pago reciente, aunque sea de una semana vacía.
- **Las firmas se pueden comprar.** Firmar es gratis y no quita nada a quien firma: ni monedas ni silla. Quien reúna más de la mitad
  pagando a la gente manda igual que quien la tenga trabajando.
- **Para la mayoría cuenta todo lo ganado, también lo de quien ya se fue** o no llega a las semanas. Si más de la mitad es de gente
  así, no hay relevo posible. Mientras siga pagando, le pasa a una red con sitio de sobra que doble su tamaño cada 11 semanas o menos:
  casi todo es de gente nueva. Y con la moneda abierta, quien firma unas cuentas falsas puede apuntar además como trabajo el 70 % de lo
  que las personas habían recargado: es otro motivo para llegar antes de que se pague la primera.
- **Un año después de un relevo caducan las nueve sillas a la vez.** Las personas echadas conservan todo lo que ganaron. Si siguen ahí
  y tienen más mérito que quien ocupa esas sillas, pueden pedir las nueve de golpe. Hay que repetir el relevo antes de que caduquen, y
  así cada año.
- **En las sillas de un relevo el Fondo no puede nombrar a nadie**, como en las que se ganan trabajando. Si alguna de las personas
  sentadas pierde su llave, hacen falta 60 DIA de silencio y que otra la pida, o firmar otro relevo.
- **Lo que se hubiera confirmado en firme, con ocho sillas, no lo para nadie**, tampoco las sillas nuevas. Lo demás que dejaran
  a medias las de antes sí se puede vetar.
- **Un parón de 240 DIA entrega la red.** Si nadie publica cuentas en ese tiempo, cualquiera que cobrara una sola semana puede
  pedir las sillas caducadas. Las de la empresa nacen sin ningún mérito, y dar señales no las salva. Se cuenta desde que
  empezó la siguiente semana sin pagar: son 207 DIA desde el último pago, y también le pasa a una red que vuelve hasta que
  se pone al día. Se evita publicando todas las semanas, aunque no haya trabajo: basta con crear 20 wei. Salvo durante un
  bloqueo, como se dice arriba.
- **Quien ganó su silla trabajando no puede cambiar de llave.** Si se la roban, el ladrón firma con ella hasta que caduque, o
  hasta que la mayoría la cambie.
- **Si la moneda se crea antes de que empiece la primera semana**, las sillas cuentan su silencio desde que se crea. Con 60 DIA de
  adelanto, las que no firmen el primer informe ya estarían calladas.

### Si se pierden llaves de sillas

| Llaves perdidas de las nueve | Qué pasa |
|---|---|
| Hasta 3 | Se sigue pagando. Las otras seis cambian las perdidas con el Fondo, una cada 7 DIA |
| 4 | No se puede pagar hasta que una cuenta que ya haya cobrado ocupe una silla, unos 67 DIA después |
| 5, 6, 7, 8 o 9 | Lo mismo, con 2, 3, 4, 5 o 6 cuentas distintas que ya hayan cobrado |
| 4 o más antes del primer cobro (DIA 40 como pronto) | No hay salida: hay que crear otra moneda. Nadie tenía saldo todavía |

La última fila es el momento más delicado. Hasta el primer cobro hay que tener una copia cifrada y sin conexión de las nueve
llaves. Si se rompe un ordenador, los sustitutos se anuncian el mismo día: rehacer tres sillas lleva 21 DIA. **Si la empresa
desaparece** con las nueve, hacen falta esas seis cuentas; con menos, los pagos no vuelven. Desde el DIA 548 la mayoría del
trabajo puede, además, poner nueve nuevas de una vez.

### Con lo que se debe

- **Lo que hay en tu cartera está en la cadena. Lo que aún no has cobrado y lo recargado sin gastar dependen de que alguien
  conserve las cuentas de cada semana.** La cadena solo guarda su huella: si desaparecieran todas las copias, quien no hubiera
  cobrado no podría demostrarlo, y lo suyo se quedaría dentro para siempre.
- **En un ensayo**, lo trabajado en sus últimos 40 DIA no llega a cobrarse.

### Con lo demás

- **Quien ejecuta una acción del Fondo elige el momento.** El Fondo no debe hacer nada cuyo resultado dependa del segundo
  exacto. Un pago anunciado con la moneda cerrada vale si se abre dentro de su plazo.
- **Si hay dos aprobaciones de la misma versión anunciadas a la vez**, vale la primera que se ejecute, y la puede ejecutar
  cualquiera. Hay que vetar a tiempo la que no se quiera, o aprobar la buena con el número siguiente. Los programas eligen por
  el número, nunca por la hora.
- **Una cuenta normal que ha delegado en un programa** (EIP-7702, lo hacen algunas carteras) cobra igual, pero sus recargas
  firmadas y sus firmas de silla solo valen si ese programa sabe comprobarlas. Se arregla quitando la delegación.
- **Esta moneda no se puede apagar.** Mudarse a otra red sería destruir aquí y crear allí, y seis sillas podrían seguir creando
  aquí. Creando siempre el máximo, en unos 310 años el límite semanal llega a cero y ya no se podrá pagar ninguna semana.
- **Unas pocas cosas no dejan aviso**: el informe olvidado que se cambia por otro, que alguien acepte una silla y la fecha de
  apertura con la que nace la moneda. La primera y la última se leen en los contratos; la segunda se comprueba simulando el
  nombramiento.
- **Apuntarse en el Registro no cuesta más que la comisión.** Alguien puede llenarlo de puertas falsas; las que ya conoces siguen
  valiendo.
- Lo enviado por error a un contrato no se puede devolver. Lo anunciado en el Registro queda a la vista para siempre, y un
  nombre puede llevar dentro la dirección de una casa: no anuncies uno así.

## Compruébalo tú

Hacen falta [Foundry](https://getfoundry.sh) y Node.

```
cd contratos
npm ci                                      # la única dependencia, con su versión exacta
forge test                                  # todas las pruebas, unos minutos
FOUNDRY_PROFILE=fuerte forge test           # las mismas con mucho más azar, horas
forge test --match-contract GasTest -vv     # cuánto cuesta cada cosa
./exportar.sh --comprobar                   # abi/ es exactamente lo que se compila
```

Foundry baja el compilador (solc 0.8.39). Si ya lo tienes: `FOUNDRY_SOLC=/ruta/a/solc-0.8.39 forge test`.

Para saber si las pruebas valen algo, `mutar.py` rompe los contratos a propósito de 888 formas pequeñas y mira si alguna
se queja. La última pasada entera es de justo antes de los últimos cambios del relevo: de 886, notaron 856; 11 ni compilan y 19 no
cambian nada, explicados uno por uno en el propio fichero. Después se han repetido las 85 de las líneas del relevo: notan 84, y la
otra no cambia nada. Tarda de una a varias horas en un ordenador, así que se puede repartir. En la primera de seis máquinas:

```
python3 mutar.py --parte 1/6 --trabajadores 4      # y 2/6, 3/6... en las demás
```

El mismo código da siempre los mismos bytes, así que cualquiera puede compararlo con lo desplegado. Si cambias un
contrato, ejecuta `./exportar.sh`: los programas usan los ficheros de `abi/` y una prueba falla si se quedan viejos.

## Qué miran las pruebas

| Fichero | Qué comprueba |
|---|---|
| `Manejador.sol`, `Invariantes.t.sol` | 1.500 vidas al azar (192.000 pasos) comparadas con un modelo escrito aparte: abierta, cerrada y de ensayo |
| `Apertura.t.sol` | La moneda cerrada, el aviso y la apertura, al segundo, y lo que se destruye antes y después |
| `Ensayo.t.sol` | 900 combinaciones de quién envía qué a quién, cerrada y abierta, y que en un ensayo nada pasa de una persona a otra |
| `Trabajos.t.sol` | Trabajos que hoy no existen: tres tipos en una semana, equipos, plazos, motas y reglas que cambian |
| `revision/` | Los ataques de cuatro revisores antes de crear la moneda. Los que funcionaban ya no; los `test_limite_` enseñan lo que sigue siendo posible. También cinco años de vida, cien de números y lo que cuesta en Arbitrum |
| `Permisos.t.sol` | Cada función, llamada por todo el que no debe. Falla si aparece una función sin clasificar |
| `Liquidador.t.sol`, `Sillas.t.sol` | Firmas, vetos, plazos al segundo, méritos y relevos |
| `Mayoria.t.sol` | El relevo por mayoría: los dos ataques de los que saca, la mitad justa, quién suma, firmas malas y lo que queda a medias |
| `Ataques.t.sol` | Trampas de sillas compinchadas y límites conocidos |
| `Simbolico.t.sol` | 22 demostraciones que valen para cualquier dato posible, no solo para los probados (hace falta Halmos) |
| `Vectores.t.sol` | Que los contratos, los programas en Go y otros dos cálculos dan lo mismo |
| `Moneda`, `Caja`, `Boveda`, `Fondo`, `Registro` | Las reglas de cada contrato |

## Tamaños y costes

La red admite 24.576 bytes por contrato y 49.152 para crearlo.

| Contrato | Bytes | | Operación | Gas |
|---|---|---|---|---|
| `Liquidador` | 17.516 (42.661 al crearlo) | | Desplegar los cinco | 8.861.825 |
| `Moneda` | 6.801 | | Publicar con 9 firmas | 319.455 |
| `Fondo` | 6.242 | | Finalizar | 258.877 |
| `Registro` | 4.503 | | Cobrar una cuenta | 100.939 |
| `Caja` | 3.631 | | Cobrar 50 cuentas | 2.888.846 |
| `Boveda` | 2.404 | | Recargar con firma | 108.018 |
| | | | Anunciar un pago del Fondo con 6 firmas | 399.973 |
| | | | Entregar 490 firmas de un relevo | 7.514.650 |

En una transacción caben unas 490 firmas de un relevo: la red no admite más de 95.000 bytes. Por gas cabrían unas 2.000.
