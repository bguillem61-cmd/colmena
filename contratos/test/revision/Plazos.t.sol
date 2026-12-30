// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Boveda} from "../../src/Boveda.sol";
import {Caja} from "../../src/Caja.sol";
import {Fondo} from "../../src/Fondo.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Lo que hacía bien el código y no vigilaba ninguna prueba: cada una falla con el cambio que se dice.
contract PlazosTest is Base {
    address ana;
    address berto;

    function setUp() public {
        ana = _persona("ana");
        berto = _persona("berto");
    }

    /// Falla si `Liberado` dijera el total entregado en vez de lo de esta vez.
    function test_cada_aviso_de_la_boveda_dice_solo_lo_suyo() public {
        _desplegar(86400, 0, 365);
        _ganar(ana, 1e18);
        uint256 t0 = block.timestamp;
        _ganar(ana, 3e18);
        uint256 t1 = block.timestamp;
        vm.warp(t0 + 365 * DIA);
        vm.expectEmit(address(boveda));
        emit Boveda.Liberado(2e18);
        boveda.liberar();
        vm.warp(t1 + 365 * DIA);
        vm.expectEmit(address(boveda));
        emit Boveda.Liberado(6e18);
        boveda.liberar();
    }

    /// Falla si la caducidad de una acción se contara en días de verdad y no en DIA.
    function test_una_accion_caduca_a_los_28_dia_tambien_con_un_dia_corto() public {
        _desplegar(1800, 0);
        _ganar(ana, 1e18);
        uint256 foto = vm.snapshotState();
        for (uint256 i; i < 2; ++i) {
            Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (berto, 1)), "pago");
            _programar(a, SEIS);
            vm.warp(block.timestamp + 35 * DIA + i);
            if (i == 1) vm.expectRevert(Fondo.AccionCaducada.selector);
            fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
            vm.revertToState(foto);
        }
    }

    /// Falla si `Acunado` dijera el total creado, o si `Cobrado` callara el uso o lo sumara a lo nuevo.
    function test_los_avisos_de_crear_y_cobrar_en_la_segunda_semana() public {
        _desplegar(86400, 0);
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, _uno(berto, 34e18, 7e18));
        _madurar(1);
        _publicar(_informe(1, 2e18, 10e18, raiz), SEIS);
        vm.warp(block.timestamp + 3 * DIA);
        vm.expectEmit(address(moneda));
        emit Moneda.Acunado(1, 40e18);
        liq.finalizar();
        vm.expectEmit(address(caja));
        emit Caja.Cobrado(1, berto, 34e18, 7e18);
        caja.cobrar(c);
    }

    /// Falla si alguno de los plazos se contara en días de verdad y no en DIA: Bóveda, ventana, aviso de apertura,
    /// silencio, plazo de silla, consentimiento y nombramientos, todo con un DIA de media hora.
    function test_todos_los_plazos_van_en_dia() public {
        _desplegar(1800, 0, 365);
        assertEq(boveda.BLOQUEO(), 365 * 1800);
        assertEq(fondo.getMinDelay(), 7 * 1800);
        uint256 t = block.timestamp;
        _anunciarApertura();
        assertEq(moneda.apertura(), t + 7 * 1800);

        _madurar(0);
        assertEq(block.timestamp, t + 37 * 1800);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(0, _uno(ana, 17e18, 0));
        _publicar(_informe(0, 1e18, 0, raiz), SEIS);
        (,, uint40 fin) = liq.pendiente();
        assertEq(fin, block.timestamp + 3 * 1800);
        _finalizar();
        caja.cobrar(c);

        // Callada: 60 DIA desde su última firma (sillas 0 a 5) o desde que nació (sillas 6 a 8).
        vm.warp(t + 60 * 1800);
        vm.prank(ana);
        vm.expectRevert(Liquidador.SillaOcupada.selector);
        liq.aspirar(8);
        vm.warp(t + 60 * 1800 + 1);
        vm.prank(ana);
        liq.aspirar(8);
        uint256 pedida = block.timestamp;
        uint256 foto = vm.snapshotState();
        vm.warp(pedida + 14 * 1800);
        (address espera,) = liq.aspirante(8);
        assertEq(espera, ana);
        vm.warp(pedida + 14 * 1800 + 1);
        (espera,) = liq.aspirante(8);
        assertEq(espera, address(0));
        vm.revertToState(foto);
        vm.warp(pedida + 7 * 1800 - 1);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(8);
        vm.warp(pedida + 7 * 1800);
        liq.ocupar(8);
        (address quien, uint40 hasta,,) = liq.asiento(8);
        assertEq(quien, ana);
        assertEq(hasta, block.timestamp + 365 * 1800);

        // Consentimiento de 60 DIA y un nombramiento cada 7 DIA.
        _acepta(berto);
        address otra = _persona("otra");
        vm.warp(block.timestamp + 60 * 1800);
        _acepta(otra);
        foto = vm.snapshotState();
        address siete = _titular(7);
        address seis = _titular(6);
        vm.warp(block.timestamp + 1);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        liq.nombrar(7, siete, berto);
        vm.revertToState(foto);
        vm.prank(address(fondo));
        liq.nombrar(7, siete, berto);
        vm.warp(block.timestamp + 7 * 1800 - 1);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.nombrar(6, seis, otra);
        vm.warp(block.timestamp + 1);
        vm.prank(address(fondo));
        liq.nombrar(6, seis, otra);
    }

    /// Y con los plazos del nacimiento: hasta cuándo se puede retrasar el comienzo, lo más tarde que se abre y las sillas.
    function test_los_plazos_del_nacimiento_van_en_dia() public {
        uint256 dia = 1800;
        address[9] memory a = _nueve();
        vm.warp(AHORA);
        uint256 g = block.timestamp + 60 * dia;
        vm.expectRevert(Liquidador.GenesisInvalido.selector);
        new Liquidador("X", "X", empresa, a, g + 1, dia, 0, 0);
        vm.expectRevert(Liquidador.AperturaInvalida.selector);
        new Liquidador("X", "X", empresa, a, g, dia, 0, g + 365 * dia + 1);
        Liquidador l = new Liquidador("X", "X", empresa, a, g, dia, 0, g + 365 * dia);
        for (uint256 i; i < 9; ++i) {
            (, uint40 hasta,,) = l.asiento(i);
            assertEq(hasta, g + (i < 4 ? 365 : i < 7 ? 548 : 731) * dia);
        }
    }

    /// Lo mismo con la salida de un bloqueo: 240 DIA de media hora, al segundo.
    function test_la_salida_de_un_bloqueo_va_en_dia() public {
        _desplegar(1800, 0, 365);
        for (uint32 e; e < 19; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(e == 0 ? ana : berto, 17e18, 0));
        }
        uint256 t = GENESIS + (19 * 7 + 240) * 1800;
        for (uint256 dia = 180; dia <= 373; dia += 193) {
            vm.warp(GENESIS + dia * 1800);
            _vivas(0, 9);
        }
        assertEq(block.timestamp, t);
        vm.prank(ana);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
        vm.warp(t + 1);
        vm.prank(ana);
        liq.aspirar(0);
    }
}
