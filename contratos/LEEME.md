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
- Cambiar lo que se destruye de una semana ya empezada. Cuenta cómo estaba la moneda al terminar esa semana, aunque sus
  cuentas se paguen meses después.

**Si la empresa desaparece** o pierde su llave, la moneda se abre sola en la fecha escrita. Nadie tiene que hacer nada.

**Lo que el candado no impide.** Los contratos ven cuentas, no personas. Alguien puede entregar a otra persona la llave de su
cuenta, trabajar poniendo para cobrar la cuenta de quien le paga, o firmar hoy un envío que valdrá cuando la moneda se abra:
por eso los programas no dejan firmar envíos antes. Quien robe la llave de la empresa puede adelantar la apertura; se vería 7
DIA antes, pero no se podría parar. Esa llave debe ser de varias firmas o estar guardada en un aparato sin conexión.

## El camino de una semana de trabajo

1. La semana dura 7 DIA. Después se esperan 30 DIA para comprobar el trabajo.
2. Seis de las nueve sillas firman las cuentas. Cualquiera puede publicarlas.
3. Durante 3 DIA, tres sillas pueden vetarlas. Tras un veto hacen falta firmas nuevas; con ocho, ya no se pueden vetar.
4. Cualquiera las finaliza. Se crean las monedas: 85 % para quien trabajó, 10 % para la empresa y 5 % para el Fondo.
5. Cualquiera puede cobrar en nombre de otro. Las monedas llegan siempre a la cuenta de la lista.

La primera semana se crea como mucho 1/3000 de lo que falta hasta el tope. El límite sube poco a poco hasta 1/300 desde la
semana 52. Lo que no se crea una semana no se crea después de golpe.

## Qué trabajos puede pagar esto

Cualquiera. Los contratos no saben qué trabajo pagan. Cada semana reciben una lista de «a esta cuenta, tantas monedas»,
firmada por seis sillas, y la huella de las cuentas enteras, que explican por qué trabajo. Hoy es resolver ejercicios y
repasarlos; mañana puede ser otro, sin tocar ningún contrato. Las reglas de cada trabajo y el reparto entre todos se
aprueban en el `Registro`, con 7 DIA de aviso. Por ejemplo:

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
- **Cada cuenta cobra una vez por semana.** Si hace varios trabajos, se suman: una segunda hoja no se podría cobrar.
- **El reparto 85, 10 y 5 es el mismo para todos.**
- **Firman las mismas nueve sillas.** Si hay dudas sobre un trabajo, se saca de las cuentas de esa semana y se paga más
  adelante. Si no, un veto pararía también los demás.
- **Una semana cobrada es una semana de mérito, aunque sea una mota.** Lo que paga muy poco debe juntarse hasta una cantidad
  mínima; si no, el mérito para pedir una silla saldría casi gratis.
- **Con la moneda cerrada, un contrato puede cobrar pero no repartir.** Hasta que se abra, mejor una hoja por persona.
- **No hay fianzas.** Lo que responde de una trampa es lo que queda por cobrar. Con la moneda abierta, un contrato nuevo
  puede guardar fianzas sin cambiar nada de esto.

## Las nueve sillas

Una silla no se queda nunca vacía: su titular la usa hasta que otra persona la ocupa. Se puede pedir sin permiso de nadie:

- **Si está callada** (60 DIA sin firmar ni dar señales), basta con haber cobrado una semana.
- **Si le ha caducado el plazo**, hay que haber cobrado tres de cada cinco semanas pagadas, como mucho 26, y tener más
  trabajo cobrado que su titular. Si la red lleva más de 240 DIA parada, basta una semana.

Quien la pide espera 7 DIA a la vista de todos. Si la piden varias personas, es para la que más semanas haya cobrado. Se
sienta por 365 DIA. El Fondo también puede cambiar a un titular que no ganó su silla trabajando, una vez cada 7 DIA y
solo por alguien que lo haya aceptado. La función `cambios` cuenta quién ha tenido cada silla y desde cuándo.

## Lo que nadie puede hacer

Ni la empresa, ni las nueve sillas juntas, ni quien los desplegó:

- Crear más de 1.000.000.000 de monedas en total, pasar del límite de una semana o pagar dos veces la misma.
- Cambiar el reparto, los plazos, el número de firmas o el código. No hay forma de parar la moneda.
- Quitarle monedas a otra persona o congelar su cuenta.
- Adelantar las monedas de la empresa o enviarlas a otro sitio.
- Con la moneda cerrada, pasar monedas de una persona a otra. En un ensayo, nunca.
- Volver a cerrar la moneda o impedir que se abra en su fecha.
- Usar el Fondo sin avisar 7 DIA antes, guardarse una acción más de 28 DIA o dar permiso sobre sus monedas.
- Echar con un nombramiento a quien ganó su silla trabajando, o sentar a alguien sin su consentimiento.
- Dejar una silla vacía o dar dos a la misma cuenta.

