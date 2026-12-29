// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Boveda} from "../src/Boveda.sol";
import {Base} from "./Base.sol";

contract BovedaTest is Base {
    address ana;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
    }

    function test_enlaces() public view {
        assertEq(boveda.LIQUIDADOR(), address(liq));
        assertEq(boveda.EMPRESA(), empresa);
        assertEq(boveda.BLOQUEO(), 365 * DIA);
    }

    function test_un_segundo_antes_no_y_en_punto_si() public {
        _ganar(ana, 1e18);
        uint256 llegada = block.timestamp;
        assertEq(moneda.balanceOf(address(boveda)), 2e18);
        assertEq(boveda.liberable(), 0);
        vm.expectRevert(Boveda.NadaQueLiberar.selector);
        boveda.liberar();

        vm.warp(llegada + 365 * DIA - 1);
        assertEq(boveda.liberable(), 0);
        vm.prank(empresa);
        vm.expectRevert(Boveda.NadaQueLiberar.selector);
        boveda.liberar();

        vm.warp(llegada + 365 * DIA);
        assertEq(boveda.liberable(), 2e18);
        vm.expectEmit(address(boveda));
        emit Boveda.Liberado(2e18);
        vm.prank(cualquiera); // lo envía cualquiera, pero cobra la empresa
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 2e18);
        assertEq(moneda.balanceOf(cualquiera), 0);
        assertEq(boveda.liberado(), 2e18);
        assertEq(boveda.liberable(), 0);
        vm.expectRevert(Boveda.NadaQueLiberar.selector);
        boveda.liberar();
    }

    /// Cada entrega lleva su propio reloj: cobrar la primera no adelanta la segunda.
    function test_cada_moneda_con_su_plazo() public {
        _ganar(ana, 1e18);
        uint256 t0 = block.timestamp;
        _ganar(ana, 3e18);
        uint256 t1 = block.timestamp;
        assertGt(t1, t0);
        vm.warp(t0 + 365 * DIA);
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 2e18);
        vm.warp(t1 + 365 * DIA - 1);
        assertEq(boveda.liberable(), 0);
        vm.warp(t1 + 365 * DIA);
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 8e18);
    }

    /// Un regalo a la Bóveda también espera sus 365 DIA, desde que se anota.
    function test_un_regalo_tambien_espera() public {
        uint256 v = _ganar(ana, 1e18);
        uint256 t0 = block.timestamp;
        vm.warp(t0 + 10 * DIA);
        vm.prank(ana);
        moneda.transfer(address(boveda), v);
        vm.warp(t0 + 20 * DIA);
        boveda.anotar();
        vm.warp(t0 + 365 * DIA);
        assertEq(boveda.liberable(), 2e18);
        vm.warp(t0 + 385 * DIA - 1);
        assertEq(boveda.liberable(), 2e18);
        vm.warp(t0 + 385 * DIA);
        assertEq(boveda.liberable(), 2e18 + v);
    }

    function test_anotar_sin_nada_nuevo_no_hace_nada() public {
        boveda.anotar();
        _ganar(ana, 1e18);
        uint256 t0 = block.timestamp;
        vm.warp(t0 + 364 * DIA);
        vm.record();
        vm.prank(cualquiera);
        boveda.anotar(); // no reinicia el plazo ni escribe nada
        (, bytes32[] memory escrito) = vm.accesses(address(boveda));
        assertEq(escrito.length, 0);
        vm.warp(t0 + 365 * DIA);
        boveda.liberar();
        boveda.anotar(); // ni cuenta dos veces lo ya entregado
        vm.warp(t0 + 3650 * DIA);
        assertEq(boveda.liberable(), 0);
        assertEq(moneda.balanceOf(empresa), 2e18);
    }

    /// Alguien llena la Bóveda de anotaciones de 1 wei para encarecer las lecturas: apenas se nota.
    function test_llenarla_de_anotaciones_no_la_bloquea() public {
        _ganar(ana, 1e18);
        uint256 t0 = block.timestamp;
        for (uint256 i = 1; i <= 3000; ++i) {
            vm.warp(t0 + i);
            vm.prank(ana);
            moneda.transfer(address(boveda), 1);
            boveda.anotar();
        }
        vm.warp(t0 + 365 * DIA + 1500);
        uint256 gas = gasleft();
        boveda.liberar();
        assertLt(gas - gasleft(), 250_000);
        assertEq(moneda.balanceOf(empresa), 2e18 + 1500);
    }

    /// Con un DIA tan largo que 365 DIA no caben desde 1970, la lectura contesta 0 en vez de fallar.
    function test_con_un_dia_larguisimo_no_falla() public {
        _desplegar(10_000_000, 0);
        _ganar(ana, 1e18);
        uint256 llegada = block.timestamp;
        assertLt(llegada, 365 * DIA);
        assertEq(boveda.liberable(), 0);
        vm.warp(llegada + 365 * DIA);
        assertEq(boveda.liberable(), 2e18);
    }

    /// Comparada con la cuenta más simple posible: sumar lo que llegó hace 365 DIA o más.
    /// forge-config: default.fuzz.runs = 200
    function testFuzz_igual_que_la_cuenta_simple(uint256 semilla) public {
        uint256[] memory hora = new uint256[](12);
        uint256[] memory cantidad = new uint256[](12);
        uint256 azar = semilla;
        for (uint32 e; e < 12; ++e) {
            azar = uint256(keccak256(abi.encode(azar)));
            vm.warp(block.timestamp + azar % (90 * DIA));
            uint256 u = 1 + (azar >> 128) % 1e21;
            _pagarEpoca(e, u, 0, _uno(ana, 17 * u, 0));
            (hora[e], cantidad[e]) = (block.timestamp, 2 * u);
            if (azar >> 64 & 1 == 0 && boveda.liberable() > 0) boveda.liberar();
            uint256 debido;
            for (uint256 i; i <= e; ++i) {
                if (hora[i] + 365 * DIA <= block.timestamp) debido += cantidad[i];
            }
            assertEq(boveda.liberable() + boveda.liberado(), debido);
            assertEq(moneda.balanceOf(empresa), boveda.liberado());
        }
    }
}
