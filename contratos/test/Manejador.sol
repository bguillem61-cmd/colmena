// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Base} from "./Base.sol";

/// @dev Hace cosas al azar, buenas y malas, y lleva la cuenta por su lado con un modelo escrito aparte. Antes de cada
/// llamada, el modelo dice si debe salir bien; después se comparan los dos. El modelo trabaja por sucesos (una señal de
/// vida borra una candidatura) y los contratos por horas, así que un mismo error en los dos es poco probable.
contract Manejador is Base {
    struct Hoja {
        uint32 epoca;
        address cuenta;
        uint256 nuevas;
        uint256 total;
        bool pagada;
        bytes cobro;
    }

    struct Pendiente {
        bool hay;
        Liquidador.Informe r;
        uint256 fin;
        bytes cobros;
        uint256 presupuesto; // el que leía cualquiera al publicarlo
    }

    struct Silla {
        address quien;
        uint256 hasta;
        uint256 vivo;
        bool merito;
    }

    struct Candidata {
        address quien;
        uint256 desde;
        bool grande; // al pedirla cumplía lo de una silla caducada
        bool callada; // la silla estaba callada al pedirla y sigue sin dar señales
    }

    enum Estado {
        Programada,
        Vetada,
        Hecha
    }

    enum Clase {
        Pagar,
        Recargar,
        Destruir,
        Nombrar,
        Mandar,
        Permiso
    }

    struct Accion {
        Liquidador.Accion a;
        bytes32 id;
        uint256 desde;
        Estado estado;
        Clase clase;
        uint256 v;
        address quien;
        address actual;
    }

    struct Llegada {
        uint256 hora;
        uint256 total;
    }

    struct Vista {
        uint256 t;
        bool abierta;
    }

    struct Entrega {
        uint256 suma;
        address ultima;
    }

    uint256 constant NUNCA = type(uint256).max;

    bool public ensayo;
    uint256 public fin;
    address[] public gente;

    // El modelo.
    uint256 public apertura; // desde cuándo se puede enviar entre personas; NUNCA en un ensayo
    bool public anunciada;
    uint256 public creado;
    uint256 public quemado;
    uint32 public proxima;
    uint256 public debido;
    uint256 public entregado;
    mapping(address => uint256) public saldo;
    mapping(address => uint256) public recargado;
    mapping(address => uint256) public cobrado;
    mapping(address => uint256) public gastado; // recargado o destruido
    mapping(uint32 => uint256) public resto;
    mapping(uint32 => uint256) public presupuestoVisto;
    mapping(uint32 => uint32) public vetos;
    mapping(bytes32 => bool) public contenidoVetado;
    mapping(address => uint256) public semanasM;
    mapping(address => uint256) public ganadoM;
    mapping(address => uint256) public regalado; // parte de lo ganado que se ha puesto a mano
    uint32[] public epocas;
    Silla[9] public sillas;
    Candidata[9] public candidatas;
    uint256 public ultimoNombramiento;
    mapping(address => uint256) public aceptaHasta;
    uint256 public cuantosCambios;
    bytes32 public huellaCambios; // resumen encadenado de todos los cambios de titular
    Pendiente pend;
    Hoja[] hojas;
    Accion[] acciones;
    Llegada[] llegadas;
    Vista[] vistas; // respuestas de la Moneda que ya no pueden cambiar
    uint256 sales;
    Liquidador.Relevo[] relevosPropuestos;
    uint32 public relevosM;
    mapping(bytes32 => mapping(address => Entrega)) entregas; // firmas ya contadas, por relevo y por quien las entregó

    /// Cuántas veces ha salido bien cada cosa, para saber que la prueba no está vacía.
    mapping(string => uint256) public veces;

    constructor(uint256 dia, uint256 finDias, uint256 aperturaDias) {
        _desplegar(dia, finDias, aperturaDias);
        ensayo = finDias != 0;
        fin = moneda.FIN();
        apertura = ensayo ? NUNCA : aperturaDias == 0 ? 0 : GENESIS + aperturaDias * dia;
        for (uint256 i; i < 14; ++i) {
            gente.push(_trabajador(i));
        }
        address[9] memory a = _nueve();
        for (uint256 i; i < 9; ++i) {
            uint256 plazo = i < 4 ? 365 : i < 7 ? 548 : 731;
            sillas[i] = Silla(a[i], GENESIS + plazo * dia, block.timestamp, false);
            _anotarCambio(i, a[i]);
        }
    }

    // ------------------------------------------------------------ ayudas

    function _llamar(address quien, address a, bytes memory datos, bool esperado, string memory que) private {
        vm.prank(quien);
        (bool bien, bytes memory r) = a.call(datos);
        if (bien != esperado) emit log_named_bytes(que, r);
        assertEq(bien, esperado, que);
        if (bien) ++veces[que];
        else ++veces[string.concat("no ", que)];
    }

    function _alguien(uint256 azar) private view returns (address) {
        return gente[azar % gente.length];
    }

    function _sentada(address quien) private view returns (bool) {
        for (uint256 i; i < 9; ++i) {
            if (sillas[i].quien == quien) return true;
        }
        return false;
    }

    /// Lo que pasa en el modelo cuando la silla `i` da señales de vida: deja de estar callada, y si con eso la candidatura a
    /// ella ya no vale, se olvida.
    function _senal(uint256 i) private {
        sillas[i].vivo = block.timestamp;
        candidatas[i].callada = false;
        if (candidata(i) != address(0) || candidatas[i].quien == address(0)) return;
        if (candidatas[i].grande && !_pasada(candidatas[i])) ++veces["candidatura adelantada"];
        delete candidatas[i];
    }

    /// Quién tiene ahora una candidatura que vale para la silla `i`, según el modelo.
    function candidata(uint256 i) public view returns (address) {
        Candidata memory c = candidatas[i];
        if (c.quien == address(0) || _sentada(c.quien) || _pasada(c)) return address(0);
        bool gana = c.grande && _meritoDe(c.quien) > _meritoDe(sillas[i].quien);
        return c.callada || gana ? c.quien : address(0);
    }

    /// Nadie la ocupó en los 14 DIA siguientes a pedirla: hay que volver a pedirla.
    function _pasada(Candidata memory c) private view returns (bool) {
        return c.quien != address(0) && block.timestamp > c.desde + 14 * DIA;
    }

    /// Si `quien` espera de verdad una silla, no puede hacer otra cosa; si su candidatura ya no vale, se olvida.
    function _espera(address quien) private view returns (bool) {
        for (uint256 i; i < 9; ++i) {
            if (candidata(i) == quien) return true;
        }
        return false;
    }

    function _olvidar(address quien) private {
        for (uint256 i; i < 9; ++i) {
            if (candidatas[i].quien == quien) delete candidatas[i];
        }
    }

    function _anotarCambio(uint256 i, address quien) private {
        ++cuantosCambios;
        huellaCambios = keccak256(abi.encode(huellaCambios, i, block.timestamp, quien));
    }

    function _sentar(uint256 i, address quien, uint256 hasta, bool merito) private {
        _anotarCambio(i, quien);
        sillas[i] = Silla(quien, hasta, block.timestamp, merito);
        _olvidar(quien);
        candidatas[i].callada = false;
    }

    /// Nueve huecos con entre 0 y 9 firmas; una de cada veinte veces, una es falsa.
    function _preparar(bytes32 resumen, uint256 azar)
        private
        view
        returns (bytes[] memory f, uint256 mascara, uint256 cuantas, bool falsa)
    {
        mascara = azar % 8 == 0 ? (azar >> 8) & TODAS : TODAS ^ (1 << (azar >> 8) % 12) ^ (1 << (azar >> 16) % 24);
        mascara &= TODAS;
        f = new bytes[](9);
        for (uint256 i; i < 9; ++i) {
            if (mascara >> i & 1 == 0) continue;
            f[i] = _firma(sillas[i].quien, resumen);
            ++cuantas;
        }
        uint256 k = (azar >> 32) % 9;
        if ((azar >> 40) % 20 == 0 && f[k].length != 0) {
            f[k] = _firma(sillas[(k + 1) % 9].quien, resumen);
            falsa = true;
        }
    }

    function _firmaron(uint256 mascara) private {
        for (uint256 i; i < 9; ++i) {
            if (mascara >> i & 1 == 1) _senal(i);
        }
    }

    /// Si ahora mismo una persona puede enviar a otra.
    function abierta() public view returns (bool) {
        return block.timestamp >= apertura;
    }

    /// Lo que se destruye de lo gastado en una época, según cómo estaba la moneda cuando terminó.
    function _quema(uint32 e, uint256 uso) private view returns (uint256) {
        return GENESIS + (uint256(e) + 1) * 7 * DIA < apertura ? uso : uso * 30 / 100;
    }

    function vivo() public view returns (bool) {
        return fin == 0 || block.timestamp < fin;
    }

    function disponible() public view returns (uint256) {
        return saldo[address(caja)] - debido;
    }

    function presupuesto(uint256 e) public view returns (uint256) {
        uint256 k = e > 52 ? 52 : e;
        return (1e27 - creado) * (52 + 9 * k) / 3_120_000;
    }

    // ------------------------------------------------------------ tiempo

    function pasarTiempo(uint256 azar) external {
        uint256 k = azar % 40;
        uint256 dias = k < 24 ? 3 : k < 34 ? 10 : k < 39 ? 70 : 400;
        vm.warp(block.timestamp + 1 + (azar >> 8) % (dias * DIA));
    }

    // ------------------------------------------------------------ apertura

    /// Casi siempre la empresa, una de cada varias veces para que la moneda pase tiempo cerrada; otras, un intruso.
    function abrir(uint256 azar) external {
        bool suya = azar % 6 == 0;
        address quien = suya ? empresa : (azar >> 8) % 2 == 0 ? sillas[(azar >> 16) % 9].quien : _alguien(azar >> 16);
        bool esperado = suya && !ensayo && !anunciada && block.timestamp + 7 * DIA < apertura;
        _llamar(quien, address(moneda), abi.encodeCall(moneda.abrir, ()), esperado, "abrir la moneda");
        if (!esperado) return;
        anunciada = true;
        apertura = block.timestamp + 7 * DIA;
        if (pend.hay) ++veces["anunciar con un informe pendiente"];
    }

    /// Pregunta por un momento cualquiera anterior a dentro de 7 DIA y lo apunta, para volver a preguntar luego.
    function preguntar(uint256 azar) external {
        uint256 t = azar % (block.timestamp + 7 * DIA);
        if ((azar >> 250) % 2 == 0) t = block.timestamp + 7 * DIA - 1 - azar % (block.timestamp + 7 * DIA - GENESIS);
        if (vistas.length < 40) vistas.push(Vista(t, moneda.abiertaEn(t)));
        ++veces[moneda.abiertaEn(t) ? "ver abierta" : "ver cerrada"];
    }

    // ------------------------------------------------------------ informes

    function publicar(uint256 azar) external {
        uint32 e = proxima;
        if (azar % 6 == 0) e += uint32((azar >> 4) % 4);
        if (azar % 31 == 0 && e > 0) e -= 1;
        // Casi siempre se espera a que madure; a veces se intenta antes de tiempo.
        uint256 madura = GENESIS + (uint256(e) + 1) * 7 * DIA + 30 * DIA;
        if (azar % 17 != 0 && block.timestamp < madura) vm.warp(madura);

        Liquidador.Informe memory r;
        r.epoca = e;
        r.firme = vetos[e] > 0 ? (azar >> 12) % 2 == 0 : (azar >> 12) % 40 == 0;
        uint256 tope = presupuesto(e);
        r.u = (azar >> 16) % 4 == 0 ? tope : 1 + (azar >> 24) % tope;
        if ((azar >> 20) % 40 == 0) r.u = tope + 1;
        if ((azar >> 20) % 40 == 1) r.u = 0;
        r.uso = (azar >> 26) % 3 == 0 ? disponible() : (azar >> 90) % (disponible() + 1);
        if ((azar >> 32) % 40 == 0) r.uso = disponible() + 1;
        r.datos = bytes32(azar);
        bytes memory cobros;
        (r.raiz, cobros) = _reparto(r, uint256(keccak256(abi.encode(azar))));
        if ((azar >> 38) % 60 == 0) r.raiz = 0;
        _publicarYa(r, cobros, madura, uint256(keccak256(abi.encode(azar, "firmas"))));
    }

    function _publicarYa(Liquidador.Informe memory r, bytes memory cobros, uint256 madura, uint256 azar) private {
        (bytes[] memory f, uint256 mascara, uint256 cuantas, bool falsa) = _preparar(liq.resumenInforme(r), azar);
        bool esperado = !pend.hay || block.timestamp > pend.fin + 30 * DIA;
        esperado = esperado && r.epoca >= proxima && block.timestamp >= madura && r.raiz != 0;
        esperado = esperado && r.u > 0 && r.u <= presupuesto(r.epoca) && r.uso <= disponible();
        esperado = esperado && (!r.firme || vetos[r.epoca] > 0) && cuantas >= (r.firme ? 8 : 6) && !falsa;
        uint256 visto = moneda.presupuesto(r.epoca);
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.publicar, (r, f)), esperado, "publicar");
        if (!esperado) return;
        _firmaron(mascara);
        pend = Pendiente(true, r, block.timestamp + 3 * DIA, cobros, visto);
        if (r.firme) ++veces["publicar firme"];
    }

    /// Entre 1 y 6 cuentas distintas; reparte justo 17u y lo que queda del uso.
    function _reparto(Liquidador.Informe memory r, uint256 azar) private view returns (bytes32, bytes memory) {
        uint256 n = 1 + azar % 6;
        Pago[] memory p = new Pago[](n);
        uint256 nuevas = 17 * r.u;
        uint256 uso = r.uso - _quema(r.epoca, r.uso);
        for (uint256 i; i < n; ++i) {
            uint256 a = uint256(keccak256(abi.encode(azar, i)));
            bool ultimo = i == n - 1;
            p[i].cuenta = gente[((azar >> 16) + i) % gente.length];
            p[i].nuevas = ultimo ? nuevas : a % 5 == 0 ? 0 : a % (nuevas + 1);
            p[i].uso = ultimo ? uso : (a >> 128) % (uso + 1);
            nuevas -= p[i].nuevas;
            uso -= p[i].uso;
        }
        // De vez en cuando cobra una cuenta rara: el Fondo o la propia Caja.
        if ((azar >> 32) % 12 == 0) p[0].cuenta = (azar >> 40) % 2 == 0 ? address(fondo) : address(caja);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(r.epoca, p);
        return (raiz, abi.encode(c));
    }

    function vetar(uint256 azar) external {
        if (azar % 3 != 0) return; // que no se vete casi todo
        bytes32 resumen = pend.hay ? liq.resumenVeto() : bytes32(azar);
        (bytes[] memory f, uint256 mascara, uint256 cuantas, bool falsa) = _preparar(resumen, azar >> 8);
        bool esperado = pend.hay && !pend.r.firme && cuantas >= 3 && !falsa;
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.vetar, (f)), esperado, "vetar");
        if (!esperado) return;
        _firmaron(mascara);
        ++vetos[pend.r.epoca];
        delete pend;
    }

    /// Con la ventana cumplida nunca falla, haya pasado lo que haya pasado mientras tanto. Única excepción: un ensayo
    /// que ya terminó.
    function finalizar(uint256 azar) external {
        if (pend.hay && block.timestamp < pend.fin && azar % 8 != 0) vm.warp(pend.fin + azar % DIA);
        bool esperado = pend.hay && block.timestamp >= pend.fin && vivo();
        uint256[3] memory antes =
            [moneda.balanceOf(address(caja)), moneda.balanceOf(address(boveda)), moneda.balanceOf(address(fondo))];
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.finalizar, ()), esperado, "finalizar");
        if (!esperado) return;

        Liquidador.Informe memory r = pend.r;
        uint256 quema = _quema(r.epoca, r.uso);
        if (r.uso != 0) ++veces[quema == r.uso ? "gasto destruido entero" : "gasto que cobra alguien"];
        if (quema < r.uso) assertTrue(abierta(), "alguien cobra lo que pago otra persona con la moneda cerrada");
        assertEq(moneda.balanceOf(address(caja)) + quema - antes[0], 17 * r.u, "85 %");
        assertEq(moneda.balanceOf(address(boveda)) - antes[1], 2 * r.u, "10 %");
        assertEq(moneda.balanceOf(address(fondo)) - antes[2], r.u, "5 %");
        assertGe(r.epoca, proxima, "epocas en orden");
        assertGe(block.timestamp, GENESIS + (uint256(r.epoca) + 1) * 7 * DIA + 33 * DIA, "33 DIA tras el trabajo");

        presupuestoVisto[r.epoca] = pend.presupuesto;
        creado += 20 * r.u;
        quemado += quema;
        proxima = r.epoca + 1;
        saldo[address(caja)] = saldo[address(caja)] + 17 * r.u - quema;
        saldo[address(boveda)] += 2 * r.u;
        saldo[address(fondo)] += r.u;
        _llega();
        resto[r.epoca] = 17 * r.u + r.uso - quema;
        debido += resto[r.epoca];
        epocas.push(r.epoca);
        Caja.Cobro[] memory c = abi.decode(pend.cobros, (Caja.Cobro[]));
        for (uint256 i; i < c.length; ++i) {
            hojas.push(Hoja(r.epoca, c[i].cuenta, c[i].nuevas, c[i].nuevas + c[i].uso, false, abi.encode(c[i])));
        }
        delete pend;
    }

    // ------------------------------------------------------------ cobrar

    /// Un lote de hojas al azar, con repetidas y ya pagadas; a veces con una estropeada, que lo anula entero.
    function cobrar(uint256 azar) external {
        if (hojas.length == 0) return;
        uint256 n = 1 + azar % 8;
        Caja.Cobro[] memory c = new Caja.Cobro[](n);
        uint256[] memory cual = new uint256[](n);
        for (uint256 i; i < n; ++i) {
            cual[i] = uint256(keccak256(abi.encode(azar, i))) % hojas.length;
            c[i] = abi.decode(hojas[cual[i]].cobro, (Caja.Cobro));
        }
        bool mala = (azar >> 8) % 12 == 0;
        if (mala) {
            uint256 k = (azar >> 16) % n;
            c[k].nuevas += 1;
            // Una hoja ya pagada se salta sin mirarla, así que estropearla no cambia nada.
            mala = !hojas[cual[k]].pagada;
            for (uint256 i; i < k; ++i) {
                if (cual[i] == cual[k]) mala = false;
            }
        }
        // En un ensayo terminado solo pasa un lote en el que no quede nada que pagar.
        bool quedaAlgo;
        for (uint256 i; i < n; ++i) {
            quedaAlgo = quedaAlgo || !hojas[cual[i]].pagada;
        }
        bool esperado = !mala && (vivo() || !quedaAlgo);
        _llamar(cualquiera, address(caja), abi.encodeCall(caja.cobrar, (c)), esperado, "cobrar");
        if (!esperado) return;
        for (uint256 i; i < n; ++i) {
            _pagada(cual[i]);
        }
    }

    function _pagada(uint256 k) private {
        Hoja storage h = hojas[k];
        if (h.pagada) return;
        h.pagada = true;
        resto[h.epoca] -= h.total;
        debido -= h.total;
        saldo[address(caja)] -= h.total;
        saldo[h.cuenta] += h.total;
        cobrado[h.cuenta] += h.total;
        if (h.cuenta == address(caja)) recargado[h.cuenta] += h.total;
        if (h.nuevas > 0) {
            ++semanasM[h.cuenta];
            ganadoM[h.cuenta] += h.nuevas;
        }
        ++veces["hoja pagada"];
    }

    // ------------------------------------------------------------ mover monedas

    function recargar(uint256 azar) external {
        address de = _alguien(azar);
        uint256 v = (azar >> 8) % 3 == 0 ? saldo[de] : (azar >> 16) % (saldo[de] + 1);
        if ((azar >> 12) % 20 == 0) v = saldo[de] + 1;
        bool esperado = v <= saldo[de] && vivo();
        if ((azar >> 14) % 2 == 0) {
            _llamar(de, address(moneda), abi.encodeCall(moneda.transfer, (address(caja), v)), esperado, "recargar");
        } else {
            _conFirma(de, address(caja), v, esperado, azar, "recargar con firma");
        }
        if (!esperado) return;
        saldo[de] -= v;
        saldo[address(caja)] += v;
        recargado[de] += v;
        gastado[de] += v;
    }

    function enviar(uint256 azar) external {
        address de = _alguien(azar);
        address a = (azar >> 8) % 10 == 0 ? address(boveda) : _alguien(azar >> 16);
        uint256 v = (azar >> 24) % (saldo[de] + 1);
        bool esperado = abierta();
        if ((azar >> 14) % 2 == 0) {
            _llamar(de, address(moneda), abi.encodeCall(moneda.transfer, (a, v)), esperado, "enviar");
        } else {
            _conFirma(de, a, v, esperado, azar, "enviar con firma");
        }
        if (!esperado) return;
        saldo[de] -= v;
        saldo[a] += v;
    }

    function _conFirma(address de, address a, uint256 v, bool esperado, uint256 azar, string memory que) private {
        uint256 b = block.timestamp + 1 + (azar >> 32) % 900;
        bytes32 n = bytes32(++sales);
        bytes memory f = _autorizacion(de, a, v, block.timestamp - 1, b, n);
        bytes memory datos = abi.encodeCall(moneda.transferWithAuthorization, (de, a, v, block.timestamp - 1, b, n, f));
        _llamar(cualquiera, address(moneda), datos, esperado, que);
        assertEq(moneda.authorizationState(de, n), esperado, "numero usado");
        _llamar(cualquiera, address(moneda), datos, false, "repetir una firma");
    }

    function permisos(uint256 azar) external {
        address de = _alguien(azar);
        address a = _alguien(azar >> 8);
        address por = _alguien(azar >> 16);
        uint256 v = (azar >> 24) % (saldo[de] + 1);
        _llamar(de, address(moneda), abi.encodeCall(moneda.approve, (por, v)), abierta(), "dar permiso");
        _llamar(por, address(moneda), abi.encodeCall(moneda.transferFrom, (de, a, v)), abierta(), "gastar permiso");
        if (!abierta()) return;
        saldo[de] -= v;
        saldo[a] += v;
        assertEq(moneda.allowance(de, por), 0);
    }

    function destruir(uint256 azar) external {
        address de = _alguien(azar);
        uint256 v = (azar >> 8) % (saldo[de] / 4 + 1);
        _llamar(de, address(moneda), abi.encodeCall(moneda.burn, (v)), true, "destruir");
        saldo[de] -= v;
        gastado[de] += v;
        quemado += v;
    }

    // ------------------------------------------------------------ Bóveda

    function _llega() private {
        llegadas.push(Llegada(block.timestamp, saldo[address(boveda)] + entregado));
    }

    function anotar(uint256) external {
        _llamar(cualquiera, address(boveda), abi.encodeCall(boveda.anotar, ()), true, "anotar");
        _llega();
    }

    /// Lo que se vio en la Bóveda hace 365 DIA o más, menos lo ya entregado.
    function vencido() public view returns (uint256 v) {
        for (uint256 i = llegadas.length; i > 0; --i) {
            if (llegadas[i - 1].hora + 365 * DIA <= block.timestamp) return llegadas[i - 1].total - entregado;
        }
    }

    function liberar(uint256) external {
        uint256 v = vencido();
        // En una moneda que no sea de ensayo, el candado nunca es lo que se lo impide.
        if (v > 0 && !ensayo) assertTrue(abierta(), "la Boveda ya puede entregar y la moneda sigue cerrada");
        _llamar(cualquiera, address(boveda), abi.encodeCall(boveda.liberar, ()), v > 0 && !ensayo, "liberar");
        if (v == 0 || ensayo) return;
        saldo[address(boveda)] -= v;
        saldo[empresa] += v;
        entregado += v;
    }

    // ------------------------------------------------------------ acciones del Fondo

    function programar(uint256 azar) external {
        Accion memory x;
        x.a.sal = bytes32(++sales);
        uint256 k = (azar >> 8) % 9;
        x.clase = k < 6 ? Clase(k) : Clase.Nombrar;
        x.quien = _alguien(azar >> 16);
        x.v = 1 + (azar >> 24) % 2e22;
        x.a.destino = address(moneda);
        if (x.clase == Clase.Pagar) {
            x.a.datos = abi.encodeCall(moneda.transfer, (x.quien, x.v));
        } else if (x.clase == Clase.Recargar) {
            x.a.datos = abi.encodeCall(moneda.transfer, (address(caja), x.v));
        } else if (x.clase == Clase.Destruir) {
            x.a.datos = abi.encodeCall(moneda.burn, (x.v));
        } else if (x.clase == Clase.Nombrar) {
            x.v = (azar >> 24) % 9;
            x.actual = (azar >> 32) % 8 == 0 ? _alguien(azar >> 40) : sillas[x.v].quien;
            if ((azar >> 48) % 2 == 0) _estar(x.quien); // la mitad de las veces acepta antes
            address espera = candidatas[_conCandidata(x.v)].quien;
            if ((azar >> 50) % 3 == 0 && espera != address(0)) {
                _estar(espera);
                x.quien = espera; // sentar en otra silla a quien espera una
            }
            x.a.destino = address(liq);
            x.a.datos = abi.encodeCall(liq.nombrar, (x.v, x.actual, x.quien));
        } else if (x.clase == Clase.Permiso) {
            x.a.datos = abi.encodeCall(moneda.approve, (x.quien, x.v));
        } else {
            // Intentos de tomar el mando: nunca deben salir.
            x.a.destino = (azar >> 32) % 3 == 0 ? address(moneda) : address(fondo);
            x.a.datos = x.a.destino == address(moneda)
                ? abi.encodeCall(moneda.acunar, (proxima, 1))
                : (azar >> 48) % 2 == 0
                    ? abi.encodeCall(fondo.updateDelay, (0))
                    : abi.encodeCall(fondo.grantRole, (bytes32(0), x.quien));
        }
        // A veces repite el contenido de otra ya vetada, para poder confirmarla.
        if (acciones.length > 0 && (azar >> 56) % 3 == 0) {
            Accion memory y = acciones[(azar >> 64) % acciones.length];
            y.a.sal = x.a.sal;
            y.a.firme = false;
            x = y;
        }
        _programarYa(x, azar >> 72);
    }

    function _contenido(Liquidador.Accion memory a) private pure returns (bytes32) {
        return keccak256(abi.encode(a.destino, a.datos));
    }

    function _programarYa(Accion memory x, uint256 azar) private {
        bool vetado = contenidoVetado[_contenido(x.a)];
        x.a.firme = vetado ? azar % 3 != 0 : azar % 30 == 0;
        bool caducadas = (azar >> 4) % 15 == 0; // firmas que se entregan un segundo tarde
        x.a.caduca = uint40(caducadas ? block.timestamp - 1 : block.timestamp + (azar >> 24) % (28 * DIA));
        (bytes[] memory f, uint256 mascara, uint256 cuantas, bool falsa) = _preparar(liq.resumenAccion(x.a), azar >> 16);
        bool esperado = (!x.a.firme || vetado) && cuantas >= (x.a.firme ? 8 : 6) && !falsa && !caducadas;
        if (caducadas) ++veces["firmas caducadas"];
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.programar, (x.a, f)), esperado, "programar");
        if (!esperado) return;
        _firmaron(mascara);
        if (x.a.firme) {
            contenidoVetado[_contenido(x.a)] = false;
            ++veces["programar firme"];
        }
        x.id = fondo.hashOperation(x.a.destino, 0, x.a.datos, 0, x.a.sal);
        x.desde = block.timestamp + 7 * DIA;
        x.estado = Estado.Programada;
        acciones.push(x);
        // La misma sal no vale otra vez.
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.programar, (x.a, f)), false, "repetir una sal");
        if ((azar >> 8) % 2 == 0) _ejecutar(acciones.length - 1, true); // a menudo, en cuanto se puede
    }

    function vetarAccion(uint256 azar) external {
        if (acciones.length == 0) return;
        Accion storage x = acciones[azar % acciones.length];
        (bytes[] memory f, uint256 mascara, uint256 cuantas, bool falsa) = _preparar(_resumenVetoDe(x.id), azar >> 16);
        bool esperado = x.estado == Estado.Programada && !x.a.firme && cuantas >= 3 && !falsa;
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.vetarAccion, (x.id, f)), esperado, "vetar accion");
        if (!esperado) return;
        _firmaron(mascara);
        x.estado = Estado.Vetada;
        contenidoVetado[_contenido(x.a)] = true;
    }

    function ejecutar(uint256 azar) external {
        if (acciones.length == 0) return;
        _ejecutar(acciones.length - 1 - (azar % acciones.length) % 3, azar % 5 != 0);
    }

    function _ejecutar(uint256 k, bool esperar) private {
        Accion storage x = acciones[k];
        if (x.estado == Estado.Programada && block.timestamp < x.desde && esperar) vm.warp(x.desde);
        bool esperado = x.estado == Estado.Programada && block.timestamp >= x.desde;
        if (x.estado == Estado.Programada && block.timestamp > x.desde + 28 * DIA) {
            esperado = false;
            ++veces["accion caducada"];
        }
        uint256 s = saldo[address(fondo)];
        if (x.clase == Clase.Pagar) esperado = esperado && abierta() && s >= x.v;
        if (x.clase == Clase.Recargar) esperado = esperado && vivo() && s >= x.v;
        if (x.clase == Clase.Destruir) esperado = esperado && s >= x.v;
        if (x.clase == Clase.Mandar || x.clase == Clase.Permiso) esperado = false;
        if (x.clase == Clase.Nombrar) {
            Silla memory z = sillas[x.v];
            if (esperado && _espera(x.quien)) ++veces["no apartar"];
            if (esperado && block.timestamp > aceptaHasta[x.quien]) ++veces["nombrar sin permiso"];
            esperado = esperado && z.quien == x.actual && !z.merito && !_sentada(x.quien) && !_espera(x.quien)
                && block.timestamp <= aceptaHasta[x.quien]
                && (ultimoNombramiento == 0 || block.timestamp >= ultimoNombramiento + 7 * DIA);
        }
        string[6] memory nombres =
            ["pagar", "recargar el Fondo", "destruir del Fondo", "nombrar", "mandar", "permiso del Fondo"];
        bytes memory datos = abi.encodeCall(fondo.execute, (x.a.destino, 0, x.a.datos, 0, x.a.sal));
        _llamar(cualquiera, address(fondo), datos, esperado, nombres[uint256(x.clase)]);
        if (!esperado) return;
        x.estado = Estado.Hecha;
        if (x.clase == Clase.Nombrar) {
            ultimoNombramiento = block.timestamp;
            aceptaHasta[x.quien] = 0; // cada nombramiento gasta su permiso
            _sentar(x.v, x.quien, sillas[x.v].hasta, false);
            return;
        }
        saldo[address(fondo)] -= x.v;
        if (x.clase == Clase.Pagar) saldo[x.quien] += x.v;
        if (x.clase == Clase.Destruir) quemado += x.v;
        if (x.clase == Clase.Recargar) {
            saldo[address(caja)] += x.v;
            recargado[address(fondo)] += x.v;
        }
    }

    // ------------------------------------------------------------ sillas

    /// Atajo para que haya gente con mucho mérito sin simular medio año: solo toca los contadores de la Caja.
    function regalarMerito(uint256 azar) external {
        // A veces, al dueño de una silla que alguien ha pedido: así puede adelantar a la candidata.
        address quien = (azar >> 16) % 3 == 0 ? sillas[_conCandidata((azar >> 24) % 9)].quien : _alguien(azar);
        uint256 n = semanasM[quien] + (azar >> 8) % 20;
        vm.record();
        caja.semanas(quien);
        (bytes32[] memory leidos,) = vm.accesses(address(caja));
        vm.store(address(caja), leidos[0], bytes32(n));
        semanasM[quien] = n;
        if ((azar >> 40) % 2 == 0) return;
        uint256 v = (azar >> 48) % 1e24;
        vm.record();
        caja.ganado(quien);
        (leidos,) = vm.accesses(address(caja));
        ganadoM[quien] += v;
        regalado[quien] += v;
        vm.store(address(caja), leidos[0], bytes32(ganadoM[quien]));
    }

    /// La primera silla, desde `i`, que alguien ha pedido; si no hay ninguna, la misma `i`.
    function _conCandidata(uint256 i) private view returns (uint256) {
        for (uint256 j; j < 9; ++j) {
            if (candidatas[(i + j) % 9].quien != address(0)) return (i + j) % 9;
        }
        return i;
    }

    function _parada() private view returns (bool) {
        return block.timestamp > GENESIS + uint256(proxima) * 7 * DIA + 240 * DIA;
    }

    /// 3 de cada 5 épocas pagadas, redondeando hacia abajo, y nunca más de 26.
    function _regulares() private view returns (uint256 n) {
        n = epocas.length * 3 / 5;
        if (n > 26) n = 26;
    }

    /// Primero las semanas, sin contar más de esas; después, lo ganado.
    function _meritoDe(address quien) private view returns (uint256) {
        uint256 n = _regulares();
        if (semanasM[quien] < n) n = semanasM[quien];
        return n * 2 ** 128 + ganadoM[quien];
    }

    function aspirar(uint256 azar) external {
        address quien = _alguien(azar);
        uint256 i = (azar >> 8) % 9;
        if ((azar >> 20) % 2 == 0) i = _conCandidata(i); // para que haya rivales
        _pedir(quien, i);
    }

    /// Más de medio año sin un solo pago, con las nueve sillas dando señales; después, varias personas piden sillas.
    function pararLaRed(uint256 azar) external {
        if (azar % (ensayo ? 12 : 4) != 0) return;
        for (uint256 k; k < 5; ++k) {
            vm.warp(block.timestamp + 50 * DIA);
            for (uint256 i; i < 9; ++i) {
                _estar(sillas[i].quien);
            }
        }
        for (uint256 k; k < 6; ++k) {
            _pedir(_alguien(azar >> (8 * k)), (azar >> (8 * k + 4)) % 9);
        }
    }

    function _pedir(address quien, uint256 i) private {
        Silla memory s = sillas[i];
        bool callada = block.timestamp > s.vivo + 60 * DIA;
        bool grande = block.timestamp > s.hasta && semanasM[quien] >= (_parada() ? 1 : _regulares())
            && _meritoDe(quien) > _meritoDe(s.quien);
        bool esperado = (grande || (callada && semanasM[quien] > 0)) && !_sentada(quien) && !_espera(quien);
        address rival = candidata(i);
        if (rival != address(0) && _meritoDe(quien) <= _meritoDe(rival)) esperado = false;
        _llamar(quien, address(liq), abi.encodeCall(liq.aspirar, (i)), esperado, "aspirar");
        if (!esperado) return;
        _olvidar(quien);
        candidatas[i] = Candidata(quien, block.timestamp, grande, callada);
        if (grande) ++veces["aspirar a una caducada"];
        if (grande && _parada()) ++veces["aspirar con la red parada"];
        if (rival != address(0)) ++veces["desplazar"];
    }

    function ocupar(uint256 azar) external {
        uint256 i = azar % 9;
        if ((azar >> 8) % 4 != 0) i = _conCandidata(i);
        Candidata memory c = candidatas[i];
        if (c.quien != address(0) && block.timestamp < c.desde + 7 * DIA && azar % 5 != 0) {
            vm.warp(c.desde + 7 * DIA);
        }
        if (_pasada(c)) ++veces["candidatura caducada"];
        else if (c.quien != address(0) && candidata(i) == address(0)) ++veces["candidatura dormida"];
        bool esperado = candidata(i) != address(0) && block.timestamp >= c.desde + 7 * DIA;
        _llamar(cualquiera, address(liq), abi.encodeCall(liq.ocupar, (i)), esperado, "ocupar");
        if (!esperado) return;
        _sentar(i, c.quien, block.timestamp + 365 * DIA, true);
    }

    // ------------------------------------------------------------ la mayoría

    /// Alguien propone cambiar unas cuantas sillas; a veces repite a alguien o pone a quien ya tiene otra.
    function _proponer(uint256 azar) private {
        Liquidador.Relevo memory r;
        for (uint256 i; i < 9; ++i) {
            uint256 x = azar >> (12 * i);
            if (x % 3 == 0) r.nuevos[i] = (x >> 4) % 6 == 0 ? sillas[(x >> 8) % 9].quien : _alguien(x >> 7);
        }
        uint256 plazo = (azar >> 108) % 12;
        r.caduca = uint40(
            plazo == 0
                ? block.timestamp - 1
                : plazo == 1 ? block.timestamp + 60 * DIA + 1 : block.timestamp + (azar >> 116) % (60 * DIA)
        );
        relevosPropuestos.push(r);
    }

    /// Una parte de la gente firma un relevo y alguien entrega sus firmas; a veces por trozos, en días distintos y con alguna
    /// mala. Solo cambia algo si suman más de la mitad de lo ganado.
    function relevar(uint256 azar) external {
        if (azar % 8 == 0 && block.timestamp < GENESIS + 548 * DIA) {
            vm.warp(GENESIS + 548 * DIA - (azar >> 8) % 2);
        }
        if (relevosPropuestos.length == 0 || (azar >> 16) % 2 == 0) _proponer(uint256(keccak256(abi.encode(azar))));
        uint256 n = relevosPropuestos.length;
        Liquidador.Relevo memory r = relevosPropuestos[n - 1 - (azar >> 24) % n % 3];
        address entrega = (azar >> 32) % 3 == 0 ? empresa : cualquiera;
        (address[] memory cuentas, bytes[] memory f, bool mala) = _apoyos(r, azar >> 40);

        Entrega memory y = entregas[keccak256(abi.encode(r, relevosM))][entrega];
        bool esperado = !mala && block.timestamp >= GENESIS + 548 * DIA && block.timestamp <= r.caduca
            && r.caduca <= block.timestamp + 60 * DIA;
        for (uint256 i; i < cuentas.length; ++i) {
            esperado = esperado && cuentas[i] > y.ultima;
            y.ultima = cuentas[i];
            if (semanasM[cuentas[i]] >= (_parada() ? 1 : _regulares())) y.suma += ganadoM[cuentas[i]];
            else if (esperado && ganadoM[cuentas[i]] != 0) ++veces["apoyo sin las semanas"];
        }
        bool mayoria = y.suma * 2 > creado * 85 / 100;
        if (esperado && mayoria) esperado = _distintas(r);
        _llamar(entrega, address(liq), abi.encodeCall(liq.relevar, (r, cuentas, f)), esperado, "entregar un relevo");
        if (!esperado) return;
        if (!mayoria) {
            entregas[keccak256(abi.encode(r, relevosM))][entrega] = y;
            if (cuentas.length != 0) ++veces["relevo sin mayoria"];
            return;
        }
        ++relevosM;
        ++veces["relevo cumplido"];
        for (uint256 i; i < 9; ++i) {
            if (r.nuevos[i] == address(0)) continue;
            _anotarCambio(i, r.nuevos[i]);
            sillas[i] = Silla(r.nuevos[i], block.timestamp + 365 * DIA, block.timestamp, true);
            delete candidatas[i];
        }
    }

    /// Si tras el relevo quedan nueve personas distintas.
    function _distintas(Liquidador.Relevo memory r) private view returns (bool) {
        for (uint256 i; i < 9; ++i) {
            address a = r.nuevos[i] == address(0) ? sillas[i].quien : r.nuevos[i];
            for (uint256 j; j < i; ++j) {
                if (a == (r.nuevos[j] == address(0) ? sillas[j].quien : r.nuevos[j])) return false;
            }
        }
        return true;
    }

    /// Cuentas al azar, de menor a mayor, y sus firmas. Una de cada diez veces hay algo mal.
    function _apoyos(Liquidador.Relevo memory r, uint256 azar)
        private
        view
        returns (address[] memory cuentas, bytes[] memory f, bool mala)
    {
        cuentas = new address[](gente.length);
        uint256 n;
        for (uint256 i; i < gente.length; ++i) {
            if ((azar >> i) & 1 == 0 && (azar >> 20) % 2 == 0) continue;
            uint256 j = n++;
            for (; j > 0 && cuentas[j - 1] > gente[i]; --j) {
                cuentas[j] = cuentas[j - 1];
            }
            cuentas[j] = gente[i];
        }
        // A veces solo un trozo: las de más arriba se quedan para otro día.
        if ((azar >> 24) % 3 == 0) n = n / 2;
        assembly {
            mstore(cuentas, n)
        }
        bytes32 resumen = liq.resumenRelevo(r);
        f = new bytes[](n);
        for (uint256 i; i < n; ++i) {
            f[i] = _firma(cuentas[i], resumen);
        }
        if (n < 2 || (azar >> 32) % 10 != 0) return (cuentas, f, false);
        uint256 k = (azar >> 40) % (n - 1);
        if ((azar >> 48) % 2 == 0) f[k] = f[k + 1]; // de otra persona
        else (cuentas[k], cuentas[k + 1], f[k], f[k + 1]) = (cuentas[k + 1], cuentas[k], f[k + 1], f[k]);
        return (cuentas, f, true);
    }

    /// Quien tiene silla da señales de vida; quien no, acepta que lo nombren.
    function presente(uint256 azar) external {
        _estar(azar % 3 == 0 ? _alguien(azar >> 8) : sillas[(azar >> 8) % 9].quien);
    }

    function _estar(address quien) private {
        _llamar(quien, address(liq), abi.encodeCall(liq.presente, ()), true, "presente");
        for (uint256 i; i < 9; ++i) {
            if (sillas[i].quien == quien) return _senal(i);
        }
        aceptaHasta[quien] = block.timestamp + 60 * DIA;
        ++veces["aceptar"];
    }

    // ------------------------------------------------------------ ataques

    function atacar(uint256 azar) external {
        address quien = (azar >> 8) % 3 == 0 ? sillas[(azar >> 16) % 9].quien : _alguien(azar >> 16);
        if ((azar >> 24) % 7 == 0) quien = empresa;
        if (quien != empresa) {
            _llamar(quien, address(moneda), abi.encodeCall(moneda.abrir, ()), false, "abrir sin ser la empresa");
        }
        _llamar(quien, address(moneda), abi.encodeCall(moneda.acunar, (proxima, 1)), false, "acunar");
        _llamar(quien, address(caja), abi.encodeCall(caja.abrirEpoca, (proxima, "r", 0, 0)), false, "abrir");
        bytes memory d = abi.encodeCall(liq.nombrar, (0, sillas[0].quien, quien));
        _llamar(quien, address(liq), d, false, "nombrar directo");
        d = abi.encodeCall(fondo.schedule, (address(moneda), 0, "", 0, 0, 7 * DIA));
        _llamar(quien, address(fondo), d, false, "proponer directo");
        _llamar(quien, address(fondo), abi.encodeCall(fondo.updateDelay, (0)), false, "cambiar el plazo");
    }

    // ------------------------------------------------------------ comparación

    function comprobar() external view {
        _comprobarMonedas();
        _comprobarApertura();
        _comprobarBotes();
        _comprobarSillas();
        _comprobarCambios();
        _comprobarAcciones();
        _comprobarPendiente();
        bytes32 nadie;
        assertFalse(fondo.hasRole(nadie, address(fondo)), "el Fondo se manda a si mismo");
        assertFalse(fondo.hasRole(nadie, address(liq)));
        assertTrue(fondo.hasRole(fondo.PROPOSER_ROLE(), address(liq)));
        assertEq(fondo.getMinDelay(), 7 * DIA);
    }

    function _comprobarMonedas() private view {
        assertLe(creado, 1e27, "tope");
        assertEq(moneda.acunado(), creado, "creado");
        assertEq(moneda.totalSupply(), creado - quemado, "total");
        assertEq(moneda.proximaEpoca(), proxima, "proxima epoca");
        uint256 suma = _saldoIgual(address(caja)) + _saldoIgual(address(boveda)) + _saldoIgual(address(fondo));
        suma += _saldoIgual(empresa);
        for (uint256 i; i < gente.length; ++i) {
            address p = gente[i];
            suma += _saldoIgual(p);
            assertEq(caja.ganado(p), ganadoM[p], "ganado");
            assertEq(caja.semanas(p), semanasM[p], "semanas");
            assertEq(liq.meritoDe(p), _meritoDe(p), "merito");
            if (abierta()) continue;
            // Cerrada, lo que tiene cada persona es lo que ganó trabajando menos lo que gastó: nadie recibe de nadie.
            assertEq(cobrado[p], ganadoM[p] - regalado[p], "ha cobrado algo que no es nuevo");
            assertEq(saldo[p], cobrado[p] - gastado[p], "monedas de otra persona");
        }
        assertEq(suma, creado - quemado, "no hay monedas en otro sitio");
        // De todo lo creado, 1/10 pasó por la Bóveda.
        assertGe((saldo[address(boveda)] + entregado) * 10, creado);
        if (!abierta()) assertEq(saldo[empresa], 0, "la empresa no cobra con la moneda cerrada");
    }

    /// La fecha es la del modelo, y nada de lo que se respondió sobre un momento ya sabido ha cambiado.
    function _comprobarApertura() private view {
        assertEq(moneda.apertura(), ensayo ? 0 : apertura, "fecha de apertura");
        assertEq(moneda.abiertaEn(block.timestamp), abierta(), "abierta ahora");
        for (uint256 i; i < vistas.length; ++i) {
            assertEq(moneda.abiertaEn(vistas[i].t), vistas[i].abierta, "ha cambiado el pasado");
        }
        if (epocas.length == 0) return;
        uint32 e = epocas[epocas.length - 1];
        assertEq(caja.quemaDe(e, 1000), _quema(e, 1000), "lo que se destruye");
    }

    function _saldoIgual(address quien) private view returns (uint256) {
        assertEq(moneda.balanceOf(quien), saldo[quien], "saldo");
        assertEq(moneda.cargado(quien), recargado[quien], "recargado");
        return saldo[quien];
    }

    function _comprobarBotes() private view {
        assertEq(caja.comprometido(), debido, "comprometido");
        assertGe(saldo[address(caja)], debido, "la Caja debe mas de lo que tiene");
        assertEq(caja.disponible(), disponible(), "disponible");
        uint256 suma;
        for (uint256 i; i < epocas.length; ++i) {
            (, uint256 queda) = caja.epocas(epocas[i]);
            assertEq(queda, resto[epocas[i]], "bote de una epoca");
            suma += queda;
            // Años después, cualquiera rehace el presupuesto que había al publicar esa época.
            uint256 rampa = 52 + 9 * uint256(epocas[i] < 52 ? epocas[i] : 52);
            uint256 rehecho = (moneda.CAP() - moneda.acunadoAntes(epocas[i])) * rampa / 3_120_000;
            assertEq(rehecho, presupuestoVisto[epocas[i]], "presupuesto rehecho");
        }
        assertEq(moneda.acunadoAntes(proxima), 0, "una epoca sin pagar no tiene nada apuntado");
        assertEq(suma, debido, "suma de los botes");
        assertEq(boveda.liberado(), entregado, "liberado");
        assertEq(boveda.liberable(), vencido(), "liberable");
    }

    function _comprobarSillas() private view {
        for (uint256 i; i < 9; ++i) {
            (address quien, uint40 hasta, uint40 vivo_, bool merito) = liq.asiento(i);
            Silla storage s = sillas[i];
            assertEq(quien, s.quien, "titular");
            assertEq(hasta, s.hasta, "plazo");
            assertEq(vivo_, s.vivo, "senal de vida");
            assertEq(merito, s.merito, "merito");
            assertTrue(quien != address(0), "silla vacia");
            for (uint256 j; j < i; ++j) {
                assertTrue(sillas[j].quien != quien, "dos sillas para una cuenta");
            }
            assertEq(liq.meritoDe(quien), _meritoDe(quien), "merito de un titular");
            (address a, uint40 desde) = liq.aspirante(i);
            assertEq(a, candidata(i), "candidata");
            assertEq(desde, a == address(0) ? 0 : candidatas[i].desde, "desde cuando");
            for (uint256 j; j < i; ++j) {
                (address b,) = liq.aspirante(j);
                assertTrue(a == address(0) || a != b, "dos candidaturas para una cuenta");
            }
        }
    }

    /// La historia de las sillas, leída a trozos, es la del modelo; nunca va hacia atrás y termina en quien está ahora.
    function _comprobarCambios() private view {
        address[9] memory ultimo;
        bytes32 h;
        uint256 antes;
        uint256 vistos;
        for (uint256 total = 1; vistos < total;) {
            Liquidador.Cambio[] memory l;
            (l, total) = liq.cambios(vistos, 7);
            for (uint256 k; k < l.length; ++k) {
                assertGe(l[k].desde, antes, "un cambio anterior al de antes");
                antes = l[k].desde;
                ultimo[l[k].silla] = l[k].quien;
                h = keccak256(abi.encode(h, uint256(l[k].silla), uint256(l[k].desde), l[k].quien));
            }
            vistos += l.length;
            assertEq(total, cuantosCambios, "numero de cambios");
        }
        assertEq(h, huellaCambios, "historia de las sillas");
        for (uint256 i; i < 9; ++i) {
            assertEq(ultimo[i], sillas[i].quien, "ultimo cambio de una silla");
        }
    }

    /// Las acciones anunciadas, leídas a trozos, son las del modelo, en orden y enteras, y el Fondo dice lo mismo de cada una.
    function _comprobarAcciones() private view {
        uint256 vistas_;
        for (uint256 total = 1; vistas_ < total;) {
            Liquidador.Accion[] memory l;
            (l, total) = liq.acciones(vistas_, 3);
            assertEq(total, acciones.length, "numero de acciones");
            for (uint256 k; k < l.length; ++k) {
                Accion storage x = acciones[vistas_ + k];
                assertEq(abi.encode(l[k]), abi.encode(x.a), "accion guardada");
                bytes32 id = fondo.hashOperation(l[k].destino, l[k].valor, l[k].datos, 0, l[k].sal);
                assertEq(id, x.id, "identificador");
                uint256 cuando = x.estado == Estado.Programada ? x.desde : x.estado == Estado.Hecha ? 1 : 0;
                assertEq(fondo.getTimestamp(id), cuando, "estado en el Fondo");
            }
            vistas_ += l.length;
        }
    }

    function _comprobarPendiente() private view {
        assertEq(liq.relevos(), relevosM, "relevos por mayoria");
        (Liquidador.Informe memory r, bytes32 id, uint40 finVentana) = liq.pendiente();
        assertEq(finVentana, pend.fin, "ventana");
        assertEq(abi.encode(r), abi.encode(pend.r), "informe pendiente");
        assertEq(id != 0, pend.hay, "pendiente");
        assertEq(liq.vetos(pend.r.epoca), vetos[pend.r.epoca], "vetos");
        (bool hay, uint32 e) = liq.ultimaFinalizada();
        assertEq(hay, proxima != 0);
        assertEq(e, hay ? proxima - 1 : 0);
    }

    /// Al final de cada serie: todo lo que se debe se puede cobrar, y no sobra ni falta un wei.
    function cobrarTodo() external {
        if (!vivo()) return;
        for (uint256 i; i < hojas.length; ++i) {
            Caja.Cobro[] memory c = new Caja.Cobro[](1);
            c[0] = abi.decode(hojas[i].cobro, (Caja.Cobro));
            caja.cobrar(c);
            _pagada(i);
            assertTrue(caja.cobrada(hojas[i].epoca, hojas[i].cuenta));
        }
        assertEq(caja.comprometido(), 0, "queda algo sin poder cobrar");
        assertEq(debido, 0);
    }
}
