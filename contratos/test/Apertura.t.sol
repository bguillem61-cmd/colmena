// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {Boveda} from "../src/Boveda.sol";
import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Base} from "./Base.sol";
import {CarteraDeContrato} from "./Moneda.t.sol";

/// @dev La moneda definitiva nace cerrada y con la fecha de apertura escrita. La empresa solo puede adelantarla.
/// Quién puede enviar qué a quién, cerrada y abierta, está entero en la tabla de Ensayo.t.sol.
contract AperturaTest is Base {
    address ana;
    address berto;
    address[9] sillas;
    uint256 maxima;

    function setUp() public {
        _desplegar(86400, 0, 365);
        maxima = GENESIS + 365 * DIA;
        ana = _persona("ana");
        berto = _persona("berto");
        sillas = _nueve();
    }

    // ------------------------------------------------------------ nacimiento

    function test_nace_cerrada_y_con_fecha() public view {
        assertEq(moneda.apertura(), maxima);
        assertEq(moneda.FIN(), 0);
        assertFalse(moneda.abiertaEn(0));
        assertFalse(moneda.abiertaEn(block.timestamp));
        assertFalse(moneda.abiertaEn(maxima - 1));
        assertTrue(moneda.abiertaEn(maxima));
        assertTrue(moneda.abiertaEn(type(uint256).max));
    }

    function _nueva(uint256 genesis, uint256 fin, uint256 apertura) private returns (Liquidador) {
        return new Liquidador("X", "X", empresa, sillas, genesis, DIA, fin, apertura);
    }

    /// O 0, que es nacer abierta, o una fecha de los 365 DIA que siguen al comienzo. Así nadie la deja cerrada más tiempo,
    /// ni nace abierta por escribir una duración donde va una fecha.
    function test_la_fecha_de_apertura_tiene_que_ser_sensata() public {
        uint256 g = block.timestamp + 10;
        uint256[6] memory malas = [uint256(1), 365 * DIA, g - 1, g, g + 365 * DIA + 1, type(uint256).max];
        for (uint256 i; i < malas.length; ++i) {
            vm.expectRevert(Liquidador.AperturaInvalida.selector);
            _nueva(g, 0, malas[i]);
        }
        assertEq(_nueva(g, 0, g + 1).MONEDA().apertura(), g + 1);
        assertEq(_nueva(g, 0, g + 365 * DIA).MONEDA().apertura(), g + 365 * DIA);
        assertTrue(_nueva(g, 0, 0).MONEDA().abiertaEn(0));
    }

    /// Un ensayo no se abre nunca, así que no admite fecha.
    function test_un_ensayo_no_admite_fecha_de_apertura() public {
        uint256 g = block.timestamp;
        vm.expectRevert(Liquidador.AperturaInvalida.selector);
        _nueva(g, g + 100 * DIA, 1);
        vm.expectRevert(Liquidador.AperturaInvalida.selector);
        _nueva(g, g + 100 * DIA, g + 365 * DIA);
        Moneda m = _nueva(g, g + 100 * DIA, 0).MONEDA();
        assertFalse(m.abiertaEn(0));
        assertFalse(m.abiertaEn(g + 50 * DIA));
        assertFalse(m.abiertaEn(type(uint256).max));
    }

    // ------------------------------------------------------------ cerrada

    /// Ni a otra persona, ni a uno mismo, ni a ningún contrato que no sea la Caja, ni siquiera cero monedas.
    function test_cerrada_no_llega_a_nadie() public {
        _ganar(ana, 1e18);
        address[8] memory a =
            [berto, ana, empresa, address(moneda), address(boveda), address(fondo), address(liq), address(1)];
        uint256 hasta = type(uint256).max;
        for (uint256 i; i < a.length; ++i) {
            for (uint256 v; v < 2; ++v) {
                vm.prank(ana);
                vm.expectRevert(Moneda.TodaviaCerrada.selector);
                moneda.transfer(a[i], v);
                bytes memory f = _autorizacion(ana, a[i], v, 0, hasta, "n");
                vm.expectRevert(Moneda.TodaviaCerrada.selector);
                moneda.transferWithAuthorization(ana, a[i], v, 0, hasta, "n", f);
                vm.prank(ana);
                vm.expectRevert(Moneda.PermisoProhibido.selector);
                moneda.approve(a[i], v);
            }
            vm.prank(a[i]);
            vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InsufficientAllowance.selector, a[i], 0, 1));
            moneda.transferFrom(ana, address(caja), 1);
        }
        vm.prank(ana);
        vm.expectRevert(Moneda.PermisoProhibido.selector);
        moneda.approve(address(caja), 1);
        vm.prank(ana);
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InvalidReceiver.selector, address(0)));
        moneda.transfer(address(0), 1);
        assertFalse(moneda.authorizationState(ana, "n"), "un envio rechazado no gasta su numero");
        assertEq(moneda.balanceOf(ana), 17e18);
    }

    function test_cerrada_se_cobra_se_recarga_y_se_destruye() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), 1e18);
        uint256 hasta = block.timestamp + 900;
        bytes memory f = _autorizacion(ana, address(caja), 2e18, 0, hasta, "n");
        vm.prank(cualquiera);
        moneda.transferWithAuthorization(ana, address(caja), 2e18, 0, hasta, "n", f);
        vm.prank(ana);
        moneda.burn(3e18);
        assertEq(moneda.balanceOf(ana), v - 6e18);
        assertEq(moneda.cargado(ana), 3e18);
        assertEq(caja.disponible(), 3e18);
    }

    /// Aunque nueve sillas firmen que a berto le toca lo que recargó ana, su bote no lo tiene: se destruyó entero. Tampoco
    /// lo cobra después de abrirse.
    function test_cerrada_ni_con_cuentas_falsas_de_las_nueve_sillas() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, _uno(berto, 17e18, v));
        _madurar(1);
        _publicar(_informe(1, 1e18, v, raiz), TODAS);
        _finalizar();
        (, uint256 resto) = caja.epocas(1);
        assertEq(resto, 17e18, "solo lo nuevo");
        assertEq(caja.disponible(), 0);
        for (uint256 i; i < 2; ++i) {
            vm.expectRevert(); // resta por debajo de cero
            caja.cobrar(c);
            vm.warp(maxima);
        }
        assertEq(moneda.balanceOf(berto), 0);
    }

    // ------------------------------------------------------------ abrirla

    /// Prueba ahora mismo las tres formas de enviar, y dar permiso, sin dejar rastro.
    function _seEnvia(bool esperado) private {
        uint256 foto = vm.snapshotState();
        assertEq(moneda.abiertaEn(block.timestamp), esperado);
        bytes memory cerrada = abi.encodeWithSelector(Moneda.TodaviaCerrada.selector);
        uint256 hasta = block.timestamp + 1;
        bytes memory f = _autorizacion(ana, berto, 2, 0, hasta, "n");
        bytes memory datos = abi.encodeCall(moneda.transferWithAuthorization, (ana, berto, 2, 0, hasta, "n", f));
        _llamar(ana, abi.encodeCall(moneda.transfer, (berto, 1)), esperado, cerrada);
        _llamar(cualquiera, datos, esperado, cerrada);
        bytes memory prohibido = abi.encodeWithSelector(Moneda.PermisoProhibido.selector);
        _llamar(ana, abi.encodeCall(moneda.approve, (cualquiera, 3)), esperado, prohibido);
        bytes memory sin = abi.encodeWithSelector(IERC20Errors.ERC20InsufficientAllowance.selector, cualquiera, 0, 3);
        _llamar(cualquiera, abi.encodeCall(moneda.transferFrom, (ana, berto, 3)), esperado, sin);
        assertEq(moneda.balanceOf(berto), esperado ? 6 : 0);
        vm.revertToState(foto);
    }

    function _llamar(address quien, bytes memory datos, bool esperado, bytes memory motivo) private {
        vm.prank(quien);
        (bool bien, bytes memory r) = address(moneda).call(datos);
        assertEq(bien, esperado);
        if (!bien) assertEq(r, motivo);
    }

    function test_se_abre_sola_en_su_segundo_aunque_la_empresa_no_exista() public {
        _ganar(ana, 1e18);
        _seEnvia(false);
        vm.warp(maxima - 1);
        _seEnvia(false);
        vm.warp(maxima);
        _seEnvia(true);
        vm.warp(maxima + 36500 * DIA);
        _seEnvia(true);
        assertEq(moneda.apertura(), maxima);
    }

    function test_la_empresa_la_adelanta_con_7_dia_de_aviso() public {
        _ganar(ana, 1e18);
        uint256 t = block.timestamp;
        vm.expectEmit(address(moneda));
        emit Moneda.AperturaAnunciada(t + 7 * DIA);
        _anunciarApertura();
        assertEq(moneda.apertura(), t + 7 * DIA);
        _seEnvia(false);
        vm.warp(t + 7 * DIA - 1);
        _seEnvia(false);
        vm.warp(t + 7 * DIA);
        _seEnvia(true);
        vm.warp(maxima); // en la fecha de antes ya no pasa nada
        _seEnvia(true);
    }

    function _noSePuedeAbrir() private {
        uint256 antes = moneda.apertura();
        vm.prank(empresa);
        vm.expectRevert(Moneda.NoSePuedeAbrir.selector);
        moneda.abrir();
        assertEq(moneda.apertura(), antes);
    }

    function test_solo_una_vez() public {
        uint256 t = block.timestamp;
        _anunciarApertura();
        _noSePuedeAbrir(); // en el mismo segundo
        uint256[5] memory luego = [t + 1, t + 7 * DIA - 1, t + 7 * DIA, maxima, maxima + 1];
        for (uint256 i; i < luego.length; ++i) {
            vm.warp(luego[i]);
            _noSePuedeAbrir();
        }
        assertEq(moneda.apertura(), t + 7 * DIA);
    }

    /// Cuando le faltan 7 DIA o menos para abrirse sola, anunciarla no adelanta nada y el aviso diría una fecha falsa.
    function test_en_los_ultimos_7_dia_ya_no_se_puede() public {
        uint256 foto = vm.snapshotState();
        vm.warp(maxima - 7 * DIA - 1);
        _anunciarApertura();
        assertEq(moneda.apertura(), maxima - 1);
        vm.revertToState(foto);
        uint256[4] memory tarde = [maxima - 7 * DIA, maxima - 1, maxima, maxima + 3650 * DIA];
        for (uint256 i; i < tarde.length; ++i) {
            vm.warp(tarde[i]);
            _noSePuedeAbrir();
        }
        assertEq(moneda.apertura(), maxima);
    }

    function test_no_se_abre_un_ensayo_ni_lo_que_nacio_abierto() public {
        _desplegar(1800, 1000);
        _noSePuedeAbrir();
        _desplegar(1800, 0);
        _noSePuedeAbrir();
    }

    /// Se puede anunciar antes de que empiece la primera época.
    function test_antes_del_comienzo_tambien() public {
        uint256 g = block.timestamp + 60 * DIA;
        _usar(new Liquidador("X", "X", empresa, sillas, g, DIA, 0, g + 365 * DIA));
        _anunciarApertura();
        assertEq(moneda.apertura(), g - 53 * DIA);
    }

    /// Ni las nueve sillas de acuerdo, ni el Fondo con su plazo cumplido. Los demás intrusos, en Permisos.t.sol.
    function test_ni_las_nueve_sillas_ni_el_fondo_la_abren() public {
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.abrir, ()), "abrir");
        _programar(a, TODAS);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Moneda.NoAutorizado.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        assertEq(moneda.apertura(), maxima);
    }

    /// La cuenta de la empresa puede ser una cartera de varias firmas.
    function test_la_empresa_puede_ser_un_contrato() public {
        CarteraDeContrato c = new CarteraDeContrato(ana);
        uint256 g = block.timestamp;
        _usar(new Liquidador("X", "X", address(c), sillas, g, DIA, 0, g + 365 * DIA));
        vm.prank(ana);
        vm.expectRevert(Moneda.NoAutorizado.selector);
        moneda.abrir();
        vm.prank(ana);
        c.llamar(address(moneda), abi.encodeCall(moneda.abrir, ()));
        assertEq(moneda.apertura(), g + 7 * DIA);
    }

    /// Anunciarla no cambia la respuesta de ningún momento anterior a dentro de 7 DIA: ni lo pasado ni la época en marcha.
    /// Desde ahí, abierta para siempre.
    function testFuzz_anunciar_no_cambia_lo_ya_sabido(uint256 ahora, uint256 t) public {
        ahora = bound(ahora, GENESIS, maxima - 7 * DIA - 1);
        t = bound(t, 0, 2 * maxima);
        vm.warp(ahora);
        bool antes = moneda.abiertaEn(t);
        _anunciarApertura();
        assertEq(moneda.abiertaEn(t), t >= ahora + 7 * DIA);
        if (t < ahora + 7 * DIA) assertEq(moneda.abiertaEn(t), antes);
        if (antes) assertTrue(moneda.abiertaEn(t), "nunca se cierra");
    }

    // ------------------------------------------------------------ lo gastado

    function _recargarTodo() private returns (uint256 v) {
        v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
    }

    function _pagarConUso(uint32 e, uint256 uso) private returns (uint256 destruido) {
        uint256 antes = moneda.acunado() - moneda.totalSupply();
        (, bytes32 raiz) = _cobros(e, _uno(berto, 17e18, 0));
        _madurar(e);
        _publicar(_informe(e, 1e18, uso, raiz), SEIS);
        _finalizar();
        return moneda.acunado() - moneda.totalSupply() - antes;
    }

    /// Manda cómo estaba la moneda al terminar la época. Si se abre en ese mismo segundo, cuenta como abierta.
    function test_gasto_en_la_epoca_en_que_se_abre() public {
        _recargarTodo();
        uint256 foto = vm.snapshotState();
        vm.warp(moneda.inicioDeEpoca(10));
        _anunciarApertura();
        assertEq(moneda.apertura(), moneda.inicioDeEpoca(11));
        assertEq(caja.quemaDe(9, 1000), 1000);
        assertEq(caja.quemaDe(10, 1000), 300);
        assertEq(_pagarConUso(9, 1e18), 1e18);
        assertEq(_pagarConUso(10, 10e18), 3e18);
        assertEq(caja.comprometido(), 2 * 17e18 + 7e18);

        // Anunciada un segundo después: la 10 termina cerrada.
        vm.revertToState(foto);
        vm.warp(moneda.inicioDeEpoca(10) + 1);
        _anunciarApertura();
        assertEq(caja.quemaDe(10, 1000), 1000);
        assertEq(caja.quemaDe(11, 1000), 300);
        assertEq(_pagarConUso(10, 10e18), 10e18);
        assertEq(_pagarConUso(11, 5e18), 1.5e18);
        assertEq(caja.comprometido(), 2 * 17e18 + 3.5e18);
    }

    /// Unas mismas cuentas destruyen siempre lo mismo: las publiquen cuando las publiquen, y aunque la apertura se anuncie
    /// o llegue mientras esperan.
    function test_lo_destruido_no_depende_de_cuando_se_publica() public {
        _recargarTodo();
        _madurar(3);
        (, bytes32 raiz) = _cobros(3, _uno(berto, 17e18, 0));
        Liquidador.Informe memory r = _informe(3, 1e18, 10e18, raiz);
        uint256 foto = vm.snapshotState();
        for (uint256 caso; caso < 5; ++caso) {
            if (caso == 3) _anunciarApertura(); // anunciada antes de publicar
            if (caso == 4) vm.warp(maxima + 100 * DIA); // publicada con la moneda ya abierta
            _publicar(r, SEIS);
            if (caso == 1 || caso == 2) _anunciarApertura(); // anunciada entre publicar y finalizar
            if (caso == 2) vm.warp(moneda.apertura()); // finalizada en el segundo en que se abre
            _finalizar();
            assertEq(moneda.acunado() - moneda.totalSupply(), 10e18);
            assertEq(caja.comprometido(), 17e18);
            vm.revertToState(foto);
        }
    }

    /// La respuesta de una época ya no cambia en cuanto pasa su primer segundo: quien trabaja en ella sabe a qué atenerse.
    function testFuzz_una_epoca_empezada_ya_no_cambia(uint32 e, uint256 segundo, uint256 cuando) public {
        e = uint32(bound(e, 0, 50));
        vm.warp(moneda.inicioDeEpoca(e) + bound(segundo, 1, 7 * DIA));
        uint256 q = caja.quemaDe(e, 1000);
        cuando = bound(cuando, block.timestamp, maxima - 7 * DIA - 1);
        vm.warp(cuando);
        _anunciarApertura();
        assertEq(caja.quemaDe(e, 1000), q);
    }

    // ------------------------------------------------------------ firmas y permisos al abrirse

    /// Una firma hecha con la moneda cerrada vale al abrirse si no ha caducado. Por eso los programas no la piden antes.
    function test_una_firma_de_antes_despierta_al_abrirse() public {
        _ganar(ana, 1e18);
        bytes memory larga = _autorizacion(ana, berto, 5, 0, maxima + 1, "larga");
        bytes memory corta = _autorizacion(ana, berto, 7, 0, maxima, "corta");
        vm.warp(maxima - 1);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        moneda.transferWithAuthorization(ana, berto, 5, 0, maxima + 1, "larga", larga);
        vm.warp(maxima);
        vm.expectRevert(Moneda.AutorizacionFueraDeHora.selector);
        moneda.transferWithAuthorization(ana, berto, 7, 0, maxima, "corta", corta);
        moneda.transferWithAuthorization(ana, berto, 5, 0, maxima + 1, "larga", larga);
        assertEq(moneda.balanceOf(berto), 5);
    }

    function test_abierta_el_fondo_sigue_sin_dar_permisos() public {
        vm.warp(maxima);
        vm.prank(address(fondo));
        vm.expectRevert(Moneda.PermisoProhibido.selector);
        moneda.approve(ana, 1);
        vm.prank(ana);
        moneda.approve(berto, 1);
        assertEq(moneda.allowance(ana, berto), 1);
    }

    // ------------------------------------------------------------ Bóveda y Fondo

    /// Abrirla el primer día no adelanta ni un segundo la parte de la empresa.
    function test_abrir_no_adelanta_la_parte_de_la_empresa() public {
        _anunciarApertura();
        _ganar(ana, 1e18);
        uint256 llegada = block.timestamp;
        assertTrue(moneda.abiertaEn(llegada));
        uint256[2] memory antes = [llegada, llegada + 365 * DIA - 1];
        for (uint256 i; i < 2; ++i) {
            vm.warp(antes[i]);
            vm.prank(empresa);
            vm.expectRevert(Boveda.NadaQueLiberar.selector);
            boveda.liberar();
        }
        vm.warp(llegada + 365 * DIA);
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 2e18);
    }

    /// El candado nunca retiene la Bóveda: lo primero que puede entregar cumple su plazo 405 DIA después del comienzo, y la
    /// moneda se abre como muy tarde a los 365.
    function test_la_boveda_no_choca_nunca_con_el_candado() public {
        _ganar(ana, 1e18); // lo antes que permite el contrato
        assertEq(block.timestamp, GENESIS + 40 * DIA);
        vm.warp(GENESIS + 405 * DIA - 1);
        assertEq(boveda.liberable(), 0);
        assertTrue(moneda.abiertaEn(block.timestamp));
        vm.warp(GENESIS + 405 * DIA);
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 2e18);
    }

    /// Cerrada, el Fondo solo puede recargar y destruir. Un pago anunciado entonces vale si se abre dentro de su plazo.
    function test_el_fondo_paga_cuando_se_abre() public {
        _ganar(ana, 1e18);
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (berto, 5)), "pago");
        _programar(a, SEIS);
        _porElFondo(address(moneda), abi.encodeCall(moneda.transfer, (address(caja), 3)), "recargar");
        _porElFondo(address(moneda), abi.encodeCall(moneda.burn, (4)), "destruir");
        assertEq(moneda.cargado(address(fondo)), 3);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        _anunciarApertura();
        vm.warp(moneda.apertura() - 1);
        vm.expectRevert(Moneda.TodaviaCerrada.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.warp(block.timestamp + 1);
        _ejecutar(a);
        assertEq(moneda.balanceOf(berto), 5);
        assertEq(moneda.balanceOf(address(fondo)), 1e18 - 12);
    }
}
