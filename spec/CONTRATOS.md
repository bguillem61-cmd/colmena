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
  function merito(address) external view returns (uint256);  // semanas * 2**128 + ganado
  function epocas(uint32) external view returns (bytes32 raiz, uint256 resto);
  function cobrada(uint32 e, address cuenta) external view returns (bool);
}
interface IBoveda { function anotar() external; function liberable() external view returns (uint256); function liberar() external; function liberado() external view returns (uint256); }
interface ILiquidador {
  struct Informe { uint32 epoca; uint256 u; uint256 uso; bytes32 raiz; bytes32 datos; bool firme; } // datos: huella de las cuentas enteras
  struct Accion { address destino; uint256 valor; bytes datos; bytes32 sal; bool firme; }
  struct Cambio { uint8 silla; uint40 desde; address quien; }
  function publicar(Informe calldata r, bytes[] calldata f) external;   // f.length == 9, vacía si falta
  function vetar(bytes[] calldata f) external;
  function finalizar() external;
  function programar(Accion calldata a, bytes[] calldata f) external returns (bytes32 id);
  function vetarAccion(bytes32 id, bytes[] calldata f) external;
  function nombrar(uint256 i, address actual, address nuevo) external;  // solo FONDO
  function presente() external; function aspirar(uint256 i) external; function ocupar(uint256 i) external;
  function resumenInforme(Informe calldata r) external view returns (bytes32);  // EIP-712("Liquidador","1"); el texto firmado añade uint32 intento = vetos[epoca]
  function resumenVeto() external view returns (bytes32);
  function resumenAccion(Accion calldata a) external view returns (bytes32);
  function asiento(uint256 i) external view returns (address quien, uint40 hasta, uint40 vivo, bool merito);
  function aspirante(uint256 i) external view returns (address quien, uint40 desde); // candidatura viva, o ceros
  function cambios(uint256 desde, uint256 n) external view returns (Cambio[] memory lista, uint256 total); // quién ha tenido cada silla y desde cuándo; solo crece
  function pendiente() external view returns (Informe memory r, bytes32 id, uint40 finVentana); // finVentana 0 = nada
  function ultimaFinalizada() external view returns (bool hay, uint32 epoca);
  function vetos(uint32 e) external view returns (uint32);
  function MONEDA() external view returns (address); // y CAJA, BOVEDA, FONDO, EMPRESA
}
interface IRegistro {                                        // aparte y sustituible: no guarda monedas
  function anunciar(bytes32 clave, string calldata dominio) external;
  function retirar() external;
  function aprobar(bytes32 que, bytes32 sha256_, string calldata uri) external; // solo FONDO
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
  igual, lo mire cuando lo mire. Para una época ya empezada, la respuesta de su final está decidida desde su primer segundo.
- Lo gastado en la época `e`: si `abiertaEn(inicioDeEpoca(e+1))` es falso, la Caja lo destruye entero y nadie lo cobra: las
  cuentas llevan `uso_pagado` 0. Si es cierto, destruye el 30 % y el resto es de quien contestó. No importa cuándo se
  publique ni se finalice.
- Caja: `bote = nuevas + uso − quemaDe(e, uso)`; `comprometido += bote`; quema; exige `saldo >= comprometido`. Hoja:
  `keccak(keccak(abi.encode(uint32 epoca, address cuenta, uint256 nuevas, uint256 uso)))`, una por cuenta y época. `cobrar`
  salta las ya pagadas. Falla el lote entero con una prueba mala, una hoja para la dirección 0, hojas que suman más que el
  bote, o después de FIN; el programa parte el lote para aislar la mala. Sin devoluciones, barridos ni pagos a otra dirección.
- Los contratos no saben qué trabajo pagan: solo ven «cuenta, nuevas, uso» y la huella de las cuentas (`datos`). Un tipo de
  trabajo nuevo no necesita ningún cambio aquí. Quien haga las cuentas suma en una sola hoja todos los trabajos de una cuenta, paga a
  plazos lo que no quepa en una época y junta las cantidades muy pequeñas, porque cada hoja con `nuevas > 0` da una semana de mérito.
  `u` es al menos 1: en una época que solo pague `uso`, los 17 wei nuevos van al Fondo.
- Bóveda: puntos de control; cada moneda creada sale 365 DIA después; `liberar` paga solo a EMPRESA. `anotar` en cada `finalizar`.
  Un envío directo a la Bóveda cuenta desde el siguiente `anotar`. En un ensayo no sale nada: la moneda no lo permite. En
  las demás, el candado nunca retiene la Bóveda: lo primero que llega cumple su plazo en `genesis + 405 DIA` como pronto.
- Fondo: `TimelockController` con 7 DIA, sin administrador, `updateDelay` siempre falla; propone y cancela solo LIQUIDADOR; ejecuta cualquiera.
  Una acción que nadie ejecuta caduca 28 DIA después de poder ejecutarse. Con la moneda cerrada solo puede recargar y destruir:
  un pago anunciado entonces falla, y vale si la moneda se abre antes de que caduque.
- Liquidador: 9 sillas; 6 firmas publican, 3 vetan, 8 publican en `firme` (solo tras un veto). Un informe pendiente a la
  vez; se puede reemplazar si nadie lo finaliza en 30 DIA tras su ventana. Espera: fin de la época + 30 DIA. Ventana 3 DIA.
  `raiz != 0`, `u <= presupuesto(epoca)`, `uso <= CAJA.disponible()`. Un primer intento siempre se puede vetar, aunque lleve 9
  firmas, y mientras nadie lo finalice, también después de su ventana. Una firma no válida hace fallar todo. Firmas comprobadas con `SignatureChecker`. Cada firma válida renueva `vivo`.
- Sillas: fin a los 365 DIA (4 sillas), 548 (3) y 731 (2) desde `genesis`. Callada si `now > vivo + 60 DIA`; caducada si
  `now > hasta`. La sigue usando su dueño hasta que alguien la ocupa. `aspirar(i)`: no sentado; `semanas >= 1` si está callada;
  si solo está caducada, 3/5 de las épocas pagadas hasta ahora, como mucho 26; más `merito` que cualquier otra candidatura viva y, si no está callada, que su dueño. `ocupar(i)`, cualquiera,
  7 DIA después y con la silla aún vacante (una candidatura viva por cuenta; la pedida por silencio muere si su dueño da señales): plazo nuevo de 365 DIA y `merito = true`. `nombrar` no cambia el fin de plazo, no toca
  sillas ganadas por mérito y, entre todas las sillas, como mucho una vez cada 7 DIA. No admite a quien tenga una candidatura viva ni a quien no
  haya dicho que sí: `presente()`, enviado por una cuenta sin silla, guarda su consentimiento durante 60 DIA. Un nombramiento lo
  gasta: para volver a nombrar a la misma cuenta, tiene que consentir otra vez.
- Salida de un bloqueo: si la siguiente época sin pagar empezó hace más de 240 DIA, basta `semanas >= 1` para pedir una silla caducada.
  El mérito se vuelve a comparar con el del dueño al ocupar, no solo al pedir.
- `Registro(fondo)`: aparte y sustituible, sin monedas. `anunciar(bytes32 clave, string dominio)` propia (dominio opcional, nunca una
  dirección de internet), caduca a 90 DIA; `retirar`; `aprobar(bytes32 que, bytes32 sha256, string uri)` solo FONDO; `pagina(desde, n)`.
  `aprobado(que)` guarda además la hora del bloque en que se aprobó. El aviso `Aprobado` no la lleva: es la de su bloque.
  Aprobar otra vez lo mismo borra lo anterior, también su hora. Quien tenga que rehacer una decisión vieja necesita los avisos,
  o un `que` distinto para cada cosa que no deba cambiar. No se anuncia otra aprobación de un `que` mientras haya una sin
  ejecutar: cualquiera ejecuta las que ya se pueden, en el orden que quiera, y vale la última.
