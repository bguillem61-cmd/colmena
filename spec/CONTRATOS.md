# Contratos

Solidity 0.8.39 exacto, evm `cancun`, optimizador sí, `via_ir` no, sin ensamblador propio. OpenZeppelin 5.6.1.
Sin dueño, sin actualización, sin pausa. Una sola unidad de tiempo: `DIA` (segundos).
Un único despliegue crea todo: `new Liquidador(...)` crea Caja, Boveda, Fondo y Moneda en su constructor; quien lo hace
no conserva permisos. Nada de `block.number`, `prevrandao` ni funciones propias de Arbitrum.

**`apertura`** (fecha unix): hasta ese momento la moneda está **cerrada**. Se gana, se cobra, se guarda, se gasta en la
Caja y se destruye, pero no pasa de una persona a otra ni admite permisos (`approve`), y lo gastado se destruye entero.
Se escribe al nacer, como mucho en `genesis + 365 DIA`, y solo puede adelantarse: `abrir()`, que es de la empresa y vale
una vez, la deja en «dentro de 7 DIA». Nadie puede retrasarla, anular el aviso ni volver a cerrar la moneda. Si la empresa
no hace nada, se abre sola en su fecha. Con 0, la moneda nace abierta.

**`FIN`** (fecha unix fija): `0` = moneda normal. Distinto de 0 = moneda de **ensayo**: no se abre nunca (nace con
`apertura` 0, que en un ensayo no cuenta) y nada se mueve ni se crea después de esa fecha.

Cerrada, y en un ensayo, sí valen los envíos firmados hacia la Caja y destruir monedas propias; esto último, incluso
después de FIN.

