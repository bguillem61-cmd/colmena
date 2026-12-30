// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Base} from "../Base.sol";

/// @dev Qué cambia el relevo por mayoría en la vida de la red, con números. Los `test_limite_` enseñan lo que sigue siendo posible.
contract MayoriaBTest is Base {
    uint256 constant U = 1e21;

    function setUp() public {
        _desplegar(86400, 0, 365);
    }

    function _grupo(string memory nombre, uint256 n) private returns (address[] memory a) {
        a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = _persona(string.concat(nombre, vm.toString(i)));
        }
    }

    function _pedir(address quien, uint256 i) private {
        vm.prank(quien);
        liq.aspirar(i);
    }

    function _relevo(address[] memory a) private view returns (Liquidador.Relevo memory r) {
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = a[i];
        }
        r.caduca = uint40(block.timestamp + 14 * DIA);
    }

    function _entregar(Liquidador.Relevo memory r, address[] memory a, uint256 n) private {
        address[] memory l = new address[](n);
        for (uint256 i; i < n; ++i) {
            uint256 j = i;
            for (; j > 0 && l[j - 1] > a[i]; --j) {
                l[j] = l[j - 1];
            }
            l[j] = a[i];
        }
        bytes[] memory f = new bytes[](n);
        bytes32 h = liq.resumenRelevo(r);
        for (uint256 i; i < n; ++i) {
            f[i] = _firma(l[i], h);
        }
        vm.prank(cualquiera);
        liq.relevar(r, l, f);
    }

    /// Cada semana las honradas ganan `x` y las malas `y`; lo demás es de alguien que no aparece.
    function _semanas(uint32 e, uint256 hasta, address[] memory h, uint256 x, address[] memory m, uint256 y)
        private
        returns (uint32)
    {
        for (; block.timestamp <= hasta; ++e) {
            _madurar(e);
            Pago[] memory p = new Pago[](h.length + m.length + 1);
            for (uint256 i; i < h.length; ++i) {
                p[i] = Pago(h[i], x, 0);
            }
            for (uint256 i; i < m.length; ++i) {
                p[h.length + i] = Pago(m[i], y, 0);
            }
            p[p.length - 1] = Pago(makeAddr("resto"), 17 * U - h.length * x - m.length * y, 0);
            _pagarEpoca(e, U, 0, p);
            _vivas(0, 9);
        }
        return e;
    }

    /// LÍMITE. Las nueve sillas de un relevo caducan el mismo día. Quien fue echado conserva lo que ganó: un año después, tres
    /// cuentas vuelven a pedir tres sillas y a pararlo todo, y ya no van de cuatro en cuatro como al principio. La mayoría tiene que
    /// repetir el relevo cada año, antes de que caduquen; si lo hace, no se sientan.
    function test_limite_un_ano_despues_las_echadas_vuelven() public {
        address[] memory h = _grupo("honrada", 20);
        address[] memory m = _grupo("mala", 9);
        uint32 e = _semanas(0, GENESIS + 365 * DIA, h, 500e18, m, 505e18);
        for (uint256 i; i < 4; ++i) {
            _pedir(m[i], i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 4; ++i) {
            liq.ocupar(i);
        }
        e = _semanas(e, GENESIS + 548 * DIA, h, 500e18, m, 505e18);
        Liquidador.Relevo memory r = _relevo(h);
        _entregar(r, h, 20);
        assertEq(liq.relevos(), 1);
        uint256 caducan = block.timestamp + 365 * DIA;
        e = _semanas(e, caducan - 10 * DIA, h, 500e18, m, 505e18); // las malas siguen trabajando como cualquiera
        uint256 foto = vm.snapshotState();
        vm.warp(caducan + 1);
        _vivas(0, 9);
        for (uint256 i; i < 9; ++i) {
            _pedir(m[i], i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 9; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), m[i]); // las nueve de una vez, con el 27 % del trabajo
        }
        vm.revertToState(foto);
        r = _relevo(h);
        _entregar(r, h, 20);
        vm.warp(caducan + 1);
        _vivas(0, 9);
        for (uint256 i; i < 9; ++i) {
            vm.prank(m[i]);
            vm.expectRevert(Liquidador.SillaOcupada.selector);
            liq.aspirar(i);
        }
    }

    /// LÍMITE. El precio. Una sola cuenta con el 51 % del trabajo ocupa las nueve sillas en el primer segundo del DIA 548, en una
    /// transacción y sin aviso, y se paga a sí misma cada semana. Sin el relevo, esa misma cuenta solo puede tener una silla: para
    /// llegar a siete tenía que haber repartido su trabajo entre siete cuentas desde el principio y esperar al DIA 555.
    function test_limite_una_cuenta_con_mas_de_la_mitad_manda_el_dia_548() public {
        address[] memory h = _grupo("honrada", 8);
        address[] memory m = _grupo("grande", 1);
        uint32 e = _semanas(0, GENESIS + 537 * DIA, h, 1e21, m, 17 * U * 51 / 100);
        vm.warp(GENESIS + 548 * DIA);
        _vivas(0, 9);
        address[] memory suyas = _grupo("suya", 9);
        _entregar(_relevo(suyas), m, 1);
        assertEq(block.timestamp, GENESIS + 548 * DIA);
        for (uint256 i; i < 9; ++i) {
            assertEq(_titular(i), suyas[i]);
        }
        uint256 antes = moneda.balanceOf(m[0]);
        uint256 hasta = GENESIS + 738 * DIA;
        uint256 creado = moneda.acunado();
        while (block.timestamp < hasta) {
            _madurar(e);
            uint256 u = moneda.presupuesto(e);
            _pagarEpoca(e++, u, 0, _uno(m[0], 17 * u, 0));
            _vivas(0, 9);
        }
        emit log_named_decimal_uint("monedas creadas antes del DIA 548", creado, 18);
        emit log_named_decimal_uint("se lleva entre el DIA 548 y el 738", moneda.balanceOf(m[0]) - antes, 18);
        assertGt(moneda.balanceOf(m[0]) - antes, 50_000_000e18);
    }

    /// Para pedir una silla caducada hay que haber cobrado 3 de cada 5 semanas, y para sumar en el relevo también. Ocho personas
    /// trabajan todo el tiempo; alguien llega las cuatro últimas semanas con 14 veces la potencia de las ocho juntas y pasa de la
    /// mitad de lo ganado. Antes se llevaba las nueve sillas; ahora no puede nada. Pero las otras ocho tampoco, hasta que vuelvan a
    /// pasar de la mitad.
    function test_cuatro_semanas_de_mucha_potencia_no_se_llevan_las_nueve() public {
        address[] memory h = _grupo("honrada", 8);
        address[] memory m = _grupo("recien llegada", 1);
        for (uint32 e; e < 73; ++e) {
            uint256 peso = 1e15 * (e < 52 ? 52 + 9 * uint256(e) : 520); // lo que se paga por ficha sube con el límite semanal
            Pago[] memory p = new Pago[](e < 69 ? 8 : 9);
            uint256 suma;
            for (uint256 i; i < p.length; ++i) {
                p[i] = i < 8 ? Pago(h[i], 17 * peso, 0) : Pago(m[0], 17 * 8 * 14 * peso, 0);
                suma += p[i].nuevas;
            }
            _pagarEpoca(e, suma / 17, 0, p);
            _vivas(0, 9);
        }
        vm.warp(GENESIS + 548 * DIA + 1);
        assertEq(caja.semanas(m[0]), 4);
        assertGt(caja.ganado(m[0]) * 40, moneda.acunado() * 17);
        for (uint256 i; i < 9; ++i) {
            vm.prank(m[0]);
            vm.expectRevert(i < 7 ? Liquidador.MeritoInsuficiente.selector : Liquidador.SillaOcupada.selector);
            liq.aspirar(i);
        }
        _entregar(_relevo(_grupo("suya", 9)), m, 1);
        assertEq(liq.relevos(), 0);
        _entregar(_relevo(_grupo("otra", 9)), h, 8);
        assertEq(liq.relevos(), 0);
    }

    /// Los números de la tabla del LEEME. Los demás trabajan igual desde el principio; `m` llega para las últimas semanas antes del DIA
    /// 548 con tantas centésimas de su potencia. Un poco por debajo de lo que dice la tabla no basta, y un poco por encima sí. Con
    /// menos de 26 semanas a tope, las que faltan las cobra trabajando casi nada.
    function test_cuanta_potencia_hace_falta_para_pasar_de_la_mitad() public {
        // Semanas a tope, lo que no basta, lo que sí, y si la red crea desde el principio todo lo que puede.
        uint256[4][8] memory casos = [
            [uint256(4), 1220, 1240, 0],
            [uint256(13), 370, 390, 0],
            [uint256(26), 185, 195, 0],
            [uint256(52), 105, 115, 0],
            [uint256(26), 14000, 15500, 1],
            [uint256(52), 125, 135, 1],
            [uint256(73), 100, 101, 1],
            [uint256(25), 1e12, 1e12, 1] // imposible
        ];
        address[] memory h = _grupo("todos los demas", 1);
        address[] memory m = _grupo("recien llegada", 1);
        uint256 foto = vm.snapshotState();
        for (uint256 j; j < 16; ++j) {
            uint256[4] memory c = casos[j / 2];
            for (uint32 e; e < 73; ++e) {
                uint256 u = moneda.presupuesto(e) / (c[3] == 1 ? 1 : 1000);
                uint256 suyo =
                    e + c[0] < 73 ? (e < 47 ? 0 : 1) : u * c[1 + j % 2] / (c[3] == 1 ? 100 + c[1 + j % 2] : 100);
                Pago[] memory p = new Pago[](2);
                (p[0], p[1]) = (Pago(h[0], 17 * (c[3] == 1 ? u - suyo : u), 0), Pago(m[0], 17 * suyo, 0));
                _pagarEpoca(e, c[3] == 1 ? u : u + suyo, 0, p);
                _vivas(0, 9);
            }
            vm.warp(GENESIS + 548 * DIA);
            _entregar(_relevo(_grupo("suya", 9)), m, 1);
            assertEq(liq.relevos(), j < 14 ? j % 2 : 0, vm.toString(j));
            vm.revertToState(foto);
        }
    }

    /// Con qué comparar: el mismo 51 %, repartido en siete cuentas y sin usar el relevo. Entre el DIA 372 y el 555 tiene cuatro sillas.
    /// Puede frenar, pero no pagarse: le faltan dos firmas, y las cinco sillas de la empresa vetan. Por eso el relevo empieza el DIA
    /// 548, cuando caducan otras tres: así no adelanta casi nada.
    function test_sin_el_relevo_el_mismo_51_no_se_paga_a_si_mismo_hasta_el_555() public {
        address[] memory h = _grupo("honrada", 8);
        address[] memory m = _grupo("parte", 7);
        uint32 e = _semanas(0, GENESIS + 365 * DIA, h, 1e21, m, 17 * U * 51 / 700);
        for (uint256 i; i < 4; ++i) {
            _pedir(m[i], i);
        }
        for (uint256 i = 4; i < 9; ++i) {
            vm.prank(m[4]);
            vm.expectRevert(Liquidador.SillaOcupada.selector);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 4; ++i) {
            liq.ocupar(i);
        }
        while (block.timestamp < GENESIS + 548 * DIA) {
            vm.warp(block.timestamp + 40 * DIA < GENESIS + 548 * DIA ? block.timestamp + 40 * DIA : GENESIS + 548 * DIA);
            _vivas(0, 9);
        }
        _madurar(e);
        Liquidador.Informe memory r = _informe(e, moneda.presupuesto(e), 0, "todo para mi");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0xf);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 4, 6));
        liq.publicar(r, f);
        vm.warp(GENESIS + 548 * DIA + 1);
        for (uint256 i = 4; i < 7; ++i) {
            _pedir(m[i], i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i = 4; i < 7; ++i) {
            liq.ocupar(i);
        }
        _publicar(r, 0x7f); // DIA 555
    }

    /// LÍMITE. El plazo de 60 DIA cuenta hacia atrás desde la fecha escrita, no desde que se firma: el contrato no puede saber cuándo se
    /// firmó. Unas firmas con una fecha de dentro de tres años se pueden ir juntando poco a poco y entregar entonces.
    function test_limite_una_firma_con_fecha_lejana_sirve_anos_despues() public {
        address[] memory h = _grupo("honrada", 8);
        _semanas(0, GENESIS + 548 * DIA, h, 2e21, new address[](0), 0);
        Liquidador.Relevo memory r;
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = _persona(string.concat("nadie", vm.toString(i)));
        }
        r.caduca = uint40(block.timestamp + 3 * 365 * DIA);
        address[] memory l = new address[](8);
        for (uint256 i; i < 8; ++i) {
            uint256 j = i;
            for (; j > 0 && l[j - 1] > h[i]; --j) {
                l[j] = l[j - 1];
            }
            l[j] = h[i];
        }
        bytes[] memory f = new bytes[](8);
        for (uint256 i; i < 8; ++i) {
            f[i] = _firma(l[i], liq.resumenRelevo(r)); // firmadas hoy
        }
        vm.expectRevert(Liquidador.PlazoExcesivo.selector);
        liq.relevar(r, l, f);
        vm.warp(uint256(r.caduca) - 60 * DIA);
        liq.relevar(r, l, f);
        assertEq(_titular(0), r.nuevos[0]);
    }

    /// Con muy poca gente: cuántas personas iguales hacen falta para que ninguna llegue sola a la mitad. Con dos ya no manda ninguna,
    /// pero con una y media (quien trabaja el doble que la otra) sí.
    function test_limite_con_dos_personas_manda_la_que_trabaja_mas() public {
        address[] memory a = _grupo("a", 1);
        address[] memory b = _grupo("b", 1);
        _semanas(0, GENESIS + 548 * DIA, a, 9 * U, b, 8 * U);
        address[] memory n = _grupo("n", 9);
        _entregar(_relevo(n), b, 1);
        assertEq(liq.relevos(), 0);
        _entregar(_relevo(n), a, 1);
        assertEq(liq.relevos(), 1);
    }
}
