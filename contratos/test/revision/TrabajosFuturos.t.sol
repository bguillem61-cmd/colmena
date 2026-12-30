// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Un equipo que cobra junto y reparte a partes iguales.
contract Equipo {
    Moneda immutable M;
    address[] socios;

    constructor(Moneda m, address[] memory s) {
        M = m;
        socios = s;
    }

    function repartir() external {
        uint256 parte = M.balanceOf(address(this)) / socios.length;
        for (uint256 i; i < socios.length; ++i) {
            M.transfer(socios[i], parte);
        }
    }
}

/// @dev Paga al momento, sin esperar a las cuentas de la semana, a quien le diga su encargado.
contract BolsaRapida {
    Moneda immutable M;
    address immutable ENCARGADO;

    constructor(Moneda m, address e) {
        M = m;
        ENCARGADO = e;
    }

    function pagar(address a, uint256 v) external {
        require(msg.sender == ENCARGADO);
        M.transfer(a, v);
    }
}

/// @dev Guardar ficheros un año con fianza: cobra al final si cumplió; si no, vuelve al Fondo.
contract Fianza {
    Moneda immutable M;
    address immutable TRABAJADOR;
    address immutable FONDO;
    address immutable JUEZ;
    uint256 immutable HASTA;

    constructor(Moneda m, address t, address f, address j, uint256 hasta) {
        (M, TRABAJADOR, FONDO, JUEZ, HASTA) = (m, t, f, j, hasta);
    }

    function acabar(bool cumplio) external {
        require(msg.sender == JUEZ && block.timestamp >= HASTA);
        M.transfer(cumplio ? TRABAJADOR : FONDO, M.balanceOf(address(this)));
    }
}