```solidity
constructor Liquidador(string nombre, string simbolo, address empresa, address[9] asientos, uint256 genesis, uint256 dia, uint256 fin, uint256 aperturaMaxima)
// empresa != 0; dia >= 1; now <= genesis <= now + 60*dia (nunca hacia atrás); fin == 0 || fin > genesis; 9 asientos distintos y no nulos
// aperturaMaxima == 0 || (fin == 0 && genesis < aperturaMaxima <= genesis + 365*dia); es el valor con el que nace MONEDA.apertura()

interface IMoneda {            // ERC20, EIP712(nombre,"1"). Sin Permit.
  function CAP() external view returns (uint256);            // 1_000_000_000e18
  function GENESIS() external view returns (uint256); function DIA() external view returns (uint256); function FIN() external view returns (uint256);
  function apertura() external view returns (uint256);       // desde cuándo se puede enviar entre personas; solo baja; 0 en un ensayo
  function abiertaEn(uint256 t) external view returns (bool); // FIN == 0 && t >= apertura; definitivo para todo t < now + 7*DIA
  function abrir() external;                                 // solo EMPRESA, una vez: apertura = now + 7*DIA. No se puede anular
  function acunado() external view returns (uint256);        // bruto, nunca baja
  function acunadoAntes(uint32 e) external view returns (uint256); // lo creado justo antes de pagar e: con esto se rehace su presupuesto
  function proximaEpoca() external view returns (uint32);
  function inicioDeEpoca(uint256 e) external view returns (uint256); // GENESIS + e*7*DIA
  function presupuesto(uint256 e) external view returns (uint256);   // (CAP - acunado) * (52 + 9*min(e,52)) / 3_120_000, en unidades de 20 wei
  function acunar(uint32 e, uint256 u) external;             // solo LIQUIDADOR: 17u CAJA, 2u BOVEDA, 1u FONDO
  function cargado(address) external view returns (uint256); // total enviado a CAJA por cada cuenta
  function burn(uint256 v) external;
  function transferWithAuthorization(address from, address to, uint256 value, uint256 validAfter, uint256 validBefore, bytes32 nonce, bytes calldata firma) external; // tipo ERC-3009, lo envía cualquiera
  function authorizationState(address, bytes32) external view returns (bool);
}
interface ICaja {
  struct Cobro { uint32 epoca; address cuenta; uint256 nuevas; uint256 uso; bytes32[] prueba; }
  function abrirEpoca(uint32 e, bytes32 raiz, uint256 nuevas, uint256 uso) external; // solo LIQUIDADOR, una vez por época
  function cobrar(Cobro[] calldata c) external;              // cualquiera; paga siempre a la cuenta de la hoja
  function disponible() external view returns (uint256);     // saldo - comprometido
  function comprometido() external view returns (uint256);
  function quemaDe(uint32 e, uint256 uso) external view returns (uint256); // abiertaEn(inicioDeEpoca(e+1)) ? uso*30/100 : uso
  function ganado(address) external view returns (uint256);
  function semanas(address) external view returns (uint32);  // épocas distintas con monedas nuevas cobradas
  function epocas(uint32) external view returns (bytes32 raiz, uint256 resto);
  function cobrada(uint32 e, address cuenta) external view returns (bool);
}
interface IBoveda { function anotar() external; function liberable() external view returns (uint256); function liberar() external; function liberado() external view returns (uint256); }
interface ILiquidador {
  struct Informe { uint32 epoca; uint256 u; uint256 uso; bytes32 raiz; bytes32 datos; bool firme; } // datos: huella de las cuentas enteras
  struct Accion { address destino; uint256 valor; bytes datos; bytes32 sal; bool firme; uint40 caduca; } // caduca: último segundo en que se puede programar
  struct Cambio { uint8 silla; uint40 desde; address quien; }
  struct Relevo { address[9] nuevos; uint40 caduca; } // nuevos: quién ocupa cada silla, 0 en las que no cambian; caduca: último segundo en que se cuentan firmas
  function publicar(Informe calldata r, bytes[] calldata f) external;   // f.length == 9, vacía si falta
  function vetar(bytes[] calldata f) external;
  function finalizar() external;
  function programar(Accion calldata a, bytes[] calldata f) external returns (bytes32 id);
  function vetarAccion(bytes32 id, bytes[] calldata f) external;
  function nombrar(uint256 i, address actual, address nuevo) external;  // solo FONDO
  function presente() external; function aspirar(uint256 i) external; function ocupar(uint256 i) external;
  function relevar(Relevo calldata r, address[] calldata cuentas, bytes[] calldata f) external; // cuentas en orden creciente, cada una con su firma
  function relevos() external view returns (uint32);           // relevos por mayoría que ha habido
  function semanasPedidas() external view returns (uint256);   // épocas cobradas que se piden ahora para una silla caducada y para sumar en un relevo
  function apoyos(bytes32 resumen, address quien) external view returns (uint256 suma, address ultima); // lo que lleva contado quien entrega
  function resumenInforme(Informe calldata r) external view returns (bytes32);  // EIP-712("Liquidador","1"); el texto firmado añade uint32 intento = vetos[epoca]
  function resumenVeto() external view returns (bytes32);
  function resumenAccion(Accion calldata a) external view returns (bytes32);
  function resumenRelevo(Relevo calldata r) external view returns (bytes32);    // el texto firmado añade uint32 numero = relevos()
  function asiento(uint256 i) external view returns (address quien, uint40 hasta, uint40 vivo, bool merito);
  function aspirante(uint256 i) external view returns (address quien, uint40 desde); // candidatura viva, o ceros
  function meritoDe(address cuenta) external view returns (uint256); // min(semanas, tope) * 2**128 + ganado; tope = 3/5 de las épocas pagadas, como mucho 26
  function cambios(uint256 desde, uint256 n) external view returns (Cambio[] memory lista, uint256 total); // quién ha tenido cada silla y desde cuándo; solo crece
  function acciones(uint256 desde, uint256 n) external view returns (Accion[] memory lista, uint256 total); // todo lo programado, entero y en orden; solo crece
  function pendiente() external view returns (Informe memory r, bytes32 id, uint40 finVentana); // finVentana 0 = nada
  function ultimaFinalizada() external view returns (bool hay, uint32 epoca);
  function vetos(uint32 e) external view returns (uint32);
  function MONEDA() external view returns (address); // y CAJA, BOVEDA, FONDO, EMPRESA
}
interface IRegistro {                                        // aparte y sustituible: no guarda monedas
  function anunciar(bytes32 clave, string calldata dominio) external;
  function retirar() external;
  function aprobar(bytes32 que, bytes32 sha256_, string calldata uri) external; // solo FONDO, una vez por cada que
  function aprobado(bytes32 que) external view returns (bytes32 sha256_, uint40 cuando, string memory uri); // cuando 0 = nunca
}
```

