// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IERC1271} from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import {ECDSA} from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Registro} from "../src/Registro.sol";
import {Arbol, Base} from "./Base.sol";

/// @dev Varias personas con una sola cuenta: para firmar hacen falta todas, y reparte lo que cobra a partes fijas.
contract Equipo is IERC1271 {
    address[] public gente;
    uint256[] public partes; // en centésimas

    constructor(address[] memory g, uint256[] memory p) {
        (gente, partes) = (g, p);
    }

    function repartir(Moneda m) external {
        uint256 total = m.balanceOf(address(this));
        for (uint256 i; i < gente.length; ++i) {
            require(m.transfer(gente[i], total * partes[i] / 100));
        }
    }

    function pedirSilla(Liquidador l, uint256 i) external {
        l.aspirar(i);
    }

    function isValidSignature(bytes32 h, bytes calldata f) external view returns (bytes4) {
        if (f.length != 65 * gente.length) return 0;
        for (uint256 i; i < gente.length; ++i) {
            (address quien,,) = ECDSA.tryRecoverCalldata(h, f[65 * i:65 * (i + 1)]);
            if (quien != gente[i]) return 0;
        }
        return IERC1271.isValidSignature.selector;
    }
}

/// @dev Los contratos no saben qué trabajo pagan: reciben «esta cuenta, tantas monedas» y la huella de las cuentas enteras.
/// Estas pruebas hacen de programas de fuera con trabajos que hoy no existen.
contract TrabajosTest is Base {
    bytes32 constant EJERCICIOS = "resolver ejercicios";
    bytes32 constant APRENDER = "mandar cambios de un modelo";
    bytes32 constant GUARDAR = "guardar ficheros";

    /// Una línea de las cuentas de fuera: lo que gana una cuenta por un trabajo.
    struct Apunte {
        bytes32 trabajo;
        address cuenta;
        uint256 nuevas;
    }

    address ana;
    address berto;
    address carla;
    Equipo equipo;

    function setUp() public {
        _desplegar(86400, 0, 365);
        ana = _persona("ana");
        berto = _persona("berto");
        carla = _persona("carla");
        address[] memory g = new address[](2);
        uint256[] memory p = new uint256[](2);
        (g[0], g[1], p[0], p[1]) = (berto, carla, 70, 30);
        equipo = new Equipo(g, p);
    }

    /// Una hoja por cuenta, con la suma de todos sus trabajos.
    function _hojas(Apunte[] memory a) private pure returns (Pago[] memory p) {
        p = new Pago[](a.length);
        uint256 n;
        for (uint256 i; i < a.length; ++i) {
            uint256 k;
            while (k < n && p[k].cuenta != a[i].cuenta) ++k;
            if (k == n) p[n++].cuenta = a[i].cuenta;
            p[k].nuevas += a[i].nuevas;
        }
        assembly {
            mstore(p, n)
        }
    }

    /// Publica y finaliza esas cuentas. Su huella va en `datos`.
    function _cerrar(uint32 e, uint256 u, uint256 uso, Pago[] memory p, bytes32 huella)
        private
        returns (Caja.Cobro[] memory c)
    {
        Liquidador.Informe memory r = _informe(e, u, uso, 0);
        (c, r.raiz) = _cobros(e, p);
        r.datos = huella;
        _madurar(e);
        vm.recordLogs();
        _publicar(r, SEIS);
        assertEq(abi.decode(vm.getRecordedLogs()[0].data, (Liquidador.Informe)).datos, huella, "a la vista de todos");
        _finalizar();
    }

    function _ganado(Apunte[] memory a, bytes32 trabajo) private pure returns (uint256 suma) {
        for (uint256 i; i < a.length; ++i) {
            if (a[i].trabajo == trabajo) suma += a[i].nuevas;
        }
    }

    /// Tres trabajos distintos en la misma semana: ana hace dos, y el que reparte cambios de un modelo es un equipo con una
    /// cuenta de contrato. Cada trabajo tiene su parte del presupuesto.
    function test_tres_trabajos_en_la_misma_semana() public {
        uint256 total = 17e21;
        Apunte[] memory a = new Apunte[](6);
        a[0] = Apunte(EJERCICIOS, ana, 6e21);
        a[1] = Apunte(EJERCICIOS, berto, 4.2e21);
        a[2] = Apunte(APRENDER, address(equipo), 5.1e21);
        a[3] = Apunte(GUARDAR, ana, 1e21);
        a[4] = Apunte(GUARDAR, carla, 0.7e21 - 1);
        a[5] = Apunte(GUARDAR, cualquiera, 1);
        assertEq(_ganado(a, EJERCICIOS), total * 60 / 100);
        assertEq(_ganado(a, APRENDER), total * 30 / 100);
        assertEq(_ganado(a, GUARDAR), total * 10 / 100);

        Pago[] memory p = _hojas(a);
        assertEq(p.length, 5, "ana cobra sus dos trabajos con una sola hoja");
        caja.cobrar(_cerrar(0, 1e21, 0, p, keccak256(abi.encode(a))));
        assertEq(moneda.balanceOf(ana), 7e21);
        assertEq(moneda.balanceOf(berto), 4.2e21);
        assertEq(moneda.balanceOf(carla), 0.7e21 - 1);
        assertEq(moneda.balanceOf(cualquiera), 1);
        assertEq(moneda.balanceOf(address(equipo)), 5.1e21);
        assertEq(caja.semanas(ana), 1, "una semana, haga los trabajos que haga");
        assertEq(caja.semanas(address(equipo)), 1);
        assertEq(caja.comprometido(), 0);

        // El equipo cobra desde el primer día, pero solo puede repartir con la moneda abierta.
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        equipo.repartir(moneda);
        vm.warp(moneda.apertura());
        equipo.repartir(moneda);
        assertEq(moneda.balanceOf(berto), 4.2e21 + 3.57e21);
        assertEq(moneda.balanceOf(carla), 0.7e21 - 1 + 1.53e21);
        assertEq(moneda.balanceOf(address(equipo)), 0);
    }

    /// Un trabajo de cinco semanas cobra un adelanto cada una y el resto al terminar, cuando se sabe lo que vale. En las
    /// semanas de en medio no hay ningún otro trabajo.
    function test_un_trabajo_de_varias_semanas() public {
        uint256[5] memory partes = [uint256(1e18), 1e18, 1e18, 1e18, 46e18];
        for (uint32 e; e < 5; ++e) {
            bool conOtro = e == 0 || e == 4;
            Apunte[] memory a = new Apunte[](conOtro ? 2 : 1);
            a[0] = Apunte(APRENDER, address(equipo), 17 * partes[e] - (conOtro ? 17 : 0));
            if (conOtro) a[1] = Apunte(EJERCICIOS, ana, 17);
            caja.cobrar(_cerrar(e, partes[e], 0, _hojas(a), keccak256(abi.encode(a))));
        }
        assertEq(moneda.balanceOf(address(equipo)), 17 * 50e18 - 34);
        assertEq(caja.semanas(address(equipo)), 5, "cobrar poco a poco tambien da las semanas de quien trabaja");
        assertEq(caja.semanas(ana), 2);
    }

    /// Una cuenta gana casi todo y las demás una mota: cobran todas.
    function test_casi_todo_para_uno_y_motas_para_los_demas() public {
        Pago[] memory p = new Pago[](40);
        for (uint256 i; i < 40; ++i) {
            p[i] = Pago(address(uint160(0x7000 + i)), i == 7 ? 17e21 - 39 : 1, 0);
        }
        caja.cobrar(_cerrar(0, 1e21, 0, p, "huella"));
        for (uint256 i; i < 40; ++i) {
            assertEq(moneda.balanceOf(p[i].cuenta), p[i].nuevas);
        }
        assertEq(caja.comprometido(), 0);
    }

    /// Una rama de 30 alturas es la de un árbol con más de quinientos millones de cuentas. Cobrar de él cuesta poco más que
    /// de un árbol con una sola.
    function test_caben_cientos_de_millones_de_cuentas() public {
        uint256 foto = vm.snapshotState();
        uint256 una = _gasDeCobrar(0);
        vm.revertToState(foto);
        assertLt(_gasDeCobrar(30), una + 30_000);
    }

    function _gasDeCobrar(uint256 altura) private returns (uint256 gas) {
        bytes32 h = Arbol.hoja(0, ana, 5, 0);
        Caja.Cobro[] memory c = new Caja.Cobro[](1);
        c[0] = Caja.Cobro(0, ana, 5, 0, new bytes32[](altura));
        for (uint256 i; i < altura; ++i) {
            c[0].prueba[i] = keccak256(abi.encode("hermano", i));
            h = Arbol.par(h, c[0].prueba[i]);
        }
        _madurar(0);
        _publicar(_informe(0, 1e18, 0, h), SEIS);
        _finalizar();
        gas = gasleft();
        caja.cobrar(c);
        gas -= gasleft();
        assertEq(moneda.balanceOf(ana), 5);
    }

    /// Con la moneda abierta, una semana puede pagar solo servicios que han pagado otras personas. El contrato pide crear al
    /// menos 20 wei: esas motas van al Fondo, para no regalar a nadie una semana de mérito.
    function test_una_semana_en_la_que_solo_se_pagan_servicios() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        uint32 e = 60;
        _madurar(e);
        vm.expectRevert(Liquidador.CantidadInvalida.selector);
        liq.publicar(_informe(e, 0, v, "raiz"), new bytes[](9));
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(address(fondo), 17, 0);
        p[1] = Pago(berto, 0, v * 70 / 100);
        caja.cobrar(_cerrar(e, 1, v, p, "huella"));
        assertEq(moneda.balanceOf(berto), v * 70 / 100);
        assertEq(caja.semanas(berto), 0);
        assertEq(caja.comprometido(), 0);
    }

    /// Un equipo también puede pedir una silla y firmar con ella: el contrato le pregunta a él si la firma vale.
    function test_un_equipo_puede_ocupar_una_silla() public {
        caja.cobrar(_cerrar(0, 1e18, 0, _uno(address(equipo), 17e18, 0), "huella"));
        vm.warp(block.timestamp + 61 * DIA);
        equipo.pedirSilla(liq, 6);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(6);
        assertEq(_titular(6), address(equipo));

        Liquidador.Informe memory r = _informe(9, 1e18, 0, "raiz");
        bytes32 h = liq.resumenInforme(r);
        bytes[] memory f = new bytes[](9);
        for (uint256 i; i < 5; ++i) {
            f[i] = _firma(_titular(i), h);
        }
        f[6] = _firma(berto, h);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 6));
        liq.publicar(r, f);
        f[6] = bytes.concat(_firma(berto, h), _firma(carla, h));
        liq.publicar(r, f);
    }

    // ------------------------------------------------------------ las reglas de cada trabajo

    /// Cada versión de unas reglas tiene su nombre en el Registro: «reparto/1», «reparto/2»...
    function _version(string memory cosa, uint256 n) private pure returns (bytes32) {
        return keccak256(bytes(string.concat(cosa, "/", vm.toString(n))));
    }

    /// La que manda es la última que se alcanza contando desde la 1 sin saltos.
    function _vigente(Registro r, string memory cosa) private view returns (string memory texto, uint256 desde) {
        for (uint256 n = 1;; ++n) {
            (bytes32 resumen, uint40 hora, string memory uri) = r.aprobado(_version(cosa, n));
            if (hora == 0) return (texto, desde);
            assertEq(resumen, sha256(bytes(uri)));
            (texto, desde) = (uri, hora);
        }
    }

    function _comprobar(Registro r, string memory cosa, string memory texto, uint256 desde) private view {
        (string memory t, uint256 d) = _vigente(r, cosa);
        assertEq(t, texto);
        assertEq(d, desde);
    }

    function _aprobar(Registro r, string memory cosa, uint256 n, string memory texto)
        private
        view
        returns (Liquidador.Accion memory)
    {
        bytes32 que = _version(cosa, n);
        return _accion(
            address(r), abi.encodeCall(r.aprobar, (que, sha256(bytes(texto)), texto)), keccak256(abi.encode(que, texto))
        );
    }

    /// Las reglas de muchos trabajos conviven, y cambiar cómo se reparte entre ellos pide 7 DIA de aviso. La hora guardada
    /// dice desde qué semana vale cada versión, también las viejas. Nada de esto toca los contratos que tienen las monedas.
    function test_las_reglas_de_muchos_trabajos_y_su_reparto() public {
        Registro r = new Registro(address(fondo));
        string[5] memory cosa =
            ["resolver ejercicios", "mandar cambios de un modelo", "guardar ficheros", "otro", "reparto"];
        string[5] memory texto = ["reglas 1", "reglas 2", "reglas 3", "reglas 4", "60 % 30 % 10 % 0 %"];
        Liquidador.Accion[5] memory a;
        for (uint256 i; i < 5; ++i) {
            a[i] = _aprobar(r, cosa[i], 1, texto[i]);
            _programar(a[i], SEIS);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 5; ++i) {
            _ejecutar(a[i]);
        }
        uint256 t = block.timestamp;

        Liquidador.Accion memory cambio = _aprobar(r, "reparto", 2, "40 % 40 % 10 % 10 %");
        Liquidador.Accion memory salto = _aprobar(r, "reparto", 4, "100 % 0 % 0 % 0 %");
        Liquidador.Accion memory pisa = _aprobar(r, "reparto", 1, "0 % 0 % 0 % 100 %");
        vm.warp(t + 3 * DIA);
        _programar(cambio, SEIS);
        _programar(salto, SEIS);
        _programar(pisa, SEIS);
        vm.warp(t + 10 * DIA - 1);
        vm.expectRevert();
        fondo.execute(cambio.destino, 0, cambio.datos, 0, cambio.sal);
        for (uint256 i; i < 5; ++i) {
            _comprobar(r, cosa[i], texto[i], t);
        }
        vm.warp(t + 10 * DIA);
        _ejecutar(cambio);
        _ejecutar(salto); // falta la 3: no manda
        vm.expectRevert(Registro.YaAprobado.selector);
        fondo.execute(pisa.destino, 0, pisa.datos, 0, pisa.sal);
        _comprobar(r, "reparto", "40 % 40 % 10 % 10 %", t + 10 * DIA);
        for (uint256 i; i < 4; ++i) {
            _comprobar(r, cosa[i], texto[i], t);
        }
        // Lo que valía antes sigue ahí, con su hora: hace falta para rehacer las cuentas de aquellas semanas.
        (, uint40 hora, string memory uri) = r.aprobado(_version("reparto", 1));
        assertEq(hora, t);
        assertEq(uri, texto[4]);
    }
}