/// @dev Trabajos que hoy no existen: qué se puede pagar, qué no, y quién acaba mandando con cada reparto.
contract TrabajosFuturosTest is Base {
    uint256 constant U = 1e22;

    function setUp() public {
        _desplegar(86400, 0, 365); // la definitiva: nace cerrada
    }

    // ------------------------------------------------------------ lo que sí se puede pagar, con la moneda cerrada

    /// Diez trabajos distintos en la misma semana y con el mismo árbol. El contrato no sabe ni pregunta qué se hizo.
    function test_diez_trabajos_distintos_en_una_semana() public {
        string[14] memory que = [
            "entrenar entre muchos, equipo 1",
            "entrenar entre muchos, equipo 2",
            "entrenar entre muchos, equipo 3",
            "examinar",
            "guardar ficheros",
            "horas de tarjeta grafica",
            "encontrar un fallo",
            "premio por mejorar la IA",
            "socio 1 de un equipo",
            "socio 2 de un equipo",
            "trozo semanal de un trabajo de meses",
            "pago diminuto",
            "un participante enorme",
            "un trabajo que nadie ha imaginado"
        ];
        Pago[] memory p = new Pago[](que.length);
        uint256 suma;
        for (uint256 i; i < que.length; ++i) {
            p[i] = Pago(makeAddr(que[i]), i == 11 ? 1 : (i + 1) * 1e21, 0);
            if (i != 12) suma += p[i].nuevas;
        }
        p[12].nuevas = 17 * U - suma; // el enorme se lleva lo demás
        _pagarEpoca(0, U, 0, p);
        for (uint256 i; i < p.length; ++i) {
            assertEq(moneda.balanceOf(p[i].cuenta), p[i].nuevas, que[i]);
            assertEq(caja.semanas(p[i].cuenta), 1);
        }
        assertEq(caja.comprometido(), 0);
    }

    /// Una sola persona puede cobrar toda la semana.
    function test_un_solo_participante_se_lleva_la_semana_entera() public {
        address uno = makeAddr("uno");
        uint256 u = moneda.presupuesto(0);
        _pagarEpoca(0, u, 0, _uno(uno, 17 * u, 0));
        assertEq(moneda.balanceOf(uno), 17 * u);
    }

    /// Un premio cuyo ganador se sabrá dentro de meses: la hoja va al Fondo, que lo paga cuando se abra la moneda.
    function test_premio_con_ganador_por_decidir_se_guarda_en_el_fondo() public {
        address ganadora = makeAddr("ganadora");
        _pagarEpoca(0, U, 0, _uno(address(fondo), 17 * U, 0));
        assertEq(moneda.balanceOf(address(fondo)), 18 * U);
        vm.warp(GENESIS + 365 * DIA); // abierta
        _porElFondo(address(moneda), abi.encodeCall(moneda.transfer, (ganadora, 17 * U)), "premio");
        assertEq(moneda.balanceOf(ganadora), 17 * U);
    }

    /// Otra forma de guardar para más adelante: la hoja va a la propia Caja y vuelve a repartirse como uso (menos el 30 %).
    function test_guardar_para_otra_semana_en_la_propia_caja() public {
        address luego = makeAddr("luego");
        _pagarEpoca(0, U, 0, _uno(address(caja), 17 * U, 0));
        assertEq(caja.disponible(), 17 * U);
        _pagarEpoca(53, 1, 17 * U, _uno(luego, 17, 17 * U * 70 / 100)); // época que acaba con la moneda abierta
        assertEq(moneda.balanceOf(luego), 17 + 17 * U * 70 / 100);
    }

    /// Con la moneda abierta, una hoja puede ir a un contrato futuro: equipos, pagos al momento y fianzas.
    function test_abierta_los_contratos_del_futuro_cobran_y_reparten() public {
        vm.warp(GENESIS + 365 * DIA);
        address[] memory s = new address[](3);
        for (uint256 i; i < 3; ++i) {
            s[i] = _trabajador(i);
        }
        Equipo eq = new Equipo(moneda, s);
        BolsaRapida bolsa = new BolsaRapida(moneda, address(this));
        Fianza fi = new Fianza(moneda, s[0], address(fondo), address(this), block.timestamp + 365 * DIA);
        Pago[] memory p = new Pago[](3);
        p[0] = Pago(address(eq), 3e18, 0);
        p[1] = Pago(address(bolsa), 5e18, 0);
        p[2] = Pago(address(fi), 17 * U - 8e18, 0);
        _pagarEpoca(0, U, 0, p);
        eq.repartir();
        bolsa.pagar(s[1], 5e18); // en el mismo segundo
        assertEq(moneda.balanceOf(s[1]), 6e18);
        vm.warp(block.timestamp + 365 * DIA);
        fi.acabar(true);
        assertEq(moneda.balanceOf(s[0]), 1e18 + 17 * U - 8e18);
    }

    // ------------------------------------------------------------ lo que falta

    /// LÍMITE. Mientras está cerrada (hasta un año) nada de eso funciona: el equipo cobra y no puede repartir, la bolsa no
    /// paga y el Fondo tampoco. Todo tiene que ir, persona a persona, en el árbol semanal.
    function test_limite_cerrada_ni_equipos_ni_bolsas_ni_fianzas_ni_premios_del_fondo() public {
        address[] memory s = new address[](2);
        (s[0], s[1]) = (_trabajador(0), _trabajador(1));
        Equipo eq = new Equipo(moneda, s);
        BolsaRapida bolsa = new BolsaRapida(moneda, address(this));
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(address(eq), 17 * U - 1e18, 0);
        p[1] = Pago(address(bolsa), 1e18, 0);
        _pagarEpoca(0, U, 0, p);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        eq.repartir();
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        bolsa.pagar(s[0], 1);
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (s[0], 1)), "premio");
        _programar(a, SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
    }

    /// LÍMITE. Dos trabajos distintos de la misma cuenta en la misma semana, puestos en dos hojas: solo se cobra una y la
    /// otra se queda en la Caja para siempre, sin ningún error. Hay que sumarlos antes en una sola hoja.
    function test_limite_dos_hojas_de_la_misma_cuenta_pierden_una_sin_avisar() public {
        address ana = makeAddr("ana");
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(ana, 10 * U, 0); // entrenar
        p[1] = Pago(ana, 7 * U, 0); // guardar ficheros
        _pagarEpoca(0, U, 0, p); // no falla nada
        assertLt(moneda.balanceOf(ana), 17 * U);
        assertEq(caja.comprometido(), 17 * U - moneda.balanceOf(ana), "atascado para siempre");
        assertEq(caja.disponible(), 0, "ni siquiera se puede reciclar como uso");
    }

    /// LÍMITE. Un trabajo de medio año pagado de una vez cuenta como UNA semana. Quien cobra un wei cada semana tiene más
    /// mérito que quien cobró un millón de veces más de golpe, y es quien puede sentarse. Un trabajo largo se paga por
    /// trozos, semana a semana, según se comprueba.
    function test_limite_un_trabajo_de_meses_pagado_al_final_no_da_merito() public {
        address investigadora = makeAddr("medio ano de trabajo");
        address goteo = makeAddr("un wei por semana");
        for (uint32 e; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            uint256 u = 1e20;
            Pago[] memory p = new Pago[](2);
            p[0] = Pago(goteo, 1, 0);
            p[1] = Pago(e == 26 ? investigadora : makeAddr("otros"), 17 * u - 1, 0);
            _pagarEpoca(e, u, 0, p);
        }
        assertGt(caja.ganado(investigadora), 1e20 * caja.ganado(goteo) / 100);
        assertGt(liq.meritoDe(goteo), liq.meritoDe(investigadora));
        vm.prank(investigadora);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
        vm.prank(goteo);
        liq.aspirar(0);
    }

    /// No hay semana sin monedas nuevas: aunque solo haya que pagar uso, `u` tiene que ser 1 como poco (20 wei).
    function test_una_semana_solo_de_uso_necesita_crear_veinte_wei() public {
        address ana = _persona("ana");
        _ganar(ana, U);
        vm.prank(ana);
        moneda.transfer(address(caja), 10e18);
        vm.warp(GENESIS + 366 * DIA);
        uint32 e = 53;
        (, bytes32 raiz) = _cobros(e, _uno(ana, 0, 7e18));
        _madurar(e);
        Liquidador.Informe memory r = _informe(e, 0, 10e18, raiz);
        bytes[] memory f = _firmas(liq.resumenInforme(r), SEIS);
        vm.expectRevert(Liquidador.CantidadInvalida.selector);
        liq.publicar(r, f);
        uint256 antes = moneda.balanceOf(ana);
        _pagarEpoca(e, 1, 10e18, _uno(ana, 17, 7e18));
        assertEq(moneda.balanceOf(ana), antes + 7e18 + 17);
    }

    /// Lo más rápido que se puede cobrar un trabajo: 33 DIA después de que acabe su semana.
    function test_lo_mas_rapido_que_se_cobra() public {
        address ana = makeAddr("ana");
        _pagarEpoca(0, U, 0, _uno(ana, 17 * U, 0));
        assertEq(block.timestamp, GENESIS + 40 * DIA);
    }

    // ------------------------------------------------------------ un solo participante enorme

    /// LÍMITE. Un solo participante con mucha potencia la reparte en siete cuentas, cada una con algo más que cualquier otra.
    /// A los 372 DIA tiene cuatro sillas y a los 555, siete: ya firma él solo las cuentas y los demás no pueden quitárselas
    /// mientras siga trabajando. Manda quien más trabaja: es así a propósito, y por eso conviene que nadie haga la mitad.
    function test_limite_un_participante_enorme_se_queda_con_siete_sillas() public {
        address[] memory g = new address[](10);
        for (uint256 i; i < 10; ++i) {
            g[i] = _trabajador(i); // 0..6 son del mismo dueño; 7..9, personas honradas que tampoco fallan una semana
        }
        uint256 u = 1e22;
        uint32 e;
        uint256 sentadas;
        while (sentadas < 7) {
            Pago[] memory p = _iguales(g, u);
            for (uint256 i = 7; i < 10; ++i) {
                p[i].nuevas -= 7;
                for (uint256 k; k < 7; ++k) {
                    ++p[k].nuevas; // le basta con ganar un wei más
                }
            }
            _pagarEpoca(e++, u, 0, p);
            for (uint256 i = sentadas; i < 7; ++i) {
                (, uint40 hasta,,) = liq.asiento(i);
                (address ya,) = liq.aspirante(i);
                if (block.timestamp <= hasta || ya != address(0)) continue;
                vm.prank(g[i]);
                liq.aspirar(i);
                vm.prank(g[7]); // una persona honrada intenta quedarse con la silla: tiene menos mérito
                vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
                liq.aspirar(i);
            }
            if (sentadas < 4 && block.timestamp >= GENESIS + 373 * DIA || block.timestamp >= GENESIS + 556 * DIA) {
                uint256 hastaCual = sentadas < 4 ? 4 : 7;
                for (; sentadas < hastaCual; ++sentadas) {
                    if (block.timestamp < _pedidaEl(sentadas) + 7 * DIA) vm.warp(_pedidaEl(sentadas) + 7 * DIA);
                    liq.ocupar(sentadas);
                }
            }
        }
        emit log_named_uint("dia en que una sola persona tiene siete sillas", (block.timestamp - GENESIS) / DIA);
        assertLt(block.timestamp, GENESIS + 600 * DIA);
        // Con sus siete firmas se paga a sí mismo la semana entera, y las dos sillas que quedan no llegan a vetar.
        uint256 todo = moneda.presupuesto(e);
        Pago[] memory q = _uno(g[0], 17 * todo, 0);
        (, bytes32 raiz) = _cobros(e, q);
        _madurar(e);
        _publicar(_informe(e, todo, 0, raiz), 0x7f);
        bytes[] memory f = _firmas(liq.resumenVeto(), 0x180);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetar(f);
        _finalizar();
    }

    /// Pero hace falta potencia. Siete portátiles de una sola persona, encendidos desde el primer día y cobrando UN WEI por
    /// semana, pasaban por delante de veinte máquinas grandes que fallaron una sola semana cada una, y a los 555 DIA tenían
    /// siete sillas. Ahora cualquiera de las veinte los adelanta.
    function test_siete_portatiles_que_no_fallan_ninguna_semana_no_se_quedan_con_la_red() public {
        address[] memory mini = new address[](7);
        address[] memory grande = new address[](20);
        for (uint256 i; i < 7; ++i) {
            mini[i] = _persona(string.concat("portatil", vm.toString(i)));
        }
        for (uint256 i; i < 20; ++i) {
            grande[i] = _persona(string.concat("grande", vm.toString(i)));
        }
        uint32 e;
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            _semanaDe(e, mini, grande);
        }
        _pedirYOcupar(mini, grande, 0, 4);
        for (; block.timestamp <= GENESIS + 548 * DIA; ++e) {
            _semanaDe(e, mini, grande);
        }
        _pedirYOcupar(mini, grande, 4, 7);
        assertGt(caja.semanas(mini[0]), caja.semanas(grande[0]));
        assertLt(caja.ganado(mini[0]), 80); // un wei por semana
    }

    /// LÍMITE. Quien solo cobra de lo que pagan las personas (por ejemplo, alquilar horas de tarjeta gráfica) no suma ninguna
    /// semana: después de un año de trabajo no puede pedir ni una silla abandonada. Con una moneda nueva a la semana, sí.
    function test_limite_quien_solo_cobra_del_uso_nunca_puede_pedir_una_silla() public {
        _desplegar(86400, 0, 0); // abierta, para que lo gastado pague a quien contesta
        address rica = _persona("rica");
        address tarjeta = _persona("tarjeta");
        _ganar(rica, U);
        vm.prank(rica);
        moneda.transfer(address(caja), 5200e18);
        for (uint32 e = 1; e < 53; ++e) {
            Pago[] memory p = new Pago[](2);
            p[0] = Pago(rica, 17, 0);
            p[1] = Pago(tarjeta, 0, 70e18);
            _pagarEpoca(e, 1, 100e18, p);
        }
        assertEq(moneda.balanceOf(tarjeta), 52 * 70e18);
        assertEq(caja.semanas(tarjeta), 0);
        vm.warp(block.timestamp + 3650 * DIA); // todas las sillas calladas desde hace diez años
        vm.prank(tarjeta);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
    }

    /// La máquina grande número `i` falla solo la semana `i`. Los portátiles, ninguna.
    function _semanaDe(uint32 e, address[] memory mini, address[] memory grande) private {
        uint256 u = 1e21;
        Pago[] memory p = new Pago[](27);
        uint256 queda = 17 * u - 7;
        for (uint256 i; i < 7; ++i) {
            p[i] = Pago(mini[i], 1, 0);
        }
        for (uint256 i; i < 20; ++i) {
            address a = i == e ? makeAddr("suplente") : grande[i];
            uint256 v = i == 19 ? queda : (17 * u - 7) / 20;
            queda -= i == 19 ? 0 : v;
            p[7 + i] = Pago(a, v, 0);
        }
        _pagarEpoca(e, u, 0, p);
    }

    /// Los portátiles piden las sillas de `a` a `b` y las máquinas grandes se ponen por delante, una en cada silla.
    function _pedirYOcupar(address[] memory mini, address[] memory grande, uint256 a, uint256 b) private {
        for (uint256 i = a; i < b; ++i) {
            vm.prank(mini[i]);
            liq.aspirar(i);
            vm.prank(grande[i]);
            liq.aspirar(i);
            vm.prank(mini[i]);
            vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i = a; i < b; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), grande[i]);
        }
    }

    function _pedidaEl(uint256 i) private view returns (uint256 desde) {
        (, uint40 d) = liq.aspirante(i);
        return d;
    }
}
