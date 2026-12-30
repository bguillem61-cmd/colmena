// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {stdError} from "forge-std/StdError.sol";
import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {Caja} from "../src/Caja.sol";
import {Arbol, Base} from "./Base.sol";

contract CajaTest is Base {
    address ana;
    address berto;
    address carla;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
        berto = _persona("berto");
        carla = _persona("carla");
    }

    function _tres() private view returns (Pago[] memory p) {
        p = new Pago[](3);
        p[0] = Pago(ana, 10e18, 0);
        p[1] = Pago(berto, 5e18, 0);
        p[2] = Pago(carla, 2e18, 0);
    }

    /// Deja abierta la época con esas hojas, sin cobrar nada.
    function _abrir(uint32 e, uint256 u, uint256 uso, Pago[] memory p) private returns (Caja.Cobro[] memory c) {
        bytes32 raiz;
        (c, raiz) = _cobros(e, p);
        _madurar(e);
        _publicar(_informe(e, u, uso, raiz), SEIS);
        _finalizar();
    }

    function _solo(Caja.Cobro memory x) private pure returns (Caja.Cobro[] memory c) {
        c = new Caja.Cobro[](1);
        c[0] = x;
    }

    // ------------------------------------------------------------ abrir una época

    function test_abrir_solo_una_vez_y_con_raiz() public {
        _abrir(0, 1e18, 0, _tres());
        vm.startPrank(address(liq));
        vm.expectRevert(Caja.EpocaRepetida.selector);
        caja.abrirEpoca(0, "otra raiz", 0, 0);
        vm.expectRevert(Caja.RaizVacia.selector);
        caja.abrirEpoca(1, 0, 0, 0);
    }

    function test_abrir_avisa_de_todo() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        (, bytes32 raiz) = _cobros(1, _tres());
        _madurar(1);
        _publicar(_informe(1, 1e18, 10e18, raiz), SEIS);
        vm.warp(block.timestamp + 3 * DIA);
        vm.expectEmit(address(caja));
        emit Caja.EpocaAbierta(1, raiz, 17e18, 10e18, 3e18);
        liq.finalizar();
    }

    /// La Caja comprueba por su cuenta que tiene lo que promete, aunque el Liquidador se equivoque.
    function test_abrir_no_promete_lo_que_no_hay() public {
        _abrir(0, 1e18, 0, _tres());
        vm.startPrank(address(liq));
        vm.expectRevert(Caja.FondosInsuficientes.selector);
        caja.abrirEpoca(1, "raiz", 1, 0);
        // Con uso de más tampoco: destruiría monedas que son de otros.
        vm.expectRevert(Caja.FondosInsuficientes.selector);
        caja.abrirEpoca(1, "raiz", 0, 1e18);
        caja.abrirEpoca(1, "raiz", 0, 0);
    }

    function testFuzz_quema(uint32 e, uint256 uso) public {
        uso = bound(uso, 0, 1e27);
        uint256 q = caja.quemaDe(e, uso);
        assertEq(q, uso * 30 / 100);
        assertLe(q, uso);
        assertGe((uso - q) * 100, uso * 70, "quien contesta recibe al menos el 70 %");
        _desplegar(1800, 1000);
        assertEq(caja.quemaDe(e, uso), uso, "en un ensayo se destruye todo");
    }

    function test_uso_en_moneda_normal_30_destruido_70_a_quien_contesto() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        uint256 total = moneda.totalSupply();

        Pago[] memory p = new Pago[](2);
        p[0] = Pago(berto, 17e18, 0);
        p[1] = Pago(carla, 0, 7e18);
        Caja.Cobro[] memory c = _abrir(1, 1e18, 10e18, p);
        assertEq(moneda.totalSupply(), total + 20e18 - 3e18);
        assertEq(caja.comprometido(), 24e18);
        assertEq(caja.disponible(), v - 10e18);
        caja.cobrar(c);
        assertEq(moneda.balanceOf(berto), 17e18);
        assertEq(moneda.balanceOf(carla), 7e18);
        assertEq(caja.comprometido(), 0);
        assertEq(caja.semanas(carla), 0, "cobrar uso no da merito");
        assertEq(caja.ganado(carla), 0);
        assertEq(liq.meritoDe(carla), 0);
    }

    /// Se destruye hasta el último wei: 4 de uso son 1 destruido y 3 para quien contestó.
    function test_un_solo_wei_tambien_se_destruye() public {
        _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), 4);
        uint256 total = moneda.totalSupply();
        caja.cobrar(_abrir(1, 1, 4, _uno(berto, 17, 3)));
        assertEq(moneda.totalSupply(), total + 20 - 1);
        assertEq(moneda.balanceOf(berto), 20);
        assertEq(moneda.balanceOf(address(caja)), 0);
    }

    // ------------------------------------------------------------ cobrar

    function test_cobra_cualquiera_para_la_cuenta_de_la_hoja() public {
        Caja.Cobro[] memory c = _abrir(0, 1e18, 0, _tres());
        assertEq(caja.comprometido(), 17e18);
        (, uint256 resto) = caja.epocas(0);
        assertEq(resto, 17e18);
        vm.expectEmit(address(caja));
        emit Caja.Cobrado(0, ana, 10e18, 0);
        vm.prank(cualquiera);
        caja.cobrar(c);
        assertEq(moneda.balanceOf(ana), 10e18);
        assertEq(moneda.balanceOf(berto), 5e18);
        assertEq(moneda.balanceOf(carla), 2e18);
        assertEq(moneda.balanceOf(cualquiera), 0);
        assertEq(caja.comprometido(), 0);
        assertEq(caja.ganado(ana), 10e18);
        assertEq(caja.semanas(ana), 1);
        assertEq(liq.meritoDe(ana), 10e18); // con una sola época pagada todavía no cuentan las semanas
        assertTrue(caja.cobrada(0, ana));
        assertFalse(caja.cobrada(1, ana));
        assertFalse(caja.cobrada(0, cualquiera));
    }

    function test_cobrar_dos_veces_no_paga_dos_veces() public {
        Caja.Cobro[] memory c = _abrir(0, 1e18, 0, _tres());
        caja.cobrar(_solo(c[0]));
        caja.cobrar(_solo(c[0]));
        // Ni repetida en el mismo envío.
        Caja.Cobro[] memory r = new Caja.Cobro[](3);
        (r[0], r[1], r[2]) = (c[1], c[1], c[0]);
        caja.cobrar(r);
        assertEq(moneda.balanceOf(ana), 10e18);
        assertEq(moneda.balanceOf(berto), 5e18);
        assertEq(caja.semanas(berto), 1);
        assertEq(caja.comprometido(), 2e18);
    }

    /// Alguien cobra una hoja un segundo antes para estropear el envío de todas: no lo consigue.
    function test_lote_con_una_hoja_ya_pagada() public {
        Caja.Cobro[] memory c = _abrir(0, 1e18, 0, _tres());
        vm.prank(berto);
        caja.cobrar(_solo(c[1]));
        caja.cobrar(c);
        assertEq(moneda.balanceOf(ana), 10e18);
        assertEq(moneda.balanceOf(berto), 5e18);
        assertEq(moneda.balanceOf(carla), 2e18);
    }

    function test_una_prueba_mala_anula_el_lote_y_dice_cual() public {
        Caja.Cobro[] memory c = _abrir(0, 1e18, 0, _tres());
        c[1].nuevas += 1;
        vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 1));
        caja.cobrar(c);
        assertEq(moneda.balanceOf(ana), 0);
    }

    function test_hoja_cambiada_en_cualquier_dato() public {
        _abrir(0, 1e18, 0, _tres());
        Caja.Cobro[] memory c = _abrir(1, 1e18, 0, _tres());
        bytes memory mala = abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0);

        Caja.Cobro memory x = _copia(c[0]);
        x.epoca = 0; // hoja buena de otra época
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        x.epoca = 7; // época que no existe
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        x.cuenta = cualquiera;
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        x.nuevas -= 1;
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        x.uso = 1;
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        (x.nuevas, x.uso) = (x.uso, x.nuevas);
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        x.prueba[0] = bytes32(uint256(x.prueba[0]) ^ 1);
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        x = _copia(c[0]);
        x.prueba = new bytes32[](0);
        vm.expectRevert(mala);
        caja.cobrar(_solo(x));
        caja.cobrar(c); // las buenas siguen valiendo
    }

    function _copia(Caja.Cobro memory x) private pure returns (Caja.Cobro memory y) {
        y = abi.decode(abi.encode(x), (Caja.Cobro));
    }

    function test_epoca_sin_abrir_no_paga_nada() public {
        vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0));
        caja.cobrar(_solo(Caja.Cobro(0, ana, 0, 0, new bytes32[](0))));
        caja.cobrar(new Caja.Cobro[](0)); // un envío vacío no hace nada
    }

    /// Un nudo interior del árbol nunca pasa por hoja, se rellenen como se rellenen los campos.
    function test_un_nudo_interior_no_es_una_hoja() public {
        Pago[] memory p = new Pago[](4);
        p[0] = Pago(ana, 5e18, 0);
        p[1] = Pago(berto, 5e18, 0);
        p[2] = Pago(carla, 5e18, 0);
        p[3] = Pago(cualquiera, 2e18, 0);
        _abrir(0, 1e18, 0, p);
        bytes32[] memory h = new bytes32[](4);
        for (uint256 i; i < 4; ++i) {
            h[i] = Arbol.hoja(0, p[i].cuenta, p[i].nuevas, p[i].uso);
        }
        bytes32[] memory nodos = Arbol.construir(h);
        (bytes32 raiz,) = caja.epocas(0);
        assertEq(nodos[0], raiz);
        assertEq(Arbol.par(nodos[1], nodos[2]), raiz);

        address ladron = _persona("ladron");
        bytes32[] memory hermano = new bytes32[](1);
        for (uint256 k = 1; k <= 2; ++k) {
            hermano[0] = nodos[3 - k];
            uint256 a = uint256(nodos[2 * k + 1]);
            uint256 b = uint256(nodos[2 * k + 2]);
            vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0));
            caja.cobrar(_solo(Caja.Cobro(0, ladron, a, b, hermano)));
            vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0));
            caja.cobrar(_solo(Caja.Cobro(0, address(uint160(a)), b, 0, hermano)));
            vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0));
            caja.cobrar(_solo(Caja.Cobro(uint32(a), address(uint160(b)), a, b, hermano)));
        }
    }

    /// Las hojas no caducan: se puede cobrar diez años después, muchas épocas juntas.
    function test_cobrar_epocas_de_hace_mucho() public {
        Caja.Cobro[] memory c = new Caja.Cobro[](12);
        for (uint32 e; e < 12; ++e) {
            c[e] = _abrir(e, 1e18, 0, _uno(ana, 17e18, 0))[0];
        }
        vm.warp(block.timestamp + 3650 days);
        caja.cobrar(c);
        assertEq(moneda.balanceOf(ana), 12 * 17e18);
        assertEq(caja.semanas(ana), 12);
        assertEq(caja.comprometido(), 0);
    }

    /// Unas cuentas mal hechas en una época no pueden tocar el bote de otra.
    function test_cada_epoca_paga_solo_su_bote() public {
        Caja.Cobro[] memory buenas = _abrir(0, 1e18, 0, _tres());
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(berto, 17e18, 0);
        p[1] = Pago(carla, 1, 0);
        Caja.Cobro[] memory malas = _abrir(1, 1e18, 0, p);
        caja.cobrar(_solo(malas[0]));
        vm.expectRevert(stdError.arithmeticError);
        caja.cobrar(_solo(malas[1]));
        caja.cobrar(buenas);
        assertEq(moneda.balanceOf(ana), 10e18);
        assertEq(caja.comprometido(), 0);
    }

    function test_una_hoja_con_numeros_enormes_no_da_la_vuelta() public {
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(berto, type(uint256).max, 2);
        p[1] = Pago(ana, 17e18, 0);
        Caja.Cobro[] memory c = _abrir(0, 1e18, 0, p);
        vm.expectRevert(stdError.arithmeticError);
        caja.cobrar(_solo(c[0]));
        caja.cobrar(_solo(c[1]));
        assertEq(moneda.balanceOf(ana), 17e18);
    }

    /// Hojas raras que nadie honrado firmaría: no rompen nada para los demás.
    function test_hojas_raras() public {
        Pago[] memory p = new Pago[](4);
        p[0] = Pago(address(0), 1e18, 0);
        p[1] = Pago(address(caja), 6e18, 0);
        p[2] = Pago(berto, 0, 0);
        p[3] = Pago(ana, 10e18, 0);
        Caja.Cobro[] memory c = _abrir(0, 1e18, 0, p);
        vm.expectRevert(abi.encodeWithSelector(IERC20Errors.ERC20InvalidReceiver.selector, address(0)));
        caja.cobrar(c);
        caja.cobrar(_solo(c[1])); // la Caja se paga a sí misma: vuelve a estar disponible
        caja.cobrar(_solo(c[2]));
        caja.cobrar(_solo(c[3]));
        assertEq(moneda.balanceOf(ana), 10e18);
        assertEq(caja.disponible(), 6e18);
        assertEq(caja.comprometido(), 1e18);
        assertTrue(caja.cobrada(0, berto));
        assertEq(caja.semanas(berto), 0, "cobrar cero no cuenta como semana");
        assertEq(moneda.balanceOf(address(caja)), 7e18);
    }

    /// Merito: primero las semanas y luego lo ganado; ni todas las monedas del mundo valen una semana.
    function test_merito_ordena_por_semanas_y_luego_por_ganado() public {
        _pagarEpoca(0, 1e18, 0, _uno(ana, 17e18, 0));
        _pagarEpoca(1, 1e18, 0, _uno(ana, 17e18, 0));
        _pagarEpoca(2, 1000e18, 0, _uno(berto, 17000e18, 0));
        _pagarEpoca(3, 1e18, 0, _uno(carla, 17e18, 0));
        assertGt(liq.meritoDe(ana), liq.meritoDe(berto));
        assertGt(liq.meritoDe(berto), liq.meritoDe(carla));
        assertGt(uint256(2 ** 128), moneda.CAP(), "lo ganado nunca llega a sumar una semana");
    }

    // ------------------------------------------------------------ azar

    /// Árboles de 1 a 40 hojas, cobrados en cualquier orden y con repeticiones: sale exactamente lo que entró.
    function testFuzz_arboles(uint256 semilla, uint8 cuantas) public {
        uint256 n = bound(cuantas, 1, 40);
        uint256 u = bound(semilla, 1e6, 1e21);
        address[] memory a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = address(uint160(uint256(keccak256(abi.encode(semilla, i)))));
        }
        Pago[] memory p = _iguales(a, u);
        Caja.Cobro[] memory c = _abrir(0, u, 0, p);
        for (uint256 i; i < n; ++i) {
            uint256 k = uint256(keccak256(abi.encode(semilla, "orden", i))) % n;
            caja.cobrar(_solo(c[k]));
        }
        caja.cobrar(c);
        uint256 suma;
        for (uint256 i; i < n; ++i) {
            assertEq(moneda.balanceOf(a[i]), p[i].nuevas);
            assertEq(caja.ganado(a[i]), p[i].nuevas);
            suma += p[i].nuevas;
        }
        assertEq(suma, 17 * u);
        assertEq(caja.comprometido(), 0);
        assertEq(moneda.balanceOf(address(caja)), 0);
    }
}
