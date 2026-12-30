// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {stdStorage, StdStorage} from "forge-std/Test.sol";
import {Boveda} from "../../src/Boveda.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Los números de la moneda a 1, 5, 20 y 100 años. Aquí la prueba hace de Liquidador, para poder crear miles de semanas
/// seguidas. Es la Moneda de verdad, pero nadie firma ni cobra.
contract NumerosTest is Base {
    using stdStorage for StdStorage;

    uint256 constant CAP = 1_000_000_000e18;

    function _sola() private returns (Moneda m) {
        vm.warp(AHORA);
        m = new Moneda("X", "X", address(this), address(0xCA), address(0xB0), address(0xF0), AHORA, 86400, 0, 0);
    }

    function _crear(Moneda m, uint32 e, uint256 porMil) private {
        vm.warp(m.inicioDeEpoca(uint256(e) + 1));
        uint256 u = m.presupuesto(e) * porMil / 1000;
        if (u != 0) m.acunar(e, u);
    }

    function _semanas(uint256 anos) private pure returns (uint256) {
        return anos * 36525 / 700;
    }

    /// Siempre el máximo. Enseña lo creado y lo que se crea esa semana al cumplir 1, 5, 20 y 100 años.
    function test_ritmo_maximo_a_1_5_20_y_100_anos() public {
        Moneda m = _sola();
        uint256[4] memory anos = [uint256(1), 5, 20, 100];
        uint32 e;
        for (uint256 k; k < 4; ++k) {
            for (; e < _semanas(anos[k]); ++e) {
                _crear(m, e, 1000);
            }
            uint256 semana = 20 * m.presupuesto(e);
            emit log_named_uint("--- ano", anos[k]);
            emit log_named_decimal_uint("creado, % del tope", m.acunado() * 1e6 / CAP, 4);
            emit log_named_decimal_uint("se crea esa semana", semana, 18);
            emit log_named_decimal_uint("para quien trabaja, si son 2", semana * 85 / 100 / 2, 18);
            emit log_named_decimal_uint("para quien trabaja, si son 10 millones", semana * 85 / 100 / 10_000_000, 18);
            assertGt(semana * 85 / 100 / 10_000_000, 0);
        }
        assertLt(m.acunado(), CAP);
        assertEq(m.totalSupply(), m.acunado());
    }

    /// Una de cada dos semanas sin nadie: esas semanas no se crean y el ritmo baja a la mitad, sin nada raro.
    function test_semanas_sin_nadie_y_red_pequena() public {
        Moneda alternas = _sola();
        Moneda pequena = _sola();
        Moneda tarde = _sola();
        for (uint32 e; e < _semanas(5); ++e) {
            if (e % 2 == 0) _crear(alternas, e, 1000);
            _crear(pequena, e, 10); // trabaja el 1 % de la meta
            if (e >= 104) _crear(tarde, e, 1000); // nadie trabaja los dos primeros años
        }
        emit log_named_decimal_uint("5 anos, una semana si y otra no, %", alternas.acunado() * 1e6 / CAP, 4);
        emit log_named_decimal_uint("5 anos, siempre al 1 % de la meta, %", pequena.acunado() * 1e6 / CAP, 4);
        emit log_named_decimal_uint("5 anos, dos primeros parados, %", tarde.acunado() * 1e6 / CAP, 4);
        assertLt(alternas.acunado(), CAP * 35 / 100);
        assertLt(pequena.acunado(), CAP / 100);
        assertGt(tarde.acunado(), CAP * 40 / 100);
    }

    /// La Bóveda pregunta esto a quien la creó; aquí, a la prueba.
    function MONEDA() external view returns (Moneda) {
        return moneda;
    }

    /// La empresa no toca su Bóveda en cien años: 5.218 semanas apuntadas y un solo cobro al final, con la cuenta exacta.
    function test_la_boveda_aguanta_cien_anos_sin_que_nadie_la_toque() public {
        vm.warp(AHORA);
        Boveda b = new Boveda(address(this), empresa, 365 * 86400);
        moneda = new Moneda("X", "X", address(this), address(0xCA), address(b), address(0xF0), AHORA, 86400, 0, 0);
        uint256 debe;
        uint256 n = _semanas(100);
        for (uint32 e; e < n; ++e) {
            vm.warp(moneda.inicioDeEpoca(uint256(e) + 1));
            uint256 u = moneda.presupuesto(e);
            moneda.acunar(e, u);
            b.anotar();
            if (uint256(e) + 1 + 53 <= n) debe += 2 * u; // 365 DIA son 52 semanas y un día
        }
        uint256 gas = gasleft();
        b.liberar();
        gas -= gasleft();
        emit log_named_uint("gas de un cobro con cien anos de apuntes", gas);
        assertEq(moneda.balanceOf(empresa), debe);
        assertLt(gas, 200_000);
    }

    /// La rampa va por calendario, no por semanas pagadas: si nadie trabaja el primer año, la primera semana pagada
    /// ya puede crear 1/300 de todo (3,3 millones), diez veces más que si se empieza a tiempo.
    function test_quien_llega_el_primero_tras_un_ano_vacio_cobra_diez_veces_mas() public {
        Moneda m = _sola();
        assertEq(20 * m.presupuesto(0) / 1e18, 333_333);
        assertEq(20 * m.presupuesto(52) / 1e18, 3_333_333);
    }

    /// LÍMITE. Con siglos por delante el límite de una semana llega a cero, y entonces ya no se puede publicar ningún informe,
    /// tampoco para pagar solo lo gastado por las personas (`u` no puede ser 0).
    function test_limite_el_ultimo_informe_posible() public {
        uint256 falta = CAP;
        uint256 e;
        for (; falta * (52 + 9 * (e < 52 ? e : 52)) / 3_120_000 != 0; ++e) {
            falta -= 20 * (falta * (52 + 9 * (e < 52 ? e : 52)) / 3_120_000);
        }
        emit log_named_uint("anos hasta que el limite es 0, creando siempre el maximo", e * 700 / 36525);
        assertGt(e * 700 / 36525, 250);

        _desplegar(86400, 0);
        address ana = _persona("ana");
        _ganar(ana, 1e20);
        vm.prank(ana);
        moneda.transfer(address(caja), 100e18);
        stdstore.target(address(moneda)).sig("acunado()").checked_write(CAP - 5999);
        assertEq(moneda.presupuesto(60), 0);
        (, bytes32 raiz) = _cobros(60, _uno(ana, 0, 70e18));
        _madurar(60);
        for (uint256 u; u < 2; ++u) {
            Liquidador.Informe memory r = _informe(60, u, 100e18, raiz);
            bytes[] memory f = _firmas(liq.resumenInforme(r), SEIS);
            vm.expectRevert(Liquidador.CantidadInvalida.selector);
            liq.publicar(r, f);
        }
    }
}
