// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Una cuenta de cobro que es un contrato y puede cambiar de manos entera, con la moneda cerrada.
contract Hucha {
    Moneda immutable MONEDA;
    address public dueno;
    uint256 public precio;

    constructor(Moneda m) {
        MONEDA = m;
        dueno = msg.sender;
    }

    function poner(uint256 p) external {
        require(msg.sender == dueno);
        precio = p;
    }

    function comprar() external payable {
        require(precio != 0 && msg.value == precio);
        address antes = dueno;
        (dueno, precio) = (msg.sender, 0);
        payable(antes).transfer(msg.value);
    }

    function sacar() external {
        require(msg.sender == dueno);
        MONEDA.transfer(dueno, MONEDA.balanceOf(address(this)));
    }
}

/// @dev Lo que sigue siendo posible, escrito para que nadie se lleve una sorpresa. Está contado en LEEME.md.
contract LimitesTest is Base {
    address ana;
    address berto;
    address ladron;

    function setUp() public {
        _desplegar(86400, 0, 365);
        ana = _persona("ana");
        berto = _persona("berto");
        ladron = _persona("ladron");
    }

    /// Seis llaves robadas y tres sillas honradas que vetan. Si una de esas tres tiene una petición de otra persona ya
    /// cumplida, el ladrón la ocupa justo antes de que entre el veto: la firma de esa silla ya no vale, el veto entero falla
    /// y en ese mismo segundo finaliza. Por eso se veta el primer día y se ocupan las sillas en cuanto se cumplen los 7 DIA.
    function test_limite_ocupar_a_tiempo_tumba_un_veto_de_tres() public {
        _pagarEpoca(0, 1e18, 0, _uno(ana, 17e18, 0));
        // La silla 0, honrada, calla más de 60 DIA; ana la pide y pasan los 7 DIA. Nadie la ocupa todavía.
        vm.warp(block.timestamp + 61 * DIA);
        for (uint256 i = 1; i < 9; ++i) {
            vm.prank(_titular(i));
            liq.presente();
        }
        vm.prank(ana);
        liq.aspirar(0);
        vm.warp(block.timestamp + 7 * DIA);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, _uno(ladron, 17e18, 0));
        _publicar(_informe(1, 1e18, 0, raiz), 0x1f8);
        (,, uint40 fin) = liq.pendiente();
        bytes[] memory veto = _firmas(liq.resumenVeto(), 0x7); // la silla 0 ha vuelto y firma, pero su firma aún no ha entrado
        vm.warp(fin);
        vm.startPrank(ladron);
        liq.ocupar(0);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.vetar(veto);
        liq.finalizar();
        caja.cobrar(c);
        vm.stopPrank();
        assertEq(moneda.balanceOf(ladron), 17e18);
    }

    /// Cerrada, la moneda no se puede enviar a otra persona. Pero una cuenta de cobro puede ser un contrato, y un contrato
    /// puede cambiar de dueño con lo que tenga dentro. Los contratos de aquí no lo ven: lo impide el programa, que mientras
    /// dure el candado pide a cada cuenta de cobro una firma de llave normal.
    function test_limite_cerrada_una_cuenta_que_es_un_contrato_cambia_de_dueno() public {
        vm.prank(ana);
        Hucha h = new Hucha(moneda);
        _pagarEpoca(0, 1e18, 0, _uno(address(h), 17e18, 0));
        assertFalse(moneda.abiertaEn(block.timestamp));
        vm.prank(ana);
        h.poner(1 ether);
        vm.deal(berto, 1 ether);
        vm.prank(berto);
        h.comprar{value: 1 ether}();
        assertEq(ana.balance, 1 ether);
        vm.warp(moneda.apertura());
        vm.prank(berto);
        h.sacar();
        assertEq(moneda.balanceOf(berto), 17e18);
    }

    /// Si las hojas suman menos que el bote, lo que falta queda apartado para siempre: ni se cobra ni vuelve a estar
    /// disponible. Los puestos comprueban la suma antes de firmar.
    function test_limite_lo_que_no_reparten_las_hojas_queda_atrapado() public {
        _pagarEpoca(0, 1e18, 0, _uno(ana, 10e18, 0)); // faltan 7
        assertEq(caja.comprometido(), 7e18);
        assertEq(caja.disponible(), 0);
        (, uint256 resto) = caja.epocas(0);
        assertEq(resto, 7e18);
    }

    /// Quien entrega el informe elige qué seis firmas lleva. Si siempre deja fuera a las mismas tres, esas sillas parecen
    /// calladas aunque sus dueños firmen: tres cuentas con una sola semana cobrada se sientan el día 67 y ya pueden vetarlo
    /// todo. Se evita dando señales (`presente`) cada pocas semanas, sin esperar a que otro entregue tu firma.
    function test_limite_dejar_fuera_siempre_las_mismas_tres_firmas_da_tres_sillas_el_dia_67() public {
        address[3] memory h = [_persona("h0"), _persona("h1"), _persona("h2")];
        Pago[] memory p = new Pago[](4);
        for (uint256 i; i < 3; ++i) {
            p[i] = Pago(h[i], 1, 0);
        }
        p[3] = Pago(_persona("ana"), 17e18 - 3, 0);
        _pagarEpoca(0, 1e18, 0, p); // las nueve firmaron; se entregan las seis primeras
        uint32 e = 1;
        for (; block.timestamp <= GENESIS + 60 * DIA; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(_persona("ana"), 17e18, 0));
        }
        for (uint256 i; i < 3; ++i) {
            vm.prank(h[i]);
            liq.aspirar(6 + i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 3; ++i) {
            liq.ocupar(6 + i);
            assertEq(_titular(6 + i), h[i]);
            (,,, bool merito) = liq.asiento(6 + i);
            assertTrue(merito, "y ningun nombramiento las puede echar");
        }
        assertLe(block.timestamp, GENESIS + 70 * DIA);
        _madurar(e);
        _publicar(_informe(e, 1e18, 0, "raiz"), SEIS);
        _vetar(0x1c0);
        assertEq(liq.vetos(e), 1);
    }
}