Reglas:
- `acunar`: `FIN == 0 || now < FIN`; `e >= proximaEpoca`; época terminada; `0 < u <= presupuesto(e)`; reparto exacto 17/2/1 de `20u` wei.
- `_update` entre dos direcciones no nulas: con `FIN != 0` exige `now < FIN`; si ninguna es CAJA, exige `abiertaEn(now)`.
  Da igual quién envíe, a quién y cuánto: tampoco a uno mismo ni cero monedas. Si el destino es CAJA y el origen no es
  nulo, `cargado[de] += v`. `_approve` exige `abiertaEn(now)`, y falla siempre si el dueño es FONDO: el Fondo solo paga con
  acciones anunciadas, nunca con permisos.
- `abrir`: exige `now + 7 DIA < apertura`. Por eso falla la segunda vez, con la moneda ya abierta, en un ensayo y cuando le
  faltan 7 DIA o menos para abrirse sola: `apertura` es siempre la fecha de verdad y el aviso `AperturaAnunciada`, también.
- `abiertaEn(t)` con `t < now + 7 DIA` no cambia nunca, haga quien haga lo que haga. Con esto cualquiera decide lo pasado
  igual, lo mire cuando lo mire. Para una época, la respuesta de su final queda decidida en cuanto pasa su primer segundo; en
  ese primer segundo la empresa todavía puede cambiarla.
- Lo gastado en la época `e`: si `abiertaEn(inicioDeEpoca(e+1))` es falso, la Caja lo destruye entero y nadie lo cobra: las
  cuentas llevan `uso_pagado` 0. Si es cierto, destruye el 30 % y el resto es de quien contestó. No importa cuándo se
  publique ni se finalice.
- Caja: `bote = nuevas + uso − quemaDe(e, uso)`; `comprometido += bote`; quema; exige `saldo >= comprometido`. Hoja:
  `keccak(keccak(abi.encode(uint32 epoca, address cuenta, uint256 nuevas, uint256 uso)))`, una por cuenta y época. `cobrar`
  salta las ya pagadas. Falla el lote entero con una prueba mala, una hoja para la dirección 0, hojas que suman más que el
  bote, o después de FIN; el programa parte el lote para aislar la mala. Sin devoluciones, barridos ni pagos a otra dirección.
- La Caja solo tiene la raíz: no puede sumar las hojas. Quien firma comprueba antes que `sum(nuevas) == 17u` y que
  `sum(uso) == uso − quemaDe(e, uso)`. Si suman más, las últimas en cobrar no cobran nada, tampoco lo suyo. Si suman menos, lo
  que falta queda en `comprometido` para siempre: ni se cobra ni vuelve a estar disponible.
- En la cadena no está la lista de pagos, solo su raíz: sin una copia de la lista (o de su prueba) una cuenta no puede cobrar.
  Tampoco está lo gastado por cada cuenta, solo lo recargado (`cargado`): el saldo de cada persona sale de los resúmenes.
- Los contratos no saben qué trabajo pagan: solo ven «cuenta, nuevas, uso» y la huella de las cuentas (`datos`). Un tipo de
  trabajo nuevo no necesita ningún cambio aquí. Quien haga las cuentas suma en una sola hoja todos los trabajos de una cuenta, paga a
  plazos lo que no quepa en una época y junta las cantidades muy pequeñas, porque cada hoja con `nuevas > 0` da una semana de mérito.
  `u` es al menos 1: en una época que solo pague `uso`, los 17 wei nuevos van al Fondo.
- Un envío firmado se anula gastando su número: otro envío firmado con el mismo `nonce`, a la Caja y de 0 monedas, que vale
  también con la moneda cerrada. No hay `cancelAuthorization`.
- Bóveda: puntos de control; cada moneda creada sale 365 DIA después; `liberar` paga solo a EMPRESA. `anotar` en cada `finalizar`.
  Un envío directo a la Bóveda cuenta desde el siguiente `anotar`. En un ensayo no sale nada: la moneda no lo permite. En
  las demás, el candado nunca retiene la Bóveda: lo primero que llega cumple su plazo en `genesis + 405 DIA` como pronto.
