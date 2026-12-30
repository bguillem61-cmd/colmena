// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {EIP712} from "@openzeppelin/contracts/utils/cryptography/EIP712.sol";
import {SignatureChecker} from "@openzeppelin/contracts/utils/cryptography/SignatureChecker.sol";
import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {Boveda} from "./Boveda.sol";
import {Caja} from "./Caja.sol";
import {Fondo} from "./Fondo.sol";
import {IConMoneda, Moneda} from "./Moneda.sol";

/// @title Liquidador
/// @notice Nueve sillas publican las cuentas de cada época y proponen lo que hace el Fondo. Hacen falta 6 firmas para
/// publicar, 3 para vetar y 8 para confirmar algo ya vetado. Este contrato crea todos los demás al nacer y nadie, ni
/// quien lo despliega, conserva ningún permiso.
contract Liquidador is EIP712, IConMoneda {
    /// `raiz` dice cuánto cobra cada cuenta y `datos` es la huella de las cuentas enteras, que explican por qué trabajo.
    /// Los contratos no saben qué trabajo es ni les importa: puede ser uno que hoy no existe.
    struct Informe {
        uint32 epoca;
        uint256 u;
        uint256 uso;
        bytes32 raiz;
        bytes32 datos;
        bool firme;
    }

    /// `caduca`: último segundo en que se puede anunciar. Va firmado: unas firmas guardadas no valen para siempre.
    struct Accion {
        address destino;
        uint256 valor;
        bytes datos;
        bytes32 sal;
        bool firme;
        uint40 caduca;
    }

    struct Asiento {
        address quien;
        uint40 hasta;
        uint40 vivo;
        bool merito;
    }

    /// `porPlazo`: al pedirla cumplía lo que hace falta para una silla caducada. Si no, solo vale mientras siga callada.
    struct Aspirante {
        address quien;
        uint40 desde;
        bool porPlazo;
    }

    /// Desde qué momento ocupa `quien` la silla. La tiene hasta el siguiente cambio de esa misma silla.
    struct Cambio {
        uint8 silla;
        uint40 desde;
        address quien;
    }

    struct Programada {
        bytes32 contenido;
        bool firme;
    }

    /// Quién ocupa cada silla si lo firma la mayoría del trabajo; 0 en las que no cambian. `caduca`: último segundo en que
    /// valen las firmas.
    struct Relevo {
        address[9] nuevos;
        uint40 caduca;
    }

    /// Lo que suma quien entrega las firmas de un relevo y la última cuenta que ha contado.
    struct Apoyo {
        uint256 suma;
        address ultima;
    }

    uint256 private constant SILLAS = 9;
    uint256 private constant PARA_PUBLICAR = 6;
    uint256 private constant PARA_VETAR = 3;
    uint256 private constant PARA_CONFIRMAR = 8;

    bytes32 private constant TIPO_INFORME =
        keccak256("Informe(uint32 epoca,uint256 u,uint256 uso,bytes32 raiz,bytes32 datos,bool firme,uint32 intento)");
    bytes32 private constant TIPO_ACCION =
        keccak256("Accion(address destino,uint256 valor,bytes datos,bytes32 sal,bool firme,uint40 caduca)");
    bytes32 private constant TIPO_VETO = keccak256("Veto(bytes32 id)");
    bytes32 private constant TIPO_RELEVO = keccak256("Relevo(address[9] nuevos,uint40 caduca,uint32 numero)");

    Moneda public immutable MONEDA;
    Caja public immutable CAJA;
    Boveda public immutable BOVEDA;
    Fondo public immutable FONDO;
    address public immutable EMPRESA;
    uint256 private immutable DIA;

    /// Veces que se ha vetado cada época. Va dentro de lo que se firma: tras un veto, las firmas viejas no valen.
    mapping(uint32 epoca => uint32) public vetos;

    Informe private _informe;
    bytes32 private _idInforme;
    uint40 private _finVentana; // 0 = no hay informe pendiente
    uint40 private _proximoNombramiento;
    uint32 private _pagadas; // épocas finalizadas; nunca baja
    /// Relevos por mayoría que ha habido. Va dentro de lo que se firma: tras uno, las firmas de antes no valen.
    uint32 public relevos;

    Asiento[SILLAS] private _asientos;
    Cambio[] private _cambios; // solo crece
    Aspirante[SILLAS] private _aspirantes;
    /// Hasta cuándo acepta cada cuenta que la nombren. Cada nombramiento gasta el permiso.
    mapping(address cuenta => uint40) private _aceptaHasta;

    Accion[] private _acciones; // todas las anunciadas; solo crece
    mapping(bytes32 sal => bool) private _salUsada;
    mapping(bytes32 id => Programada) private _programadas;
    mapping(bytes32 contenido => bool) private _contenidoVetado;

    /// Firmas contadas de cada relevo. Quien las entrega lleva su propia cuenta: así nadie puede estropear la de otro.
    mapping(bytes32 resumen => mapping(address quienEntrega => Apoyo)) public apoyos;

    event Publicado(bytes32 indexed id, uint32 indexed epoca, Informe informe, uint40 finVentana);
    event Vetado(bytes32 indexed id, uint32 indexed epoca);
    event Finalizado(bytes32 indexed id, uint32 indexed epoca);
    event AccionProgramada(bytes32 indexed id, Accion accion);
    event AccionVetada(bytes32 indexed id);
    event NuevoAspirante(uint256 indexed silla, address indexed quien);
    event AsientoCambiado(
        uint256 indexed silla, address indexed antes, address indexed ahora, uint40 hasta, bool merito
    );

    error NoAutorizado();
    error EmpresaInvalida();
    error DiaInvalido();
    error GenesisInvalido();
    error FinInvalido();
    error AperturaInvalida();
    error AsientoInvalido();
    error SillaInexistente();
    error HayPendiente();
    error NadaPendiente();
    error VentanaAbierta();
    error EpocaInvalida();
    error EpocaSinMadurar();
    error RaizVacia();
    error CantidadInvalida();
    error UsoExcesivo();
    error SinVetoPrevio();
    error NoSePuedeVetar();
    error SonNueveFirmas();
    error FirmaInvalida(uint256 silla);
    error FaltanFirmas(uint256 hay, uint256 hacenFalta);
    error FirmasCaducadas();
    error SalUsada();
    error AccionDesconocida();
    error SillaOcupada();
    error SillaPorMerito();
    error OtroTitular();
    error SinConsentimiento();
    error DemasiadoPronto();
    error YaSentado();
    error YaAspira();
    error MeritoInsuficiente();
    error SinAspirante();
    error PlazoExcesivo();
    error CuentasDesordenadas();

    constructor(
        string memory nombre,
        string memory simbolo,
        address empresa,
        address[9] memory asientos,
        uint256 genesis,
        uint256 dia,
        uint256 fin,
        uint256 aperturaMaxima
    ) EIP712("Liquidador", "1") {
        if (empresa == address(0)) revert EmpresaInvalida();
        if (dia == 0) revert DiaInvalido();
        if (genesis < block.timestamp || genesis > block.timestamp + 60 * dia) revert GenesisInvalido();
        if (fin != 0 && fin <= genesis) revert FinInvalido();
        if (aperturaMaxima != 0 && (fin != 0 || aperturaMaxima <= genesis || aperturaMaxima > genesis + 365 * dia)) {
            revert AperturaInvalida();
        }
        for (uint256 i; i < SILLAS; ++i) {
            address quien = asientos[i];
            if (quien == address(0) || _sentado(quien)) revert AsientoInvalido();
            uint256 plazo = i < 4 ? 365 : i < 7 ? 548 : 731;
            _sentar(i, quien, SafeCast.toUint40(genesis + plazo * dia), false);
        }
        EMPRESA = empresa;
        DIA = dia;
        CAJA = new Caja(address(this));
        BOVEDA = new Boveda(address(this), empresa, 365 * dia);
        FONDO = new Fondo(address(this), 7 * dia);
        MONEDA = new Moneda(
            nombre,
            simbolo,
            address(this),
            address(CAJA),
            address(BOVEDA),
            address(FONDO),
            genesis,
            dia,
            fin,
            aperturaMaxima
        );
    }

    // ---------------------------------------------------------------- informes

    /// @notice Publica las cuentas de una época. Lo puede enviar cualquiera que tenga las firmas.
    /// @param f nueve firmas, una por silla y en su orden; vacía si falta.
    function publicar(Informe calldata r, bytes[] calldata f) external {
        uint256 fin = _finVentana;
        if (fin != 0 && block.timestamp <= fin + 30 * DIA) revert HayPendiente();
        if (r.epoca < MONEDA.proximaEpoca()) revert EpocaInvalida();
        if (block.timestamp < MONEDA.inicioDeEpoca(uint256(r.epoca) + 1) + 30 * DIA) revert EpocaSinMadurar();
        if (r.raiz == 0) revert RaizVacia();
        if (r.u == 0 || r.u > MONEDA.presupuesto(r.epoca)) revert CantidadInvalida();
        if (r.uso > CAJA.disponible()) revert UsoExcesivo();
        if (r.firme && vetos[r.epoca] == 0) revert SinVetoPrevio();
        bytes32 id = resumenInforme(r);
        _contar(id, f, r.firme ? PARA_CONFIRMAR : PARA_PUBLICAR);
        _informe = r;
        _idInforme = id;
        _finVentana = uint40(block.timestamp + 3 * DIA);
        emit Publicado(id, r.epoca, r, _finVentana);
    }

    /// @notice Anula el informe pendiente. Un informe firme, que solo existe tras un veto, ya no se puede vetar.
    function vetar(bytes[] calldata f) external {
        bytes32 resumen = resumenVeto();
        if (_informe.firme) revert NoSePuedeVetar();
        _contar(resumen, f, PARA_VETAR);
        uint32 epoca = _informe.epoca;
        ++vetos[epoca];
        emit Vetado(_idInforme, epoca);
        _borrarInforme();
    }

    /// @notice Pasada la ventana de veto, crea las monedas de la época y abre su bote. Lo puede enviar cualquiera.
    function finalizar() external {
        if (_finVentana == 0) revert NadaPendiente();
        if (block.timestamp < _finVentana) revert VentanaAbierta();
        Informe memory r = _informe;
        emit Finalizado(_idInforme, r.epoca);
        _borrarInforme();
        ++_pagadas;
        MONEDA.acunar(r.epoca, r.u);
        BOVEDA.anotar();
        CAJA.abrirEpoca(r.epoca, r.raiz, 17 * r.u, r.uso);
    }

    function _borrarInforme() private {
        delete _informe;
        delete _idInforme;
        delete _finVentana;
    }

    // ---------------------------------------------------------------- acciones del Fondo

    /// @notice Anuncia algo que hará el Fondo dentro de 7 DIA. Cada `sal` sirve una sola vez.
    function programar(Accion calldata a, bytes[] calldata f) external returns (bytes32 id) {
        if (block.timestamp > a.caduca) revert FirmasCaducadas();
        if (_salUsada[a.sal]) revert SalUsada();
        bytes32 contenido = keccak256(abi.encode(a.destino, a.valor, keccak256(a.datos)));
        if (a.firme) {
            // Cada confirmación gasta un veto del mismo contenido: la siguiente vez vuelve a poderse vetar.
            if (!_contenidoVetado[contenido]) revert SinVetoPrevio();
            _contenidoVetado[contenido] = false;
        }
        _contar(resumenAccion(a), f, a.firme ? PARA_CONFIRMAR : PARA_PUBLICAR);
        _salUsada[a.sal] = true;
        id = FONDO.hashOperation(a.destino, a.valor, a.datos, 0, a.sal);
        _programadas[id] = Programada(contenido, a.firme);
        _acciones.push(a);
        emit AccionProgramada(id, a);
        FONDO.schedule(a.destino, a.valor, a.datos, 0, a.sal, 7 * DIA);
    }

    /// @notice Anula una acción que todavía no se ha ejecutado.
    function vetarAccion(bytes32 id, bytes[] calldata f) external {
        Programada memory p = _programadas[id];
        if (p.contenido == 0) revert AccionDesconocida();
        if (p.firme) revert NoSePuedeVetar();
        _contar(_resumenVeto(id), f, PARA_VETAR);
        _contenidoVetado[p.contenido] = true;
        emit AccionVetada(id);
        FONDO.cancel(id);
    }

    // ---------------------------------------------------------------- sillas

    /// @notice Cambia al titular de una silla que no se ganó por mérito. No alarga su plazo. El nuevo tiene que haber
    /// llamado antes a `presente`: así nadie acaba sentado sin querer, ni se nombra una cuenta que no usa nadie.
    /// @param actual titular que se espera encontrar; si ya es otro, falla.
    function nombrar(uint256 i, address actual, address nuevo) external {
        if (msg.sender != address(FONDO)) revert NoAutorizado();
        Asiento memory s = _silla(i);
        if (s.quien != actual) revert OtroTitular();
        if (s.merito) revert SillaPorMerito();
        if (nuevo == address(0) || _sentado(nuevo)) revert AsientoInvalido();
        if (block.timestamp > _aceptaHasta[nuevo]) revert SinConsentimiento();
        delete _aceptaHasta[nuevo];
        _sinCandidatura(nuevo); // sentar aquí a quien espera otra silla sería una forma de quitarlo de en medio
        if (block.timestamp < _proximoNombramiento) revert DemasiadoPronto();
        _proximoNombramiento = uint40(block.timestamp + 7 * DIA);
        _sentar(i, nuevo, s.hasta, false);
        emit AsientoCambiado(i, actual, nuevo, s.hasta, false);
    }

    /// @notice Señal de vida de quien ocupa una silla y no ha firmado nada en mucho tiempo. Quien no tiene silla dice
    /// con esto que acepta que lo nombren una vez durante los próximos 60 DIA.
    function presente() external {
        for (uint256 i; i < SILLAS; ++i) {
            if (_asientos[i].quien == msg.sender) {
                _senal(i);
                return;
            }
        }
        _aceptaHasta[msg.sender] = uint40(block.timestamp + 60 * DIA);
    }

    /// @notice Pide una silla callada (60 DIA sin señales) o caducada, sin permiso de nadie. Quien la tiene la sigue
    /// usando hasta que otra persona la ocupa. Cada cuenta puede pedir una sola silla a la vez. Para una callada basta
    /// con haber cobrado una época. Para una caducada hay que tener más mérito que su dueño y haber cobrado 3 de cada 5
    /// épocas pagadas, como mucho 26, o una sola si la siguiente sin pagar empezó hace más de 240 DIA: así se puede
    /// sustituir a quien lo veta todo, o casi todo.
    function aspirar(uint256 i) external {
        Asiento memory s = _silla(i);
        bool callada = block.timestamp > s.vivo + 60 * DIA;
        bool caducada = block.timestamp > s.hasta;
        if (!callada && !caducada) revert SillaOcupada();
        if (_sentado(msg.sender)) revert YaSentado();
        _sinCandidatura(msg.sender);
        uint256 semanas = CAJA.semanas(msg.sender);
        uint256 suyo = meritoDe(msg.sender);
        bool porPlazo = caducada && semanas >= semanasPedidas() && suyo > meritoDe(s.quien);
        if (!porPlazo && !(callada && semanas != 0)) revert MeritoInsuficiente();
        if (_viva(i) && suyo <= meritoDe(_aspirantes[i].quien)) revert MeritoInsuficiente();
        _aspirantes[i] = Aspirante(msg.sender, uint40(block.timestamp), porPlazo);
        emit NuevoAspirante(i, msg.sender);
    }

    /// @notice Sienta a quien pidió la silla hace entre 7 y 14 DIA. Lo puede enviar cualquiera.
    function ocupar(uint256 i) external {
        Asiento memory s = _silla(i);
        Aspirante memory c = _aspirantes[i];
        if (!_viva(i)) revert SinAspirante();
        if (block.timestamp < c.desde + 7 * DIA) revert DemasiadoPronto();
        uint40 hasta = uint40(block.timestamp + 365 * DIA);
        _sentar(i, c.quien, hasta, true);
        delete _aspirantes[i];
        emit AsientoCambiado(i, s.quien, c.quien, hasta, true);
    }

    /// @notice Cambia de manos las sillas que diga la mayoría del trabajo: en cuanto firman cuentas que suman más de la mitad
    /// de todo lo ganado trabajando desde el principio. Solo suma quien ha cobrado las épocas que se piden para una silla
    /// caducada: mucha potencia durante unos días no basta. Sirve desde los 548 DIA, y nadie lo puede vetar. Lo puede entregar
    /// cualquiera, en una o en varias veces; quien firma no envía nada.
    /// @param cuentas quienes firman, de menor a mayor: así ninguna cuenta dos veces.
    /// @param f la firma de cada una.
    function relevar(Relevo calldata r, address[] calldata cuentas, bytes[] calldata f) external {
        if (block.timestamp < MONEDA.GENESIS() + 548 * DIA) revert DemasiadoPronto();
        if (block.timestamp > r.caduca) revert FirmasCaducadas();
        if (r.caduca > block.timestamp + 60 * DIA) revert PlazoExcesivo();
        bytes32 resumen = resumenRelevo(r);
        Apoyo memory a = apoyos[resumen][msg.sender];
        uint256 pedidas = semanasPedidas();
        for (uint256 i; i < cuentas.length; ++i) {
            if (cuentas[i] <= a.ultima) revert CuentasDesordenadas();
            a.ultima = cuentas[i];
            if (!SignatureChecker.isValidSignatureNowCalldata(a.ultima, resumen, f[i])) revert FirmaInvalida(i);
            // Quien no llega a las épocas no suma, pero tampoco estropea la entrega.
            if (CAJA.semanas(a.ultima) >= pedidas) a.suma += CAJA.ganado(a.ultima);
        }
        apoyos[resumen][msg.sender] = a;
        // Para quien trabaja se crean 17 de cada 20 monedas, las haya cobrado o no: la mitad son 17 de cada 40.
        if (a.suma * 40 <= MONEDA.acunado() * 17) return;
        ++relevos;
        uint40 hasta = uint40(block.timestamp + 365 * DIA);
        for (uint256 i; i < SILLAS; ++i) {
            address nuevo = r.nuevos[i];
            if (nuevo == address(0)) continue;
            emit AsientoCambiado(i, _asientos[i].quien, nuevo, hasta, true);
            _sentar(i, nuevo, hasta, true);
            delete _aspirantes[i];
        }
        for (uint256 i; i < SILLAS; ++i) {
            for (uint256 j; j < i; ++j) {
                if (_asientos[i].quien == _asientos[j].quien) revert AsientoInvalido();
            }
        }
    }

    /// @dev Una candidatura vale 14 DIA como mucho, y mientras la silla siga callada desde antes de pedirla. Si su dueño da
    /// señales, solo vale la que cumplía lo de una caducada, y mientras tenga más mérito que él: así el dueño puede cobrar
    /// lo que tenga pendiente y conservarla. Los 14 DIA impiden que una que dejó de valer despierte mucho después, sin
    /// aviso, cuando nadie ha entregado ninguna señal del dueño entre medias.
    function _viva(uint256 i) private view returns (bool) {
        Aspirante memory c = _aspirantes[i];
        if (c.quien == address(0) || block.timestamp > c.desde + 14 * DIA || _sentado(c.quien)) return false;
        Asiento memory s = _asientos[i];
        if (c.desde > s.vivo + 60 * DIA) return true;
        return c.porPlazo && c.desde > s.hasta && meritoDe(c.quien) > meritoDe(s.quien);
    }

    /// @dev El titular da señales. Si con eso la candidatura a su silla ya no vale, se borra: hay que pedirla otra vez.
    function _senal(uint256 i) private {
        _asientos[i].vivo = uint40(block.timestamp);
        if (!_viva(i)) delete _aspirantes[i];
    }

    /// @notice Las épocas que hay que haber cobrado para pedir una silla caducada y para sumar en un relevo: 3 de cada 5
    /// pagadas, como mucho 26. Si la siguiente sin pagar empezó hace más de 240 DIA, basta una: con la red parada nadie puede
    /// cobrar las que le falten.
    function semanasPedidas() public view returns (uint256) {
        bool parada = block.timestamp > MONEDA.inicioDeEpoca(MONEDA.proximaEpoca()) + 240 * DIA;
        return parada ? 1 : _tresDeCinco();
    }

    /// @dev 3 de cada 5 épocas pagadas, como mucho 26.
    function _tresDeCinco() private view returns (uint256) {
        return _pagadas < 44 ? uint256(_pagadas) * 3 / 5 : 26;
    }

    /// @notice Ordena a quien quiere una silla: primero las épocas cobradas, sin contar más de 3 de cada 5 pagadas (como
    /// mucho 26), y después lo ganado. Así, cobrar casi nada sin fallar ninguna no vale más que haber trabajado.
    function meritoDe(address cuenta) public view returns (uint256) {
        uint256 semanas = CAJA.semanas(cuenta);
        uint256 tope = _tresDeCinco();
        return (semanas < tope ? semanas : tope) * 2 ** 128 + CAJA.ganado(cuenta);
    }

    /// @dev Cada cuenta figura como mucho en una candidatura. Si la suya vale, no puede empezar otra cosa; si ya no
    /// vale, se borra, para que no reviva más tarde con su fecha vieja y sin aviso.
    function _sinCandidatura(address quien) private {
        for (uint256 i; i < SILLAS; ++i) {
            if (_aspirantes[i].quien != quien) continue;
            if (_viva(i)) revert YaAspira();
            delete _aspirantes[i];
        }
    }

    /// @dev Único sitio donde cambia el titular de una silla: así la lista de cambios nunca se queda atrás.
    function _sentar(uint256 i, address quien, uint40 hasta, bool merito) private {
        uint40 ahora = uint40(block.timestamp);
        _asientos[i] = Asiento(quien, hasta, ahora, merito);
        _cambios.push(Cambio(uint8(i), ahora, quien));
    }

    function _sentado(address quien) private view returns (bool) {
        for (uint256 i; i < SILLAS; ++i) {
            if (_asientos[i].quien == quien) return true;
        }
        return false;
    }

    function _silla(uint256 i) private view returns (Asiento memory) {
        if (i >= SILLAS) revert SillaInexistente();
        return _asientos[i];
    }

    // ---------------------------------------------------------------- firmas

    /// @dev Cuenta las firmas de las sillas y apunta que siguen vivas. Una sola firma mala lo anula todo.
    function _contar(bytes32 resumen, bytes[] calldata f, uint256 minimo) private {
        if (f.length != SILLAS) revert SonNueveFirmas();
        uint256 hay;
        for (uint256 i; i < SILLAS; ++i) {
            if (f[i].length == 0) continue;
            if (!SignatureChecker.isValidSignatureNowCalldata(_asientos[i].quien, resumen, f[i])) {
                revert FirmaInvalida(i);
            }
            _senal(i);
            ++hay;
        }
        if (hay < minimo) revert FaltanFirmas(hay, minimo);
    }

    /// @notice Lo que firman las sillas para publicar `r` ahora mismo. Cambia si vetan esa época.
    function resumenInforme(Informe calldata r) public view returns (bytes32) {
        return _hashTypedDataV4(
            keccak256(abi.encode(TIPO_INFORME, r.epoca, r.u, r.uso, r.raiz, r.datos, r.firme, vetos[r.epoca]))
        );
    }

    /// @notice Lo que firman las sillas para vetar el informe pendiente.
    function resumenVeto() public view returns (bytes32) {
        if (_finVentana == 0) revert NadaPendiente();
        return _resumenVeto(_idInforme);
    }

    /// @notice Lo que firman las sillas para programar `a`.
    function resumenAccion(Accion calldata a) public view returns (bytes32) {
        return _hashTypedDataV4(
            keccak256(abi.encode(TIPO_ACCION, a.destino, a.valor, keccak256(a.datos), a.sal, a.firme, a.caduca))
        );
    }

    /// @notice Lo que firman las cuentas para apoyar `r` ahora mismo. Cambia con cada relevo por mayoría.
    function resumenRelevo(Relevo calldata r) public view returns (bytes32) {
        return _hashTypedDataV4(keccak256(abi.encode(TIPO_RELEVO, keccak256(abi.encode(r.nuevos)), r.caduca, relevos)));
    }

    function _resumenVeto(bytes32 id) private view returns (bytes32) {
        return _hashTypedDataV4(keccak256(abi.encode(TIPO_VETO, id)));
    }

    // ---------------------------------------------------------------- lectura

    function asiento(uint256 i) external view returns (address quien, uint40 hasta, uint40 vivo, bool merito) {
        Asiento memory s = _silla(i);
        return (s.quien, s.hasta, s.vivo, s.merito);
    }

    /// @notice Todos los titulares que ha tenido cada silla, en orden, desde las nueve primeras.
    /// @return lista los cambios entre las posiciones `desde` y `desde + n`, sin incluir la última.
    /// @return total cambios que hay; se ha terminado cuando `desde + n >= total`.
    function cambios(uint256 desde, uint256 n) external view returns (Cambio[] memory lista, uint256 total) {
        total = _cambios.length;
        uint256 quedan = desde < total ? total - desde : 0;
        lista = new Cambio[](n < quedan ? n : quedan);
        for (uint256 i; i < lista.length; ++i) {
            lista[i] = _cambios[desde + i];
        }
    }

    /// @notice Todas las acciones del Fondo que se han anunciado, en orden, tal como se firmaron. El Fondo dice cómo está
    /// cada una: su identificador es `FONDO.hashOperation(destino, valor, datos, 0, sal)`.
    /// @return lista las que hay entre las posiciones `desde` y `desde + n`, sin incluir la última.
    /// @return total acciones que hay; se ha terminado cuando `desde + n >= total`.
    function acciones(uint256 desde, uint256 n) external view returns (Accion[] memory lista, uint256 total) {
        total = _acciones.length;
        uint256 quedan = desde < total ? total - desde : 0;
        lista = new Accion[](n < quedan ? n : quedan);
        for (uint256 i; i < lista.length; ++i) {
            lista[i] = _acciones[desde + i];
        }
    }

    /// @notice Candidatura en marcha para una silla, o ceros si no hay ninguna que valga.
    function aspirante(uint256 i) external view returns (address quien, uint40 desde) {
        if (i >= SILLAS) revert SillaInexistente();
        if (_viva(i)) return (_aspirantes[i].quien, _aspirantes[i].desde);
    }

    function pendiente() external view returns (Informe memory r, bytes32 id, uint40 finVentana) {
        return (_informe, _idInforme, _finVentana);
    }

    function ultimaFinalizada() external view returns (bool hay, uint32 epoca) {
        uint32 proxima = MONEDA.proximaEpoca();
        if (proxima != 0) return (true, proxima - 1);
    }
}