## Lo que sí puede pasar

- **Los contratos no saben si un trabajo es bueno.** Solo comprueban firmas y límites. Seis sillas compinchadas pueden
  publicar cuentas falsas. Si nadie las veta a tiempo se pagan y no se recuperan. Pueden llevarse hasta el límite de
  cada semana, lo recargado sin usar y, avisando antes, el Fondo. Con la moneda cerrada, lo recargado y el Fondo no se los
  pueden llevar; solo destruirlos.
- **Al principio las nueve sillas son de la empresa.** Cuatro caducan a los 365 DIA, tres a los 548 y dos a los 731. Solo
  cambian de manos si las pide alguien que haya trabajado bastante.
- **Tres sillas hostiles pueden parar los pagos.** No pueden llevarse nada. Se las puede sustituir cuando caducan, salvo
  que sean justo las tres cuentas con más trabajo cobrado: entonces el bloqueo no tiene salida.
- **Si la empresa desaparece**, seis cuentas que hayan cobrado al menos una semana pueden ocupar las sillas unos 67 DIA
  después de la última firma. Si nadie ha cobrado todavía, los pagos no vuelven.
- **Una silla no debe firmar una semana mientras la anterior siga sin pagar.** Quien tenga esas firmas podría publicarla
  antes, y la semana saltada ya no se podría pagar. Se arregla vetando a tiempo.
- **Una firma que se queda fuera del envío no cuenta como señal de vida.** Quien tenga silla debe llamar a `presente` de
  vez en cuando.
- **Quien ejecuta una acción del Fondo elige el momento.** El Fondo no debe hacer nada cuyo resultado dependa del segundo
  exacto.
- **Con la moneda cerrada, el Fondo no puede pagar a nadie.** Solo puede recargar y destruir. Un pago anunciado antes vale si
  la moneda se abre dentro de su plazo.
- **En un ensayo**, lo trabajado en sus últimos 40 DIA no llega a cobrarse.
- **Aprobar otra vez algo en el Registro borra lo anterior, también su hora.** Lo que hubo antes queda solo en los avisos. Y
  si hay dos aprobaciones de lo mismo listas a la vez, quien las ejecuta elige cuál queda: hay que ejecutar o vetar la
  primera antes de anunciar la segunda.
- **Una cuenta normal que ha delegado en un programa** (EIP-7702, lo hacen algunas carteras) cobra igual, pero sus recargas
  firmadas y sus firmas de silla solo valen si ese programa sabe comprobarlas. Se arregla quitando la delegación.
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

Para saber si las pruebas valen algo, `mutar.py` rompe los contratos a propósito de 722 formas pequeñas y mira si alguna
se queja. La última vez las notaron todas, salvo 12 que ni compilan y 17 que no cambian nada, explicadas una por una en
el propio fichero. Tarda más de una hora en un ordenador, así que se puede repartir. En la primera de seis máquinas:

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
| `Permisos.t.sol` | Cada función, llamada por todo el que no debe. Falla si aparece una función sin clasificar |
| `Liquidador.t.sol`, `Sillas.t.sol` | Firmas, vetos, plazos al segundo, méritos y relevos |
| `Ataques.t.sol` | Trampas de sillas compinchadas y límites conocidos |
| `Simbolico.t.sol` | 20 demostraciones que valen para cualquier dato posible, no solo para los probados (hace falta Halmos) |
| `Vectores.t.sol` | Que los contratos, los programas en Go y otros dos cálculos dan lo mismo |
| `Moneda`, `Caja`, `Boveda`, `Fondo`, `Registro` | Las reglas de cada contrato |

## Tamaños y costes

La red admite 24.576 bytes por contrato y 49.152 para crearlo.

| Contrato | Bytes | | Operación | Gas |
|---|---|---|---|---|
| `Liquidador` | 13.763 (38.972 al crearlo) | | Desplegar los cinco | 8.072.634 |
| `Moneda` | 6.801 | | Publicar con 9 firmas | 294.925 |
| `Fondo` | 6.242 | | Finalizar | 258.848 |
| `Registro` | 4.449 | | Cobrar una cuenta | 100.827 |
| `Caja` | 3.730 | | Cobrar 50 cuentas | 2.888.734 |
| `Boveda` | 2.404 | | Recargar con firma | 108.018 |