- Fondo: `TimelockController` con 7 DIA, sin administrador, `updateDelay` siempre falla; propone y cancela solo LIQUIDADOR; ejecuta cualquiera.
  Una acción que nadie ejecuta caduca 28 DIA después de poder ejecutarse. Con la moneda cerrada solo puede recargar y destruir:
  un pago anunciado entonces falla, y vale si la moneda se abre antes de que caduque.
- `programar` falla si `now > caduca`. `caduca` va dentro de lo que se firma, así que nadie puede alargarla. El contrato no
  limita cuánto: los programas no firman ninguna acción a más de 14 DIA. Antes de caducar, unas firmas guardadas se anulan
  gastando su `sal` con otra acción.
- `acciones` permite vigilar sin leer avisos antiguos, que muchos puntos de acceso no dan: se guarda el último `total` visto y se
  pide desde ahí. El identificador se calcula, `FONDO.hashOperation(destino, valor, datos, 0, sal)`, y `FONDO.getTimestamp(id)`
  dice cómo está: 0 vetada, 1 hecha, y si no, desde cuándo se puede ejecutar (caduca 28 DIA después).
- Liquidador: 9 sillas; 6 firmas publican, 3 vetan, 8 publican en `firme` (solo tras un veto). Un informe pendiente a la
  vez; se puede reemplazar si nadie lo finaliza en 30 DIA tras su ventana. Espera: fin de la época + 30 DIA. Ventana 3 DIA.
  `raiz != 0`, `u <= presupuesto(epoca)`, `uso <= CAJA.disponible()`. Un primer intento siempre se puede vetar, aunque lleve 9
  firmas, y mientras nadie lo finalice, también después de su ventana. Una firma no válida hace fallar todo. Firmas comprobadas con `SignatureChecker`. Cada firma válida renueva `vivo`.
- Sillas: fin a los 365 DIA (4 sillas), 548 (3) y 731 (2) desde `genesis`. Callada si `now > vivo + 60 DIA`; caducada si
  `now > hasta`. La sigue usando su dueño hasta que alguien la ocupa.
- Mérito: `meritoDe(cuenta) = min(semanas, tope) * 2**128 + ganado`, con `tope` = 3/5 de las épocas pagadas hasta ahora, como
  mucho 26. Primero, haber trabajado con regularidad; después, cuánto. Cobrar casi nada sin faltar nunca no adelanta a quien
  ha hecho casi todo el trabajo. Un trabajo largo pagado de una vez cuenta como una sola semana, y lo cobrado de `uso` no cuenta.
- `aspirar(i)`: no sentado y sin otra candidatura viva; `semanas >= 1` si está callada; si solo está caducada, `semanas >= tope`
  y más mérito que su dueño; siempre, más mérito que cualquier otra candidatura viva a esa silla. `ocupar(i)`, cualquiera, entre
  7 y 14 DIA después y con la silla aún vacante: plazo nuevo de 365 DIA y `merito = true`. La pedida por silencio deja de valer
  si su dueño da señales; la pedida por plazo, mientras el dueño tenga tanto mérito como quien la pide: se vuelve a comparar al
  ocupar, no solo al pedir. Una candidatura que no vale cuando el dueño da señales (`presente` o una firma suya entregada) se
  borra, y ninguna vale pasados 14 DIA: para volver a intentarlo hay que pedirla otra vez, con otro aviso de 7 DIA. Hacen falta
  las dos cosas: la señal cierra el hueco dentro de los 14 DIA; el plazo, cuando nadie entrega ninguna señal del dueño.
- `nombrar` no cambia el fin de plazo, no toca sillas ganadas por mérito y, entre todas las sillas, como mucho una vez cada 7
  DIA. No admite a quien tenga una candidatura viva ni a quien no haya dicho que sí: `presente()`, enviado por una cuenta sin
  silla, guarda su consentimiento durante 60 DIA. Un nombramiento lo gasta: para volver a nombrar a la misma cuenta, tiene que
  consentir otra vez. El consentimiento no deja aviso ni se lee en ninguna función: antes de anunciar se comprueba simulando
  `nombrar` como si lo llamara el Fondo (`eth_call` con `from` = FONDO).
