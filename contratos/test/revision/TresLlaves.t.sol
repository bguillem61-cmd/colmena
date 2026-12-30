// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Base} from "../Base.sol";

/// @dev Quien roba tres llaves puede vetarlo todo, y mientras tanto nadie suma mérito. Antes el mérito contaba todas las
/// semanas cobradas, así que bastaba con unas cuentas que cobraran casi nada sin fallar ninguna para heredar, al caducar,
/// las sillas de los honrados: a los 372 o 555 DIA el ladrón tenía siete y se lo llevaba todo. Ahora solo cuentan hasta 3
/// de cada 5 semanas pagadas y después decide lo ganado: las heredan quienes han trabajado más, y la red vuelve.
contract TresLlavesTest is Base {
    uint256 constant SEMANAS_BUENAS = 4;
    address[] honrados; // gente que trabaja mucho, pero cada cual faltó una semana
    address[] suyas; // cuentas del ladrón: trabajan lo mínimo, pero no faltan nunca

    function setUp() public {
        _desplegar(86400, 0, 365);
        for (uint256 i; i < 12; ++i) {
            honrados.push(_trabajador(i));
        }
        for (uint256 i; i < 9; ++i) {
            suyas.push(_persona(string.concat("suya", vm.toString(i))));
        }
        for (uint32 e; e < SEMANAS_BUENAS; ++e) {
            _semanaBuena(e);
        }
    }

    /// Una semana normal. Cada cuenta del ladrón gana una moneda; los honrados se reparten el resto.
    function _semanaBuena(uint32 e) private {
        uint256 u = moneda.presupuesto(e);
        Pago[] memory p = new Pago[](suyas.length + honrados.length - 3);
        uint256 k;
        for (uint256 i; i < suyas.length; ++i) {
            p[k++] = Pago(suyas[i], 1e18, 0);
        }
        uint256 resto = 17 * u - suyas.length * 1e18;
        uint256 n = honrados.length - 3;
        for (uint256 i; i < honrados.length; ++i) {
            if (i % 4 == e) continue; // a este le tocaba faltar
            p[k++] = Pago(honrados[i], resto / n + (k == p.length ? resto % n : 0), 0);
        }
        _pagarEpoca(e, u, 0, p);
    }

    /// El ladrón veta todo con sus tres sillas hasta `t`. Las otras están vivas, son honradas y lo intentan todo.
    function _bloqueoHasta(uint256 t, uint256 robadas) private {
        uint32 e = moneda.proximaEpoca();
        while (block.timestamp < t) {
            uint256 sig = block.timestamp + 50 * DIA;
            vm.warp(sig < t ? sig : t);
            _vivas(0, 9);
            _madurar(e);
            _publicar(_informe(e, moneda.presupuesto(e), 0, "buenas"), TODAS & ~robadas);
            _vetar(robadas);
        }
        assertEq(moneda.proximaEpoca(), SEMANAS_BUENAS, "nadie ha cobrado nada mas");
    }

    /// Caducan las sillas de `desde` a `hasta`. Las cuentas del ladrón las piden primero y las honradas las adelantan.
    function _caducan(uint256 desde, uint256 hasta) private {
        for (uint256 i = desde; i < hasta; ++i) {
            vm.prank(suyas[i]);
            liq.aspirar(i);
        }
        for (uint256 i = desde; i < hasta; ++i) {
            assertGt(caja.semanas(suyas[i]), caja.semanas(honrados[i]), "las suyas no han faltado nunca");
            assertGt(liq.meritoDe(honrados[i]), liq.meritoDe(suyas[i]), "pero han trabajado menos");
            vm.prank(honrados[i]);
            liq.aspirar(i);
        }
        for (uint256 i = desde; i < hasta; ++i) {
            for (uint256 j; j < suyas.length; ++j) {
                vm.prank(suyas[j]);
                vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
                liq.aspirar(i);
            }
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i = desde; i < hasta; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), honrados[i]);
        }
    }

    /// Las sillas de cada servidor caducan en tres fechas distintas (despliegue/servidores.json: 0, 3 y 6; 1, 4 y 7; 2, 5
    /// y 8). Se robe el que se robe, a los 372 DIA el ladrón ya no llega a tres y los pagos vuelven.
    function test_se_robe_el_servidor_que_se_robe_la_red_vuelve_a_los_372_dia() public {
        uint256[3] memory servidores = [uint256(0x49), 0x92, 0x124];
        for (uint256 k; k < 3; ++k) {
            uint256 foto = vm.snapshotState();
            _bloqueoHasta(GENESIS + 365 * DIA + 1, servidores[k]);
            _caducan(0, 4);
            assertEq(block.timestamp, GENESIS + 372 * DIA + 1);
            _losPagosVuelven(servidores[k] & ~uint256(0xf));
            vm.revertToState(foto);
        }
    }

    /// Si las tres robadas fueran las que más tardan en caducar, la parada dura hasta los 555 DIA.
    function test_con_las_tres_ultimas_robadas_vuelve_a_los_555_dia() public {
        _bloqueoHasta(GENESIS + 365 * DIA + 1, 0x1c0);
        _caducan(0, 4);
        _bloqueoHasta(GENESIS + 548 * DIA + 1, 0x1c0);
        _caducan(4, 7);
        assertEq(block.timestamp, GENESIS + 555 * DIA + 1);
        _losPagosVuelven(0x180);
    }

    function _losPagosVuelven(uint256 robadas) private {
        uint32 e = moneda.proximaEpoca();
        uint256 u = moneda.presupuesto(e);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(e, _uno(honrados[11], 17 * u, 0));
        _publicar(_informe(e, u, 0, raiz), TODAS & ~robadas);
        bytes[] memory f = _firmas(liq.resumenVeto(), robadas);
        vm.expectPartialRevert(Liquidador.FaltanFirmas.selector);
        liq.vetar(f);
        _finalizar();
        caja.cobrar(c);
        assertEq(moneda.proximaEpoca(), e + 1);
    }

    /// LÍMITE. Hasta que caducan, las otras seis no pueden hacer nada aunque sepan desde el primer día qué llaves son: el
    /// nombramiento lo vetan las mismas tres, y confirmarlo pide ocho.
    function test_limite_seis_honradas_no_pueden_sacar_a_las_tres_robadas() public {
        address suplente = _persona("suplente");
        _acepta(suplente);
        bytes memory datos = abi.encodeCall(liq.nombrar, (6, _titular(6), suplente));
        _vetarAccion(_programar(_accion(address(liq), datos, "1"), 0x3f), 0x1c0);
        Liquidador.Accion memory firme = _accion(address(liq), datos, "2");
        firme.firme = true;
        bytes[] memory f = _firmas(liq.resumenAccion(firme), 0x3f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 6, 8));
        liq.programar(firme, f);
    }

    /// LÍMITE. Si nadie más pide las sillas que caducan, las suyas sí se sientan, con una sola moneda por semana. Con siete
    /// publican lo que quieran y nadie lo veta. Hace falta que haya gente que las pida: siete cuentas de confianza, o más.
    function test_limite_si_nadie_mas_las_pide_se_quedan_con_todo() public {
        uint256 robadas = 0x1c0;
        _bloqueoHasta(GENESIS + 365 * DIA + 1, robadas);
        for (uint256 i; i < 4; ++i) {
            vm.prank(suyas[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 4; ++i) {
            liq.ocupar(i);
        }
        uint32 e = moneda.proximaEpoca();
        uint256 u = moneda.presupuesto(e);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(e, _uno(cualquiera, 17 * u, 0));
        _publicar(_informe(e, u, 0, raiz), 0x1cf);
        bytes[] memory f = _firmas(liq.resumenVeto(), 0x30);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetar(f);
        _finalizar();
        caja.cobrar(c);
        assertEq(moneda.balanceOf(cualquiera), 17 * u);
    }
}
