// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {stdError} from "forge-std/StdError.sol";
import {Vm} from "forge-std/Vm.sol";
import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Lo que dicen spec/CONTRATOS.md y LEEME.md, frase a frase, contra lo que hace el código. Aquí están las que un
/// revisor encontró mal contadas o sin contar: los textos ya dicen lo que enseña cada prueba.
contract ReglasTest is Base {
    address ana;
    address berto;
    address carla;

    function setUp() public {
        _desplegar(86400, 0, 365);
        ana = _persona("ana");
        berto = _persona("berto");
        carla = _persona("carla");
    }

    function _solo(Caja.Cobro memory x) private pure returns (Caja.Cobro[] memory c) {
        c = new Caja.Cobro[](1);
        c[0] = x;
    }

    function _abrirEpoca(uint32 e, uint256 u, uint256 uso, Pago[] memory p) private returns (Caja.Cobro[] memory c) {
        bytes32 raiz;
        (c, raiz) = _cobros(e, p);
        _madurar(e);
        _publicar(_informe(e, u, uso, raiz), SEIS);
        _finalizar();
    }

    // ------------------------------------------------------------ 1. la semana que acaba de empezar

    /// Lo que se destruye de una semana queda decidido en cuanto pasa su primer segundo. En ese primer segundo la empresa
    /// todavía lo cambia: de destruirlo todo a destruir el 30 %. En el siguiente, ya no.
    function test_en_su_primer_segundo_una_semana_empezada_aun_cambia() public {
        uint256 s = moneda.inicioDeEpoca(10);
        uint256 foto = vm.snapshotState();
        vm.warp(s);
        assertGe(block.timestamp, moneda.inicioDeEpoca(10), "la semana 10 ya ha empezado");
        assertEq(caja.quemaDe(10, 1000), 1000);
        _anunciarApertura();
        assertEq(caja.quemaDe(10, 1000), 300, "y la empresa acaba de cambiar lo que se destruye");

        vm.revertToState(foto);
        vm.warp(s + 1);
        _anunciarApertura();
        assertEq(caja.quemaDe(10, 1000), 1000, "un segundo despues ya no puede");
    }

    // ------------------------------------------------------------ 2. cuentas que suman mas que el bote

    /// LÍMITE. Si las cuentas de una semana cerrada reparten parte del uso, el contrato las acepta y las finaliza: solo tiene
    /// la raíz y no puede sumar las hojas. Cobran los primeros, con monedas nuevas de los demás, y la última persona pierde
    /// para siempre también lo suyo. Los puestos preguntan `quemaDe` y comprueban la suma antes de firmar.
    function test_limite_cuentas_con_uso_en_semana_cerrada_dejan_sin_cobrar_al_ultimo() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);

        // 17 monedas nuevas y 10 de uso. El reparto de hoy destruye 3 y reparte 7: suma 24, y en el bote hay 17.
        Pago[] memory p = new Pago[](3);
        p[0] = Pago(ana, 5e18, 2e18);
        p[1] = Pago(berto, 5e18, 2e18);
        p[2] = Pago(carla, 7e18, 3e18);
        assertFalse(moneda.abiertaEn(moneda.inicioDeEpoca(2)));
        Caja.Cobro[] memory c = _abrirEpoca(1, 1e18, 10e18, p);

        caja.cobrar(_solo(c[0]));
        caja.cobrar(_solo(c[1]));
        assertEq(moneda.balanceOf(berto), 7e18, "berto cobra 2 que eran de carla");
        for (uint256 i; i < 2; ++i) {
            vm.expectRevert(stdError.arithmeticError);
            caja.cobrar(_solo(c[2]));
            vm.warp(moneda.apertura() + 3650 * DIA); // ni al abrirse, ni diez años después
        }
        assertEq(moneda.balanceOf(carla), 0, "carla habia ganado 7 nuevas");
        assertEq(caja.comprometido(), 3e18, "se quedan ahi para siempre");
        assertEq(caja.disponible(), 7e18);
    }

    // ------------------------------------------------------------ 3. que es «mas trabajo cobrado»

    /// Una semana de 1 wei cuenta como semana cobrada igual que otra de millones. Antes, quien empezó una semana antes
    /// cobrando 1 wei ganaba la silla a quien hizo casi todo el trabajo. Ahora solo cuentan hasta 26 y decide lo ganado.
    function test_47_wei_no_ganan_la_silla_a_quien_hizo_casi_todo_el_trabajo() public {
        address hormiga = _persona("hormiga");
        _pagarEpoca(0, 1e18, 0, _dos(carla, 17e18 - 1, hormiga, 1));
        for (uint32 e = 1; e < 47; ++e) {
            uint256 u = moneda.presupuesto(e);
            _pagarEpoca(e, u, 0, _dos(ana, 17 * u - 1, hormiga, 1));
        }
        vm.warp(GENESIS + 365 * DIA);
        _vivas(0, 9); // nadie está callado: solo cuenta el plazo
        vm.warp(GENESIS + 365 * DIA + 1);
        vm.prank(hormiga);
        liq.aspirar(0);
        vm.prank(ana);
        liq.aspirar(0);
        vm.prank(hormiga);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        assertEq(_titular(0), ana);
        assertEq(caja.semanas(hormiga), caja.semanas(ana) + 1);
        assertEq(caja.ganado(hormiga), 47, "47 wei en toda su vida");
        assertGt(caja.ganado(ana), 25_000_000e18, "mas de 25 millones de monedas");
    }

    /// Tres cuentas que cobran 1 wei cada semana desde la primera podían parar la red para siempre: ni al caducar las sillas
    /// ni con la red parada durante años las adelantaba quien llegó una semana después e hizo todo lo demás. Ya no.
    function test_tres_cuentas_de_47_wei_no_paran_la_red() public {
        address[8] memory g;
        for (uint256 i; i < 8; ++i) {
            g[i] = _trabajador(i); // 0 a 2, las hormigas; 3 a 7, quienes trabajan de verdad
        }
        for (uint32 e; e < 47; ++e) {
            uint256 u = moneda.presupuesto(e);
            Pago[] memory p = new Pago[](e == 0 ? 4 : 8);
            for (uint256 i; i < p.length; ++i) {
                p[i] = Pago(g[i], i < 3 ? 1 : (17 * u - 3) / 5, 0);
            }
            if (e == 0) p[3] = Pago(carla, 17 * u - 3, 0); // los demás todavía no estaban: cobra alguien que luego se fue
            _pagarEpoca(e, u, 0, p);
        }
        vm.warp(GENESIS + 365 * DIA);
        _vivas(0, 9);
        vm.warp(GENESIS + 365 * DIA + 1);
        for (uint256 i; i < 3; ++i) {
            vm.prank(g[i]);
            liq.aspirar(i);
            vm.prank(g[3 + i]);
            liq.aspirar(i); // quien trabaja se pone por delante
            vm.prank(g[i]);
            vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 3; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), g[3 + i]);
            assertEq(caja.ganado(g[i]), 47);
        }
    }

    function _dos(address a, uint256 x, address b, uint256 y) private pure returns (Pago[] memory p) {
        p = new Pago[](2);
        p[0] = Pago(a, x, 0);
        p[1] = Pago(b, y, 0);
    }

    // ------------------------------------------------------------ 4. «si la red lleva mas de 240 DIA parada»

    /// Basta una semana si la siguiente sin pagar empezó hace más de 240 DIA: son 207 desde el último pago, en el mejor caso.
    function test_la_red_cuenta_como_parada_a_los_207_dia_del_ultimo_pago() public {
        for (uint32 e; e < 19; ++e) {
            _pagarEpoca(e, 1e18, 0, e == 0 ? _dos(ana, 1e18, berto, 16e18) : _uno(berto, 17e18, 0));
        }
        uint256 ultimoPago = block.timestamp;
        assertEq(caja.semanas(ana), 1);
        for (uint256 k; k < 4; ++k) {
            vm.warp(ultimoPago + k * 50 * DIA);
            _vivas(0, 9);
        }
        vm.warp(ultimoPago + 207 * DIA);
        _vivas(0, 9);
        vm.prank(ana);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector); // 19 pagadas: harían falta 11 semanas
        liq.aspirar(0);
        vm.warp(ultimoPago + 207 * DIA + 1);
        vm.prank(ana);
        liq.aspirar(0);
    }

    /// Y sigue contando como parada mientras se pone al día, aunque pague una semana cada 3 DIA.
    function test_una_red_que_paga_cada_3_dia_puede_contar_como_parada() public {
        for (uint32 e; e < 19; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(berto, 17e18, 0));
        }
        for (uint256 t = 200; t <= 500; t += 50) {
            vm.warp(GENESIS + t * DIA);
            _vivas(0, 9);
        }
        for (uint32 e = 19; e < 50; ++e) {
            _pagarEpoca(e, 1e18, 0, e == 19 ? _uno(ana, 17e18, 0) : _uno(berto, 17e18, 0));
            if (e % 10 == 0) _vivas(0, 9);
        }
        assertEq(block.timestamp, GENESIS + 593 * DIA, "31 pagos en 93 DIA");
        assertEq(caja.semanas(ana), 1);
        _vivas(0, 9);
        vm.prank(ana); // 50 pagadas: harían falta 26 semanas
        liq.aspirar(0);
    }

    // ------------------------------------------------------------ 5. «una vez por semana, con un límite semanal»

    /// Se crea una vez por semana de trabajo, no de calendario: tras un parón se crean tres semanas enteras en 7 DIA.
    function test_en_7_dia_se_puede_crear_lo_de_tres_semanas() public {
        _madurar(20);
        uint256 t = block.timestamp;
        uint256 suma;
        for (uint32 e = 18; e < 21; ++e) {
            uint256 u = moneda.presupuesto(e);
            suma += 20 * u;
            _publicar(_informe(e, u, 0, "raiz"), SEIS);
            if (e == 18) t = block.timestamp + 3 * DIA;
            _finalizar();
        }
        assertEq(block.timestamp - t, 6 * DIA);
        assertEq(moneda.acunado(), suma);
        assertGt(suma, 2 * 20 * moneda.presupuesto(20));
    }

    // ------------------------------------------------------------ 6. sucesos que faltan

    /// Un informe olvidado que se cambia por otro desaparece sin aviso: quien siga los avisos ve dos `Publicado` y ningún
    /// final para el primero.
    function test_un_informe_reemplazado_desaparece_sin_aviso() public {
        _madurar(0);
        _publicar(_informe(0, 1e18, 0, "uno"), SEIS);
        (, bytes32 viejo, uint40 fin) = liq.pendiente();
        vm.warp(fin + 30 * DIA + 1);
        vm.recordLogs();
        _publicar(_informe(0, 1e18, 0, "dos"), SEIS);
        Vm.Log[] memory l = vm.getRecordedLogs();
        assertEq(l.length, 1);
        assertEq(l[0].topics[0], Liquidador.Publicado.selector);
        assertTrue(l[0].topics[1] != viejo, "del viejo no se dice nada");
    }

    /// Aceptar un nombramiento no deja aviso ni se puede leer: solo se sabe si la acción del Fondo falla, 7 DIA después.
    function test_aceptar_un_nombramiento_no_se_ve_en_ningun_sitio() public {
        vm.recordLogs();
        _acepta(ana);
        assertEq(vm.getRecordedLogs().length, 0);
        string memory abi_ = vm.readFile("./abi/Liquidador.json");
        assertFalse(vm.contains(abi_, "acepta"));
        assertFalse(vm.contains(abi_, "proximoNombramiento"));

        Liquidador.Accion memory a =
            _accion(address(liq), abi.encodeCall(liq.nombrar, (8, _titular(8), berto)), "sin preguntar");
        _programar(a, SEIS); // nada avisa de que berto no ha aceptado
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
    }

    /// La fecha con la que nace la moneda no sale en ningún aviso: solo se anuncia cuando la empresa la adelanta.
    function test_la_fecha_de_apertura_de_nacimiento_no_se_avisa() public {
        address[9] memory nueve = _nueve();
        vm.recordLogs();
        new Liquidador("X", "X", empresa, nueve, block.timestamp, DIA, 0, block.timestamp + 365 * DIA);
        Vm.Log[] memory l = vm.getRecordedLogs();
        for (uint256 i; i < l.length; ++i) {
            assertTrue(l[i].topics[0] != Moneda.AperturaAnunciada.selector);
        }
    }

    // ------------------------------------------------------------ 7. bordes con los valores más grandes

    /// Con el DIA de verdad, los relojes de 40 bits no dan la vuelta en 34.000 años; con el DIA más grande que admite el
    /// constructor (unos 47 años) el plazo de una silla nueva sí la da y nace caducada.
    function test_los_relojes_de_40_bits() public {
        uint256 dia = (type(uint40).max - block.timestamp) / 731;
        address[9] memory nueve = _nueve();
        vm.expectRevert();
        new Liquidador("X", "X", empresa, nueve, block.timestamp, dia + 1, 0, 0);
        _desplegar(dia, 0);
        assertGt(dia, 47 * 365 days);
        _pagarEpoca(0, 1e18, 0, _uno(ana, 17e18, 0));
        vm.warp(GENESIS + 367 * dia); // las cuatro primeras, caducadas y calladas
        vm.prank(ana);
        liq.aspirar(0);
        vm.warp(block.timestamp + 7 * dia);
        liq.ocupar(0);
        (, uint40 hasta,,) = liq.asiento(0);
        assertLt(hasta, block.timestamp, "ha dado la vuelta");
        assertGt((uint256(type(uint40).max) - 1_800_000_000) / 365 days, 34_000, "con 86.400 no pasa");
    }

    /// Una moneda abierta y la misma cerrada: lo destruido con 0 a 10 wei de uso y con todo el tope.
    function test_redondeo_de_lo_destruido() public view {
        uint8[11] memory abierta = [0, 0, 0, 0, 1, 1, 1, 2, 2, 2, 3];
        uint32 cerrada = 0;
        uint32 lejos = 60;
        for (uint256 x; x < 11; ++x) {
            assertEq(caja.quemaDe(lejos, x), abierta[x]);
            assertEq(caja.quemaDe(cerrada, x), x);
        }
        uint256 tope = moneda.CAP();
        assertEq(caja.quemaDe(lejos, tope), tope * 3 / 10);
        assertEq(caja.quemaDe(cerrada, type(uint256).max), type(uint256).max);
        // La última época que terminará cerrada y la primera que terminará abierta: 365 = 52 * 7 + 1.
        assertEq(caja.quemaDe(51, 1000), 1000);
        assertEq(caja.quemaDe(52, 1000), 300);
        assertEq(caja.quemaDe(type(uint32).max, 1000), 300);
    }
}