- Salida de un bloqueo: si la siguiente época sin pagar empezó hace más de 240 DIA (207 DIA después del último pago, en el mejor
  caso), basta `semanas >= 1` para sumar en `relevar` y, con más mérito que su dueño, para pedir una silla caducada; el mérito sigue decidiendo entre quienes la
  piden. Una red que vuelve tras un parón cuenta como parada hasta que se pone al día. Por eso los puestos publican todas las semanas,
  aunque no haya trabajo: con `u = 1` basta. Salvo mientras otras sillas no dejen pagar una que sí lo tiene: cada vacía cuenta como
  pagada, y taparía esta salida y la de `relevar` a quien lleve menos de 26 semanas (PROTOCOLO, sección 5). Y las cuentas de confianza
  piden solas las sillas que caducan.
- Un veto se manda el primer día, no el último: si una de sus firmas es de una silla que acaba de cambiar de dueño falla entero,
  y hay que repetirlo con la firma nueva.
- Se pueden perder hasta tres llaves de silla: las otras seis nombran sustitutos. Con `k` perdidas hacen falta `k − 3` cuentas que
  ya hayan cobrado alguna época; antes del primer cobro, perder cuatro no tiene salida.
- EMPRESA no cambia nunca: tiene que ser una cartera de contrato. `red desplegar --perfil definitivo` se niega si en su dirección no
  hay código, o si es una cuenta normal con código prestado (empieza por `0xef0100`, EIP-7702).
- `relevar` (relevo por mayoría): desde `GENESIS + 548 DIA`, si firman cuentas que suman más de la mitad de todo lo ganado
  trabajando, se sientan en ese momento las cuentas de `nuevos`, con plazo de 365 DIA y `merito = true`, como en `ocupar`. No hay
  aviso ni veto. Se mide con `40 · sum(CAJA.ganado(cuenta)) > 17 · MONEDA.acunado()`: 17/20 de lo creado es para quien trabaja,
  esté cobrado o no, y la mitad justa no basta. Lo que una cuenta tenga sin cobrar no suma hasta que se cobra.
  - Solo suman las cuentas con `CAJA.semanas(cuenta) >= semanasPedidas()`, la misma función que usa `aspirar` para una silla caducada:
    3/5 de las épocas pagadas hasta ahora, como mucho 26, y 1 si la siguiente sin pagar empezó hace más de 240 DIA. Sin esa excepción,
    tres sillas podrían bloquear para siempre una red en la que la mitad de lo ganado es de gente nueva: parada, nadie cobra las semanas
    que le faltan. Lo ganado por quien no llega cuenta en el total. Su firma tiene que ser buena, pero no estropea la entrega: suma 0.
    Se mira en el momento de entregar.
  - `now <= caduca <= now + 60 DIA` en cada entrega. Una firma mala, repetida o desordenada hace fallar la entrega entera.
  - Las firmas se pueden entregar en varias transacciones de la misma cuenta, que lleva su propia suma. Si la suma fuera común, a
    cualquiera le bastaría con entregar primero la firma de una cuenta con una dirección muy alta para que no cupiera ninguna más.
    Caben unas 490 por transacción: Arbitrum One no admite más de 95.000 bytes; por gas (32 millones) cabrían unas 2.000.
  - `numero` va firmado: al cumplirse un relevo dejan de valer las firmas de todos los demás, y ninguno se repite. Un relevo sin
    ninguna silla sirve solo para eso.
  - Tras el relevo las nueve sillas tienen que ser distintas; si no, falla. Por eso se proponen siempre las nueve: si se deja alguna
    como está, una persona propuesta puede sentarse antes en ella y estropearlo. No comprueba que las propuestas hayan aceptado.
  - Lo que dejaron a medias las sillas de antes sigue ahí: el informe pendiente y las acciones anunciadas los pueden vetar las nuevas,
    salvo lo confirmado en firme (ocho firmas), que no lo para nadie. Las firmas de las de antes ya no valen. Un nombramiento
    anunciado no puede deshacer una silla relevada. Una candidatura a una silla que cambia se borra.
