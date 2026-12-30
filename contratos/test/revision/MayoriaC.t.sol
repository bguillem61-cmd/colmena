// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Liquidador} from "../../src/Liquidador.sol";
import {Base} from "../Base.sol";

/// @dev Lo que cambia la excepción de los 240 DIA en el relevo, y lo que cuesta de verdad llegar a la mitad si además se bloquea.
contract MayoriaCTest is Base {
    function setUp() public {
        _desplegar(86400, 0, 365);
    }

    function _grupo(string memory nombre, uint256 n) private returns (address[] memory a) {
        a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = _persona(string.concat(nombre, vm.toString(i)));
        }
    }

    function _peso(uint256 e) private pure returns (uint256) {
        return 1e15 * (e < 52 ? 52 + 9 * e : 520);
    }

    /// Una semana: cada honrada gana `peso`; entre todas las de `m`, `suyo`.
    function _semana(uint32 e, address[] memory h, address[] memory m, uint256 suyo) private {
        uint256 n = suyo == 0 ? 0 : m.length;
        Pago[] memory p = new Pago[](h.length + n);
        uint256 suma;
        for (uint256 i; i < p.length; ++i) {
            p[i] = i < h.length ? Pago(h[i], 17 * _peso(e), 0) : Pago(m[i - h.length], 17 * (suyo / n), 0);
            suma += p[i].nuevas;
        }
        _pagarEpoca(e, suma / 17, 0, p);
        _vivas(0, 9);
    }

    function _pasan(uint256 hasta) private {
        while (block.timestamp < hasta) {
            uint256 t = block.timestamp + 40 * DIA;
            vm.warp(t < hasta ? t : hasta);
            _vivas(0, 9);
        }
    }

    function _relevan(address[] memory a) private {
        _entregan(_propuesta(), a);
    }

    function _propuesta() private returns (Liquidador.Relevo memory r) {
        address[] memory s = _grupo("suya", 9);
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = s[i];
        }
        r.caduca = uint40(block.timestamp + 14 * DIA);
    }

    function _entregan(Liquidador.Relevo memory r, address[] memory a) private {
        for (uint256 i; i < a.length; ++i) {
            for (uint256 j = i; j > 0 && a[j - 1] > a[j]; --j) {
                (a[j - 1], a[j]) = (a[j], a[j - 1]);
            }
        }
        bytes[] memory f = new bytes[](a.length);
        for (uint256 i; i < a.length; ++i) {
            f[i] = _firma(a[i], liq.resumenRelevo(r));
        }
        vm.prank(cualquiera);
        liq.relevar(r, a, f);
    }

    /// LÍMITE. LEEME dice que quien cobra una miseria durante cinco meses necesita 12,3 veces la potencia de los demás el último mes. Si
    /// ese mes es el de antes del DIA 330 y reparte entre tres cuentas, bastan 7: el 372 se sienta en tres sillas, para los pagos, lo
    /// ganado por los demás se queda como estaba y el 548 tiene la mitad. Sin robar ninguna llave y sin usar la excepción.
    function test_limite_sin_robar_llaves_bastan_siete_veces_si_ademas_bloquea() public {
        address[] memory h = _grupo("honrada", 8);
        address[] memory m = _grupo("mala", 3);
        for (uint32 e; e < 47; ++e) {
            _semana(e, h, m, e < 21 ? 0 : e < 43 ? 3 : 8 * 7 * _peso(e));
        }
        assertEq(caja.semanas(m[0]), 26);
        vm.warp(GENESIS + 365 * DIA + 1);
        for (uint256 i; i < 3; ++i) {
            vm.prank(m[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 3; ++i) {
            liq.ocupar(i);
        }
        _madurar(47);
        _publicar(_informe(47, 1e18, 0, "de verdad"), 0x1f8);
        _vetar(TRES);
        _pasan(GENESIS + 548 * DIA);
        assertEq(liq.semanasPedidas(), 26, "la red no cuenta todavia como parada");
        _relevan(m);
        assertEq(liq.relevos(), 1);
    }

    /// LÍMITE. Lo mismo que el parón de 240 DIA ya escrito, pero de golpe: sin ninguna llave robada, si la red deja de pagar sola tras
    /// diez semanas, a quien tuvo una sola semana muy buena le basta esa. Se lleva las nueve el DIA 548, sin los 7 DIA de aviso y
    /// también las dos sillas que no han caducado.
    function test_limite_en_un_paron_sin_culpables_basta_una_semana_muy_buena() public {
        address[] memory h = _grupo("honrada", 8);
        address[] memory m = _grupo("mala", 1);
        for (uint32 e; e < 10; ++e) {
            _semana(e, h, m, e < 9 ? 0 : 8 * 8 * _peso(e));
        }
        assertEq(caja.semanas(m[0]), 1);
        _pasan(GENESIS + 548 * DIA);
        assertEq(liq.semanasPedidas(), 1);
        (, uint40 hasta,,) = liq.asiento(8);
        assertGt(hasta, block.timestamp);
        uint256 foto = vm.snapshotState();
        _relevan(m);
        assertEq(liq.relevos(), 1);
        // Lo que lo evita: un solo pago reciente, aunque sea vacío, antes de que pasen los 240 DIA.
        vm.revertToState(foto);
        (, bytes32 raiz) = _cobros(70, _uno(address(fondo), 17, 0));
        _publicar(_informe(70, 1, 0, raiz), SEIS);
        _finalizar();
        assertEq(liq.semanasPedidas(), 6);
        _relevan(m);
        assertEq(liq.relevos(), 0);
    }

    /// Lo contado durante un parón sigue contado cuando la red vuelve a pagar, mientras no caduque la propuesta: aquí a la recién llegada
    /// ya no se le contaría, pero lo suyo se entregó antes. Hacen falta igual más de la mitad, y que firmen otras que sí llegan.
    function test_lo_contado_en_el_paron_no_se_descuenta_despues() public {
        address[] memory h = _grupo("honrada", 8);
        address[] memory m = _grupo("mala", 1);
        for (uint32 e; e < 10; ++e) {
            _semana(e, h, m, e < 9 ? 0 : 8 * 5 * _peso(e)); // se queda en el 42 %
        }
        _pasan(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _propuesta();
        _entregan(r, m);
        assertEq(liq.relevos(), 0);
        (, bytes32 raiz) = _cobros(70, _uno(address(fondo), 17, 0));
        _publicar(_informe(70, 1, 0, raiz), SEIS);
        _finalizar();
        assertEq(liq.semanasPedidas(), 6);
        address[] memory tres = new address[](3);
        for ((uint256 i, uint256 k) = (0, 0); k < 3; ++i) {
            if (h[i] > m[0]) tres[k++] = h[i]; // las que faltan van detrás, por orden
        }
        _entregan(r, tres);
        assertEq(liq.relevos(), 1);
    }
}