- Límites del relevo:
  - Tres cuentas que hayan ganado cada una algo más que cualquier otra (un 7 % del trabajo con 40 personas iguales, un 3 % con 100)
    bloquean la red para siempre si nadie usa el relevo. No hay prisa: parada, nadie gana nada y la mayoría no cambia. Si empiezan el
    DIA 372 hay que esperar al 548, o al 576 si más de la mitad es de gente con pocas semanas; luego se paga todo lo que quedó atrás, una
    época cada 3 DIA. Cada época vacía que se pague durante el bloqueo aleja 7 DIA la segunda fecha.
  - Tres llaves de silla robadas que paren la red 240 DIA, más una cuenta que justo antes haya ganado más de la mitad con un mes de mucha
    potencia (en la época 40, 6 veces la de todos los demás; en la 10, 2 veces), se llevan las nueve el DIA 548. Por separado no. Hace
    falta que ninguna de las tres caduque el 365: por eso, de las cinco que caducan más tarde, una como mucho en cada ordenador.
  - Siete así (15 % y 7 %) tienen siete sillas en el DIA 555 y se pagan a sí mismas hasta 1/300 de lo que falta por semana, unos 2,8
    millones para quien trabaja. En cuanto eso pasa de todo lo ganado antes, la mayoría es suya: les basta una semana falsa si la red
    había creado un 1 % de lo que podía, 3 con el 5 %, 6 con el 10 % y 61 con el 100 %. Hay que cumplir el relevo dentro de los 3 DIA
    de ventana de la primera; las sillas nuevas la vetan.
  - Con la moneda abierta, unas cuentas falsas pueden apuntar además en `nuevas` lo que correspondía a `uso` (el 70 %), así que la suma
    de `ganado` puede pasar de 17/20 de lo creado y puede haber dos mayorías a la vez. Cerrada no: el bote son justo `17u`.
  - Quien tenga más de la mitad ocupa las nueve sillas desde el DIA 548. Las cuentas de `cuentas_empresa` no suman: por trabajar tienen
    0 puntos. Es una regla de las cuentas (PROTOCOLO.md), no del contrato.
  - En una red con sitio de sobra, para pasar de la mitad justo el DIA 548 bastan 1,9 veces la potencia de todos los demás juntos durante
    26 semanas. O 12,3 veces durante 4, si antes se ha cobrado una miseria en otras 22: el contrato cuenta las semanas, no cuánto se
    trabajó en ellas. Si la red crea siempre todo lo que puede, en 26 semanas hace falta 150 veces, y en menos es imposible.
  - Cuenta lo ganado desde el principio, también lo de quien ya se fue o no llega a las semanas. Si más de la mitad es de gente así, no
    hay relevo: mientras siga pagando, le pasa a una red con sitio de sobra que dobla su tamaño cada 11 semanas o menos.
  - Las nueve sillas de un relevo caducan el mismo día. Las cuentas echadas conservan su mérito y pueden pedirlas todas entonces: hay que
    repetir el relevo antes de los 365 DIA.
  - Son sillas ganadas por mérito: `nombrar` no las toca. Si se pierde la llave de una, se cambia con otro relevo o cuando calle 60 DIA.
  - Las firmas se pueden comprar: firmar no le quita nada a quien firma.
- `Registro(fondo)`: aparte y sustituible, sin monedas. `anunciar(bytes32 clave, string dominio)` propia (dominio opcional, nunca una
  dirección de internet), caduca a 90 DIA; `retirar`; `aprobar(bytes32 que, bytes32 sha256, string uri)` solo FONDO; `pagina(desde, n)`.
  `aprobado(que)` guarda además la hora del bloque en que se aprobó. El aviso `Aprobado` no la lleva: es la de su bloque.
  Cada `que` se aprueba una sola vez y no cambia nunca. Cada versión usa el suyo: `que = keccak256("nombre/numero")`, con el
  número en cifras y desde 1 (`reparto/1`, `reparto/2`...). Vale la última a la que se llega contando desde 1 sin saltos, nunca
  la de hora más reciente: una vieja aún se puede ejecutar después. Las anteriores siguen ahí con su hora, para rehacer las
  cuentas de entonces. Si hay dos aprobaciones de la misma versión anunciadas a la vez, vale la primera que se ejecute y la otra
  falla: hay que vetar a tiempo la que no se quiera.
- Sin aviso en la cadena: un informe que sustituye a otro olvidado (30 DIA tras su ventana) no dice nada del viejo, y la fecha
  de apertura con la que nace la moneda se lee en `apertura()`, no en un aviso.
