// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {stdError} from "forge-std/StdError.sol";
import {IERC1271} from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import {ECDSA} from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Base} from "./Base.sol";

/// @dev Cuenta de contrato que da por buena la firma de su dueño.
contract CarteraDeUno is IERC1271 {
    address immutable DUENO;

    constructor(address d) {
        DUENO = d;
    }

    function isValidSignature(bytes32 h, bytes calldata f) external view returns (bytes4) {
        return ECDSA.recoverCalldata(h, f) == DUENO ? IERC1271.isValidSignature.selector : bytes4(0);
    }
}

/// @dev El relevo por mayoría: cuentas que suman más de la mitad de todo lo ganado trabajando cambian de manos las sillas.
contract MayoriaTest is Base {
    uint256 constant U = 1e21;
    address[] h; // honradas
    address[] m; // las que quieren quedarse con la red

    function setUp() public {
        _desplegar(86400, 0, 365);
    }

    // ------------------------------------------------------------ ayudas

    function _grupo(string memory nombre, uint256 n) private returns (address[] memory a) {
        a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = _persona(string.concat(nombre, vm.toString(i)));
        }
    }

    function _nadie() private view returns (Liquidador.Relevo memory r) {
        r.caduca = uint40(block.timestamp + 30 * DIA);
    }

    function _relevo(uint256 i, address quien) private view returns (Liquidador.Relevo memory r) {
        r = _nadie();
        r.nuevos[i] = quien;
    }

    /// Las `n` primeras cuentas de la lista, de menor a mayor, y sus firmas.
    function _apoyan(Liquidador.Relevo memory r, address[] memory a, uint256 n)
        private
        view
        returns (address[] memory cuentas, bytes[] memory f)
    {
        cuentas = new address[](n);
        for (uint256 i; i < n; ++i) {
            uint256 j = i;
            for (; j > 0 && cuentas[j - 1] > a[i]; --j) {
                cuentas[j] = cuentas[j - 1];
            }
            cuentas[j] = a[i];
        }
        f = _firman(r, cuentas);
    }

    function _firman(Liquidador.Relevo memory r, address[] memory cuentas) private view returns (bytes[] memory f) {
        bytes32 resumen = liq.resumenRelevo(r);
        f = new bytes[](cuentas.length);
        for (uint256 i; i < f.length; ++i) {
            f[i] = _firma(cuentas[i], resumen);
        }
    }

    function _relevar(Liquidador.Relevo memory r, address[] memory a, uint256 n) private {
        (address[] memory cuentas, bytes[] memory f) = _apoyan(r, a, n);
        liq.relevar(r, cuentas, f);
    }

    function _noReleva(Liquidador.Relevo memory r, address[] memory a, bytes memory motivo) private {
        (address[] memory cuentas, bytes[] memory f) = _apoyan(r, a, a.length);
        vm.expectRevert(motivo);
        liq.relevar(r, cuentas, f);
    }

    function _una(address a) private pure returns (address[] memory l) {
        l = new address[](1);
        l[0] = a;
    }

    /// Semanas en las que cada honrada gana 100 y cada una de las otras, 101. Lo que sobra es de alguien que luego se va.
    function _trabajan(uint256 hasta) private returns (uint32 e) {
        e = moneda.proximaEpoca();
        for (; block.timestamp <= hasta; ++e) {
            Pago[] memory p = new Pago[](h.length + m.length + 1);
            uint256 suma;
            for (uint256 i; i < h.length + m.length; ++i) {
                p[i] = i < h.length ? Pago(h[i], 100e18, 0) : Pago(m[i - h.length], 101e18, 0);
                suma += p[i].nuevas;
            }
            uint256 u = suma / 17 + 1;
            p[h.length + m.length] = Pago(address(0xABCD), 17 * u - suma, 0);
            _pagarEpoca(e, u, 0, p);
            _vivas(0, 9);
        }
    }

    /// Las de `m` se quedan con las sillas de `desde` a `hasta`: tienen más mérito que nadie.
    function _seSientan(uint256 desde, uint256 hasta) private {
        for (uint256 i = desde; i < hasta; ++i) {
            vm.prank(m[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i = desde; i < hasta; ++i) {
            liq.ocupar(i);
        }
    }

    // ------------------------------------------------------------ los dos ataques

    /// Tres cuentas con el 7 % del trabajo lo vetan todo, y sin el relevo no hay salida: nadie gana mérito con la red parada.
    /// La mitad de la gente firma y los pagos vuelven en ese mismo segundo.
    function test_la_mayoria_saca_a_tres_que_lo_bloquean_todo() public {
        (h, m) = (_grupo("honrada", 40), _grupo("mala", 3));
        uint32 e = _trabajan(GENESIS + 365 * DIA);
        _seSientan(0, 3);
        for (uint256 k; k < 10; ++k) {
            vm.warp(block.timestamp + 45 * DIA);
            _vivas(0, 9);
        }
        _publicar(_informe(e, U, 0, "raiz"), TODAS - TRES);
        _vetar(TRES);
        vm.prank(h[0]);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);

        Liquidador.Relevo memory r = _nadie();
        for (uint256 i; i < 3; ++i) {
            r.nuevos[i] = h[i];
        }
        _relevar(r, h, 21); // 2.100 de cada 4.303: menos de la mitad
        assertEq(_titular(0), m[0]);
        vm.startPrank(cualquiera);
        _relevar(r, h, 22); // otra persona trae 22 de 40: 2.200 de cada 4.303
        vm.stopPrank();
        for (uint256 i; i < 3; ++i) {
            (address quien, uint40 hasta, uint40 vivo, bool merito) = liq.asiento(i);
            assertEq(quien, h[i]);
            assertEq(hasta, block.timestamp + 365 * DIA);
            assertEq(vivo, block.timestamp);
            assertTrue(merito);
        }
        _publicar(_informe(e, U, 0, "raiz"), SEIS);
        _finalizar();
        assertEq(moneda.proximaEpoca(), e + 1);
    }

    /// Si las tres se sientan en cuanto pueden, hay que esperar al DIA 548. No se pierde nada: ese mismo día se cambian, y a los
    /// cinco meses están pagadas a todo el mundo todas las semanas, también las que vetaron.
    function test_un_bloqueo_desde_el_372_espera_al_548_y_se_paga_todo() public {
        (h, m) = (_grupo("honrada", 40), _grupo("mala", 3));
        uint32 e = _trabajan(GENESIS + 365 * DIA);
        _seSientan(0, 3);
        uint32 antes = e;
        while (block.timestamp < GENESIS + 520 * DIA) {
            _madurar(e);
            _publicar(_informe(e, U, 0, "raiz"), TODAS - TRES);
            _vetar(TRES);
            vm.warp(block.timestamp + 25 * DIA);
            _vivas(0, 9);
        }
        vm.warp(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _nadie();
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = h[i];
        }
        assertEq(moneda.proximaEpoca(), antes);
        _relevar(r, h, 22);
        e = _trabajan(GENESIS + 690 * DIA);
        assertEq(caja.semanas(h[0]), e);
        assertGt(GENESIS + (7 * (uint256(e) + 1) + 33) * DIA, block.timestamp, "al dia");
    }

    function _seLaQuedan() private returns (uint32 e) {
        (h, m) = (_grupo("honrada", 40), _grupo("mala", 7));
        _trabajan(GENESIS + 365 * DIA);
        _seSientan(0, 4);
        e = _trabajan(GENESIS + 548 * DIA);
        _seSientan(4, 7);
    }

    /// Siete cuentas con el 15 % del trabajo se quedan con la red en el DIA 555 y publican unas cuentas falsas que ya nadie
    /// puede vetar. La mayoría cambia las sillas dentro de la ventana, y las nuevas las vetan.
    function test_la_mayoria_saca_a_siete_que_se_la_quedan() public {
        uint32 e = _seLaQuedan();
        _madurar(e);
        uint256 u = moneda.presupuesto(e);
        (, bytes32 raiz) = _cobros(e, _uno(m[0], 17 * u, 0));
        _publicar(_informe(e, u, 0, raiz), 0x7f);
        bytes[] memory f = _firmas(liq.resumenVeto(), 0x180);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetar(f);

        Liquidador.Relevo memory r = _nadie();
        for (uint256 i; i < 7; ++i) {
            r.nuevos[i] = h[i];
        }
        _relevar(r, h, 24); // 2.400 de cada 4.707
        for (uint256 i; i < 7; ++i) {
            assertEq(_titular(i), h[i]);
        }
        _vetar(TRES);
        _publicar(_informe(e, U, 0, "raiz"), SEIS);
        _finalizar();
    }

    /// LÍMITE. Hay que llegar a tiempo. Si esas cuentas falsas se pagan, una sola semana puede valer más que todo lo que ha
    /// ganado la gente, y entonces la mayoría es de quien se la quedó. Aquí ni las 40 juntas llegan ya a la mitad.
    function test_limite_si_se_pagan_cuentas_falsas_ya_no_hay_mayoria() public {
        uint32 e = _seLaQuedan();
        uint256 u = moneda.presupuesto(e);
        _pagarEpoca(e, u, 0, _uno(m[0], 17 * u, 0));
        assertGt(caja.ganado(m[0]), 40 * caja.ganado(h[0]));
        _relevar(_relevo(0, h[0]), h, 40);
        assertEq(_titular(0), m[0]);
    }

    // ------------------------------------------------------------ cuánto es la mitad

    /// La mitad justa no basta, y un wei más sí. Cuenta lo que se ha creado para quien trabaja, esté cobrado o no.
    function test_la_mitad_justa_no_basta() public {
        address ana = _persona("ana");
        address berto = _persona("berto");
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 3; ++k) {
            // 17 · 200 = 3.400: ana gana 1.700, uno más o uno menos.
            Pago[] memory p = new Pago[](2);
            p[0] = Pago(ana, 1699 + k, 0);
            p[1] = Pago(berto, 1701 - k, 0);
            _pagarEpoca(0, 200, 0, p);
            vm.warp(GENESIS + 548 * DIA);
            _relevar(_relevo(4, ana), _una(ana), 1);
            assertEq(_titular(4) == ana, k == 2);
            vm.revertToState(foto);
        }
    }

    /// Lo que está sin cobrar no apoya hasta que se cobra, pero cuenta en el total.
    function test_lo_que_no_se_ha_cobrado_cuenta_en_el_total() public {
        address ana = _persona("ana");
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(ana, 10e18, 0);
        p[1] = Pago(_persona("berto"), 7e18, 0);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(0, p);
        _madurar(0);
        _publicar(_informe(0, 1e18, 0, raiz), SEIS);
        _finalizar();
        vm.warp(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _relevo(4, ana);
        _relevar(r, _una(ana), 1);
        assertTrue(_titular(4) != ana);
        caja.cobrar(c);
        vm.startPrank(cualquiera); // quien la entregó antes ya la contó con cero: que la entregue otra cuenta
        _relevar(r, _una(ana), 1);
        vm.stopPrank();
        assertEq(_titular(4), ana);
    }

    /// Sin nada ganado no manda nadie.
    function test_sin_pagos_no_hay_mayoria() public {
        address ana = _persona("ana");
        vm.warp(GENESIS + 548 * DIA);
        _relevar(_relevo(0, ana), _una(ana), 1);
        _relevar(_relevo(0, ana), new address[](0), 0);
        assertEq(liq.relevos(), 0);
        assertTrue(_titular(0) != ana);
    }

    // ------------------------------------------------------------ quién suma

    /// Suma quien ha cobrado las semanas que se piden para una silla caducada: 3 de cada 5, como mucho 26. A quien le falta una
    /// no le cuenta nada, por mucho que haya ganado, y su firma no estropea la entrega de las demás.
    function test_solo_suma_quien_tiene_las_semanas() public {
        address[] memory l = new address[](2);
        (l[0], l[1]) = (_persona("ana"), _persona("berto"));
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 3; ++k) {
            uint256 pagadas = [uint256(10), 43, 60][k];
            uint256 pide = [uint256(6), 25, 26][k];
            for (uint32 e = 73 - uint32(pagadas); e < 73; ++e) {
                // Al final trabajan las dos. Berto llega una semana más tarde y gana el triple.
                Pago[] memory p = new Pago[](3);
                p[0] = Pago(l[0], e + pide >= 73 ? 4e18 : 0, 0);
                p[1] = Pago(l[1], e + pide > 73 ? 12e18 : 0, 0);
                p[2] = Pago(address(0xABCD), 17e18 - p[0].nuevas - p[1].nuevas, 0);
                _pagarEpoca(e, 1e18, 0, p);
                _vivas(0, 9);
            }
            vm.warp(GENESIS + 548 * DIA);
            assertEq(liq.semanasPedidas(), pide);
            assertEq(caja.semanas(l[0]), pide);
            Liquidador.Relevo memory r = _relevo(4, l[0]);
            _relevar(r, l, 2);
            (uint256 suma, address ultima) = liq.apoyos(liq.resumenRelevo(r), address(this));
            assertEq(suma, caja.ganado(l[0]));
            assertEq(ultima, l[0] > l[1] ? l[0] : l[1]);
            vm.revertToState(foto);
        }
    }

    /// Ocho cuentas trabajan desde el principio y tres de ellas, hostiles, se sientan el DIA 372 y lo vetan todo. Más de la mitad de
    /// lo ganado es de veinte personas que llegaron el segundo semestre: con la red parada ya no pueden cobrar las semanas que les
    /// faltan. Devuelve el relevo que proponen todas menos las hostiles.
    function _bloqueoConGenteNueva() private returns (uint32 e, address[] memory todas_) {
        h = _grupo("honrada", 25);
        m = _grupo("mala", 3);
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            uint256 peso = 1e15 * (52 + 9 * uint256(e));
            uint256 n = e < 25 ? 5 : 25;
            Pago[] memory p = new Pago[](n + 4);
            for (uint256 i; i < n; ++i) {
                p[i] = Pago(h[i], 17 * peso, 0);
            }
            for (uint256 i; i < 3; ++i) {
                p[n + i] = Pago(m[i], 17 * peso + 17, 0);
            }
            p[n + 3] = Pago(address(0xABCD), 17, 0);
            _pagarEpoca(e, (n + 3) * peso + 4, 0, p);
            _vivas(0, 9);
        }
        assertEq(caja.semanas(h[0]), e);
        assertEq(caja.semanas(h[24]), e - 25);
        assertLt(caja.semanas(h[24]), liq.semanasPedidas());
        assertLt(5 * caja.ganado(h[0]) * 40, moneda.acunado() * 17, "las de siempre no llegan a la mitad");
        _seSientan(0, 3);
        todas_ = h;
    }

    function _relevan(address[] memory quienes, address nuevo) private returns (bool) {
        uint32 antes = liq.relevos();
        _relevar(_relevo(0, nuevo), quienes, quienes.length);
        return liq.relevos() > antes;
    }

    function _pasar(uint256 hasta) private {
        while (block.timestamp < hasta) {
            vm.warp(block.timestamp + 40 * DIA < hasta ? block.timestamp + 40 * DIA : hasta);
            _vivas(0, 9);
        }
    }

    /// El DIA 548 la gente nueva todavía no suma. Cuando la siguiente semana sin pagar empezó hace más de 240 DIA, sí: basta con
    /// haber cobrado una. Aquí, el 576.
    function test_un_bloqueo_con_gente_nueva_se_abre_a_los_240_dia() public {
        (uint32 e, address[] memory todas_) = _bloqueoConGenteNueva();
        _pasar(GENESIS + 548 * DIA);
        assertFalse(_relevan(todas_, h[0]));
        uint256 abre = GENESIS + (7 * uint256(e) + 240) * DIA;
        assertEq(abre, GENESIS + 576 * DIA);
        _pasar(abre);
        assertEq(liq.semanasPedidas(), 26);
        vm.prank(cualquiera);
        assertFalse(_relevan(todas_, h[0]));
        vm.warp(abre + 1);
        assertEq(liq.semanasPedidas(), 1);
        assertTrue(_relevan(todas_, h[0]));
        assertEq(_titular(0), h[0]);
    }

    /// LÍMITE. Si durante el bloqueo se pagan semanas vacías, esa fecha se aleja otro tanto cada vez y puede no llegar nunca. Por
    /// eso los programas no las cierran solos mientras haya una con trabajo que otras sillas no dejan pagar.
    function test_limite_semanas_vacias_durante_el_bloqueo_mueven_esa_fecha() public {
        (uint32 e, address[] memory todas_) = _bloqueoConGenteNueva();
        _pagarEpoca(e, 1, 0, _uno(address(0xABCD), 17, 0));
        _pasar(GENESIS + 576 * DIA + 1);
        assertEq(liq.semanasPedidas(), 26, "una sola la mueve 7 DIA");
        assertFalse(_relevan(todas_, h[0]));
        vm.warp(GENESIS + 583 * DIA + 1);
        assertEq(liq.semanasPedidas(), 1);
        for (++e; block.timestamp < GENESIS + 1000 * DIA; ++e) {
            _pagarEpoca(e, 1, 0, _uno(address(0xABCD), 17, 0));
            _vivas(0, 9);
        }
        assertEq(liq.semanasPedidas(), 26);
        vm.prank(cualquiera);
        assertFalse(_relevan(todas_, h[0]));
    }

    /// LÍMITE. El peor caso: tres llaves de la empresa robadas y, además, un mes de mucha potencia justo antes de parar la red. Con
    /// las dos cosas, una cuenta con cuatro semanas cobradas se lleva las nueve sillas el DIA 548. Con solo una de las dos, no.
    function test_limite_tres_llaves_robadas_y_un_mes_de_mucha_potencia() public {
        h = _grupo("honrada", 8);
        address ana = _persona("ana");
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 3; ++k) {
            bool potencia = k != 0;
            bool bloqueo = k != 1;
            uint32 e;
            for (; e < 73; ++e) {
                if (bloqueo && e == 40) break;
                uint256 peso = 1e15 * (e < 52 ? 52 + 9 * uint256(e) : 520);
                // Con el bloqueo, siete veces la potencia de las ocho juntas; sin él, hasta el DIA 548 hacen falta más.
                uint256 suyo = e + 4 >= (bloqueo ? 40 : 73) ? (potencia ? (bloqueo ? 7 : 14) : 1) * 8 * peso : 0;
                Pago[] memory p = new Pago[](9);
                for (uint256 i; i < 8; ++i) {
                    p[i] = Pago(h[i], 17 * peso, 0);
                }
                p[8] = Pago(ana, 17 * suyo, 0);
                _pagarEpoca(e, 8 * peso + suyo, 0, p);
                _vivas(0, 9);
            }
            assertEq(caja.semanas(ana), 4);
            assertEq(caja.ganado(ana) * 40 > moneda.acunado() * 17, potencia);
            // Desde el DIA 313, las sillas 6, 7 y 8 lo vetan todo. Cuatro de las otras pasan a la gente el 372, y no basta.
            while (bloqueo && block.timestamp < GENESIS + 480 * DIA) {
                _madurar(e);
                _publicar(_informe(e, U, 0, "raiz"), SEIS);
                _vetar(0x1c0);
                vm.warp(block.timestamp + 30 * DIA);
                _vivas(0, 9);
                if (_titular(0) == h[0] || block.timestamp <= GENESIS + 365 * DIA) continue;
                for (uint256 i; i < 4; ++i) {
                    vm.prank(h[i]);
                    liq.aspirar(i);
                }
                vm.warp(block.timestamp + 7 * DIA);
                for (uint256 i; i < 4; ++i) {
                    liq.ocupar(i);
                }
            }
            _pasar(GENESIS + 548 * DIA);
            assertEq(liq.semanasPedidas(), bloqueo ? 1 : 26);
            Liquidador.Relevo memory r = _nadie();
            for (uint256 i; i < 9; ++i) {
                r.nuevos[i] = _persona(string.concat("de ana", vm.toString(i)));
            }
            _relevar(r, _una(ana), 1);
            assertEq(liq.relevos(), k == 2 ? 1 : 0, "solo con las dos cosas");
            vm.revertToState(foto);
        }
    }

    /// LÍMITE. Las semanas se cumplen trabajando muy poco en cada una. Ocho personas trabajan igual desde el principio; alguien
    /// cobra una miseria durante medio año y el último mes pone 14 veces la potencia de las ocho juntas: se lleva las nueve.
    function test_limite_semanas_flojas_y_un_mes_de_mucha_potencia() public {
        h = _grupo("honrada", 8);
        address ana = _persona("ana");
        for (uint32 e; e < 73; ++e) {
            uint256 peso = 1e15 * (e < 52 ? 52 + 9 * uint256(e) : 520); // lo que se paga por ficha sube con el límite semanal
            uint256 suyo = e >= 69 ? 14 * 8 * peso : e >= 47 ? 1 : 0;
            Pago[] memory p = new Pago[](9);
            for (uint256 i; i < 8; ++i) {
                p[i] = Pago(h[i], 17 * peso, 0);
            }
            p[8] = Pago(ana, 17 * suyo, 0);
            _pagarEpoca(e, 8 * peso + suyo, 0, p);
            _vivas(0, 9);
        }
        vm.warp(GENESIS + 548 * DIA);
        assertEq(caja.semanas(ana), 26);
        _relevar(_relevo(0, ana), _una(ana), 1);
        assertEq(_titular(0), ana);
    }

    // ------------------------------------------------------------ cuándo

    function test_desde_el_dia_548_y_ni_un_segundo_antes() public {
        address ana = _persona("ana");
        _ganar(ana, U);
        vm.warp(GENESIS + 548 * DIA - 1);
        Liquidador.Relevo memory r = _relevo(0, ana);
        _noReleva(r, _una(ana), abi.encodeWithSelector(Liquidador.DemasiadoPronto.selector));
        _noReleva(r, new address[](0), abi.encodeWithSelector(Liquidador.DemasiadoPronto.selector));
        vm.warp(GENESIS + 548 * DIA);
        _relevar(r, _una(ana), 1);
        assertEq(_titular(0), ana);
    }

    /// Las firmas valen hasta su último segundo, y ninguna se cuenta con más de 60 DIA por delante. Todo en DIA.
    function test_plazo_de_las_firmas() public {
        for (uint256 k; k < 2; ++k) {
            _desplegar(k == 0 ? 86400 : 1800, 0);
            address ana = _persona("ana");
            _ganar(ana, U);
            uint256 foto = vm.snapshotState();
            vm.warp(GENESIS + 548 * DIA - 1);
            _noReleva(_relevo(0, ana), _una(ana), abi.encodeWithSelector(Liquidador.DemasiadoPronto.selector));
            vm.warp(GENESIS + 600 * DIA);
            Liquidador.Relevo memory r = _relevo(0, ana);
            r.caduca = uint40(block.timestamp + 60 * DIA + 1);
            _noReleva(r, _una(ana), abi.encodeWithSelector(Liquidador.PlazoExcesivo.selector));
            vm.warp(block.timestamp + 1);
            uint256 otra = vm.snapshotState();
            _relevar(r, _una(ana), 1);
            (address quien, uint40 hasta,,) = liq.asiento(0);
            assertEq(quien, ana);
            assertEq(hasta, block.timestamp + 365 * DIA);
            vm.revertToState(otra);
            vm.warp(r.caduca);
            _relevar(r, _una(ana), 1);
            assertEq(_titular(0), ana);
            vm.revertToState(otra);
            vm.warp(uint256(r.caduca) + 1);
            _noReleva(r, _una(ana), abi.encodeWithSelector(Liquidador.FirmasCaducadas.selector));
            vm.revertToState(foto);
        }
    }

    // ------------------------------------------------------------ firmas malas

    function _cuatro() private returns (Liquidador.Relevo memory r, address[] memory cuentas, bytes[] memory f) {
        h = _grupo("honrada", 5);
        _pagarEpoca(0, U, 0, _iguales(h, U));
        vm.warp(GENESIS + 548 * DIA);
        r = _relevo(0, h[4]);
        (cuentas, f) = _apoyan(r, h, 2);
    }

    /// Ninguna cuenta cuenta dos veces: ni en la misma entrega ni en otra posterior. Tampoco desordenadas.
    function test_firmas_repetidas_o_desordenadas() public {
        (Liquidador.Relevo memory r, address[] memory cuentas, bytes[] memory f) = _cuatro();
        uint256 foto = vm.snapshotState();
        address[] memory c = new address[](3);
        bytes[] memory g = new bytes[](3);
        (c[0], c[1], c[2], g[0], g[1], g[2]) = (cuentas[0], cuentas[1], cuentas[1], f[0], f[1], f[1]);
        vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
        liq.relevar(r, c, g);
        (c[1], c[2], g[1], g[2]) = (cuentas[0], cuentas[1], f[0], f[1]);
        vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
        liq.relevar(r, c, g);
        (cuentas[0], cuentas[1], f[0], f[1]) = (cuentas[1], cuentas[0], f[1], f[0]);
        vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
        liq.relevar(r, cuentas, f);
        (cuentas[0], cuentas[1], f[0], f[1]) = (cuentas[1], cuentas[0], f[1], f[0]);

        liq.relevar(r, cuentas, f);
        vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
        liq.relevar(r, cuentas, f);
        // Ni la dirección 0, que no puede firmar nada.
        vm.revertToState(foto);
        vm.expectRevert(Liquidador.CuentasDesordenadas.selector);
        liq.relevar(r, new address[](1), new bytes[](1));
        // Una lista de firmas más corta que la de cuentas.
        vm.expectRevert();
        liq.relevar(r, cuentas, new bytes[](1));
    }

    /// Una sola firma mala lo anula todo: de otra persona, vacía, de otro relevo, de otra red o de antes de un relevo.
    function test_firmas_que_no_valen() public {
        (Liquidador.Relevo memory r, address[] memory cuentas, bytes[] memory f) = _cuatro();
        bytes memory buena = f[1];
        f[1] = f[0];
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 1));
        liq.relevar(r, cuentas, f);
        f[1] = "";
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 1));
        liq.relevar(r, cuentas, f);
        f[1] = buena;

        for (uint256 k; k < 3; ++k) {
            Liquidador.Relevo memory otro = abi.decode(abi.encode(r), (Liquidador.Relevo));
            if (k == 0) otro.nuevos[0] = h[3];
            else if (k == 1) otro.nuevos[8] = h[3];
            else ++otro.caduca;
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
            liq.relevar(otro, cuentas, f);
        }
        vm.chainId(1);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(r, cuentas, f);
        vm.chainId(42161);
        liq.relevar(r, cuentas, f);
        assertTrue(_titular(0) != h[4], "dos de cinco no son la mitad");
    }

    /// Lo firmado y no usado deja de valer con el siguiente relevo. Así, algo que la gente ya no quiere no puede deshacer lo que
    /// decidió después, y nada se repite. Un relevo que no cambia ninguna silla sirve solo para eso.
    function test_un_relevo_anula_las_firmas_de_antes() public {
        h = _grupo("honrada", 5);
        _pagarEpoca(0, U, 0, _iguales(h, U));
        vm.warp(GENESIS + 548 * DIA);
        Liquidador.Relevo memory viejo = _relevo(0, h[0]);
        (address[] memory cuentas, bytes[] memory f) = _apoyan(viejo, h, 5);
        address antes = _titular(0);
        assertEq(liq.relevos(), 0);
        _relevar(_nadie(), h, 3);
        assertEq(liq.relevos(), 1);
        assertEq(_titular(0), antes);
        (, uint256 total) = liq.cambios(0, 0);
        assertEq(total, 9);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(viejo, cuentas, f);
        _relevar(viejo, h, 3); // hay que firmarlo otra vez
        assertEq(_titular(0), h[0]);
        assertEq(liq.relevos(), 2);
        (cuentas, f) = _apoyan(viejo, h, 0);
        liq.relevar(viejo, cuentas, f); // y tampoco se repite solo con lo que ya se contó
        assertEq(liq.relevos(), 2);
    }

    // ------------------------------------------------------------ varias entregas

    /// Las firmas se entregan por trozos y se van sumando. Cada cual lleva su cuenta: si fuera una para todos, a cualquiera le
    /// bastaría con entregar primero la firma de una cuenta con una dirección muy alta para que no cupiera ninguna más.
    function test_nadie_estropea_la_entrega_de_otro() public {
        h = _grupo("honrada", 5);
        _pagarEpoca(0, U, 0, _iguales(h, U));
        vm.warp(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _relevo(0, h[0]);
        (address[] memory cuentas, bytes[] memory f) = _apoyan(r, h, 5);
        bytes32 resumen = liq.resumenRelevo(r);

        // La más alta, entregada antes por quien quiere estorbar.
        address[] memory c = new address[](1);
        bytes[] memory g = new bytes[](1);
        (c[0], g[0]) = (cuentas[4], f[4]);
        vm.prank(cualquiera);
        liq.relevar(r, c, g);
        (uint256 suma, address ultima) = liq.apoyos(resumen, cualquiera);
        assertEq(suma, caja.ganado(cuentas[4]));
        assertEq(ultima, cuentas[4]);
        (suma, ultima) = liq.apoyos(resumen, address(this));
        assertEq(suma, 0);
        assertEq(ultima, address(0));

        for (uint256 i; i < 3; ++i) {
            assertTrue(_titular(0) != h[0]);
            (c[0], g[0]) = (cuentas[i], f[i]);
            liq.relevar(r, c, g);
            (suma, ultima) = liq.apoyos(resumen, address(this));
            assertEq(ultima, cuentas[i]);
        }
        assertEq(suma, caja.ganado(cuentas[0]) + caja.ganado(cuentas[1]) + caja.ganado(cuentas[2]));
        assertEq(_titular(0), h[0]);
    }

    // ------------------------------------------------------------ quién se sienta

    /// Se pueden cambiar varias a la vez, cruzarlas entre sí y renovar a quien ya está. Nadie acaba en dos.
    function test_quien_se_sienta() public {
        h = _grupo("honrada", 5);
        _pagarEpoca(0, U, 0, _iguales(h, U));
        vm.warp(GENESIS + 548 * DIA);
        address[9] memory a = _nueve();
        bytes memory invalido = abi.encodeWithSelector(Liquidador.AsientoInvalido.selector);

        Liquidador.Relevo memory r = _relevo(0, h[0]);
        r.nuevos[7] = h[0];
        _noReleva(r, h, invalido); // la misma en dos
        _noReleva(_relevo(0, a[8]), h, invalido); // ya tiene otra que no cambia

        r = _nadie();
        (r.nuevos[0], r.nuevos[8], r.nuevos[3], r.nuevos[5]) = (a[8], a[0], a[3], h[1]);
        vm.expectEmit(address(liq));
        emit Liquidador.AsientoCambiado(0, a[0], a[8], uint40(block.timestamp + 365 * DIA), true);
        vm.expectEmit(address(liq));
        emit Liquidador.AsientoCambiado(3, a[3], a[3], uint40(block.timestamp + 365 * DIA), true);
        vm.expectEmit(address(liq));
        emit Liquidador.AsientoCambiado(5, a[5], h[1], uint40(block.timestamp + 365 * DIA), true);
        vm.expectEmit(address(liq));
        emit Liquidador.AsientoCambiado(8, a[8], a[0], uint40(block.timestamp + 365 * DIA), true);
        _relevar(r, h, 3);
        address[9] memory debe = [a[8], a[1], a[2], a[3], a[4], h[1], a[6], a[7], a[0]];
        for (uint256 i; i < 9; ++i) {
            assertEq(_titular(i), debe[i]);
        }
        (Liquidador.Cambio[] memory l, uint256 total) = liq.cambios(9, 10);
        assertEq(total, 13);
        uint8[4] memory silla = [0, 3, 5, 8];
        for (uint256 k; k < 4; ++k) {
            assertEq(l[k].silla, silla[k]);
            assertEq(l[k].desde, block.timestamp);
            assertEq(l[k].quien, debe[silla[k]]);
        }
        (, uint40 hasta,, bool merito) = liq.asiento(1);
        assertEq(hasta, GENESIS + 365 * DIA, "las demas no cambian");
        assertFalse(merito);
    }

    /// Quien esperaba esa silla ya no la espera, y ningún nombramiento puede deshacer lo que decidió la mayoría.
    function test_lo_demas_queda_como_tras_ocupar() public {
        h = _grupo("honrada", 5);
        _pagarEpoca(0, U, 0, _iguales(h, U));
        vm.warp(GENESIS + 548 * DIA + 1);
        vm.prank(h[1]);
        liq.aspirar(0);
        _relevar(_relevo(0, h[0]), h, 3);
        (address espera,) = liq.aspirante(0);
        assertEq(espera, address(0));
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        vm.prank(h[1]);
        liq.aspirar(1); // libre para pedir otra
        _acepta(h[2]);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SillaPorMerito.selector);
        liq.nombrar(0, h[0], h[2]);
        // Quien firma con esa silla es ya quien se sentó.
        _publicar(_informe(1, U, 0, "raiz"), SEIS);
        _vetar(TRES);
    }

    // ------------------------------------------------------------ lo que habían dejado a medias los de antes

    /// Cinco honradas que han ganado todo, en el DIA 549, y las nueve sillas para ellas y cuatro más.
    function _lasNueve() private returns (Liquidador.Relevo memory r) {
        h = _grupo("honrada", 5);
        for (uint32 e; e < 3; ++e) {
            _pagarEpoca(e, U, 0, _iguales(h, U));
        }
        vm.warp(GENESIS + 549 * DIA);
        _vivas(0, 9);
        address[] memory mas = _grupo("suplente", 4);
        r = _nadie();
        for (uint256 i; i < 9; ++i) {
            r.nuevos[i] = i < 5 ? h[i] : mas[i - 5];
        }
    }

    /// Un informe publicado antes sigue ahí, y las nuevas lo pueden vetar. Las firmas de las de antes ya no valen para nada.
    function test_un_informe_a_medias_lo_vetan_las_nuevas() public {
        Liquidador.Relevo memory r = _lasNueve();
        _publicar(_informe(3, U, 0, "falso"), TODAS);
        bytes[] memory viejas = _firmas(liq.resumenVeto(), TODAS);
        (, bytes32 id, uint40 fin) = liq.pendiente();
        _relevar(r, h, 3);
        (, bytes32 sigue, uint40 finDespues) = liq.pendiente();
        assertEq(sigue, id);
        assertEq(finDespues, fin);
        uint256 foto = vm.snapshotState();
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.vetar(viejas);
        _vetar(0x1c0);
        assertEq(liq.vetos(3), 1);
        // Si nadie lo veta, se paga: el relevo no anula nada por su cuenta.
        vm.revertToState(foto);
        _finalizar();
        assertEq(moneda.proximaEpoca(), 4);
    }

    /// Una acción anunciada por las de antes también la pueden vetar las nuevas. Las firmas guardadas y sin anunciar no valen.
    function test_una_accion_anunciada_la_vetan_las_nuevas() public {
        Liquidador.Relevo memory r = _lasNueve();
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.burn, (1e18)), "llevarse algo");
        bytes32 id = _programar(a, SEIS);
        Liquidador.Accion memory b = _accion(address(moneda), abi.encodeCall(moneda.burn, (2e18)), "guardada");
        bytes[] memory guardadas = _firmas(liq.resumenAccion(b), TODAS);
        _relevar(r, h, 3);
        _vetarAccion(id, TRES);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert();
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.programar(b, guardadas);
    }

    /// Un nombramiento anunciado antes no puede deshacer el relevo, ni en una silla que cambió ni en una renovada. En una que
    /// no se tocó sigue su curso, y se puede vetar.
    function test_un_nombramiento_anunciado_no_deshace_el_relevo() public {
        Liquidador.Relevo memory r = _lasNueve();
        address titere = _persona("titere");
        address[9] memory a = _nueve();
        r.nuevos[1] = a[1]; // la 1 se renueva y la 2 no se toca
        r.nuevos[2] = address(0);
        _acepta(titere);
        Liquidador.Accion[3] memory n;
        bytes32[3] memory id;
        for (uint256 i; i < 3; ++i) {
            n[i] = _accion(address(liq), abi.encodeCall(liq.nombrar, (i, a[i], titere)), bytes32(i + 1));
            id[i] = _programar(n[i], SEIS);
        }
        _relevar(r, h, 3);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.OtroTitular.selector);
        fondo.execute(n[0].destino, 0, n[0].datos, 0, n[0].sal);
        vm.expectRevert(Liquidador.SillaPorMerito.selector);
        fondo.execute(n[1].destino, 0, n[1].datos, 0, n[1].sal);
        uint256 foto = vm.snapshotState();
        _ejecutar(n[2]);
        assertEq(_titular(2), titere);
        vm.revertToState(foto);
        _vetarAccion(id[2], 0x1c0);
        vm.expectRevert();
        fondo.execute(n[2].destino, 0, n[2].datos, 0, n[2].sal);
    }

    /// Una petición viva a una silla que cambia se acaba. A una que no cambia, sigue. Y quien se sienta por el relevo deja de
    /// esperar la que había pedido.
    function test_las_peticiones_vivas_tras_un_relevo() public {
        Liquidador.Relevo memory r = _lasNueve();
        r.nuevos[1] = address(0);
        r.nuevos[2] = address(0);
        address ana = _persona("ana");
        address berto = _persona("berto");
        Pago[] memory p = new Pago[](2);
        p[0] = Pago(ana, 5e18, 0);
        p[1] = Pago(berto, 12e18, 0);
        _pagarEpoca(5, 1e18, 0, p);
        vm.prank(ana);
        liq.aspirar(0);
        vm.prank(berto);
        liq.aspirar(1);
        vm.prank(h[2]);
        liq.aspirar(2); // la van a sentar en otra
        r.nuevos[3] = h[2];
        uint256 pedidas = block.timestamp;
        _relevar(r, h, 3);
        address[3] memory debe = [address(0), berto, address(0)];
        for (uint256 i; i < 3; ++i) {
            (address quien,) = liq.aspirante(i);
            assertEq(quien, debe[i]);
        }
        vm.warp(pedidas + 7 * DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(2);
        liq.ocupar(1);
        assertEq(_titular(1), berto);
    }

    /// LÍMITE. Con ocho sillas los de antes pudieron confirmar algo en firme, y eso no lo para nadie: tampoco las nuevas.
    function test_limite_lo_confirmado_con_ocho_no_lo_paran_las_nuevas() public {
        Liquidador.Relevo memory r = _lasNueve();
        bytes memory datos = abi.encodeCall(moneda.burn, (1e18));
        _vetarAccion(_programar(_accion(address(moneda), datos, "1"), SEIS), TRES);
        Liquidador.Accion memory a = _accion(address(moneda), datos, "2");
        a.firme = true;
        bytes32 id = _programar(a, OCHO);
        _publicar(_informe(3, U, 0, "falso"), SEIS);
        _vetar(TRES);
        Liquidador.Informe memory falso = _informe(3, U, 0, "falso");
        falso.firme = true;
        _publicar(falso, OCHO);
        _relevar(r, h, 3);
        bytes[] memory f = _firmas(liq.resumenVeto(), TODAS);
        vm.expectRevert(Liquidador.NoSePuedeVetar.selector);
        liq.vetar(f);
        f = _firmas(_resumenVetoDe(id), TODAS);
        vm.expectRevert(Liquidador.NoSePuedeVetar.selector);
        liq.vetarAccion(id, f);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(a);
        _finalizar();
    }

    // ------------------------------------------------------------ alguien traiciona desde dentro

    /// Si la propuesta deja sillas como están, cualquiera de los propuestos puede sentarse antes en una de esas y hacer que
    /// falle entera: nadie puede tener dos. Con las nueve en la propuesta da igual lo que haga.
    function test_con_las_nueve_en_la_propuesta_nadie_puede_romperla_desde_dentro() public {
        Liquidador.Relevo memory todas_ = _lasNueve();
        address traidora = h[3];
        Liquidador.Relevo memory tres = _nadie();
        (tres.nuevos[0], tres.nuevos[1], tres.nuevos[2]) = (h[0], h[1], traidora);
        vm.prank(traidora);
        liq.aspirar(3); // ha caducado, y ella tiene más mérito que la empresa
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(3);
        _noReleva(tres, h, abi.encodeWithSelector(Liquidador.AsientoInvalido.selector));
        _relevar(todas_, h, 3);
        for (uint256 i; i < 9; ++i) {
            assertEq(_titular(i), todas_.nuevos[i]);
        }
    }

    // ------------------------------------------------------------ una sola mayoría

    /// Con la moneda cerrada, lo ganado entre todas las cuentas no pasa nunca de 17 de cada 20 monedas creadas, ni con cuentas
    /// falsas que lo intenten: así no puede haber dos mayorías a la vez.
    function testFuzz_cerrada_ni_con_cuentas_falsas_hay_dos_mayorias(uint256 u, uint256 recarga, uint256 pide) public {
        address ana = _persona("ana");
        address ladrona = _persona("ladrona");
        u = bound(u, 1, 1e21);
        recarga = bound(recarga, 0, _ganar(ana, U));
        pide = bound(pide, 0, 17 * u + recarga);
        vm.prank(ana);
        moneda.transfer(address(caja), recarga);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, _uno(ladrona, pide, 0));
        _madurar(1);
        _publicar(_informe(1, u, recarga, raiz), SEIS);
        _finalizar();
        if (pide > 17 * u) vm.expectRevert(stdError.arithmeticError);
        caja.cobrar(c);
        assertLe((caja.ganado(ana) + caja.ganado(ladrona)) * 20, moneda.acunado() * 17);
    }

    /// LÍMITE. Con la moneda abierta sí. Quien firma las cuentas puede apuntar como trabajo nuevo el 70 % de lo que las personas
    /// habían recargado, y fabricarse otra mayoría que deshaga el relevo. Como con cuentas falsas del todo, hay que llegar
    /// antes de que se pague la primera.
    function test_limite_abierta_unas_cuentas_falsas_fabrican_otra_mayoria() public {
        _desplegar(86400, 0, 0);
        h = _grupo("honrada", 1);
        uint256 v = _ganar(h[0], U);
        vm.prank(h[0]);
        moneda.transfer(address(caja), v);
        m = _grupo("ladrona", 1);
        uint256 falsas = 17 + v * 70 / 100;
        _pagarEpoca(1, 1, v, _uno(m[0], falsas, 0));
        assertGt((caja.ganado(h[0]) + caja.ganado(m[0])) * 20, moneda.acunado() * 17);
        vm.warp(GENESIS + 548 * DIA);
        _relevar(_relevo(0, h[0]), h, 1);
        assertEq(_titular(0), h[0]);
        _relevar(_relevo(0, m[0]), m, 1);
        assertEq(_titular(0), m[0]);
    }

    /// Una cuenta que es un contrato apoya igual: se le pregunta a ella si la firma vale.
    function test_una_cuenta_de_contrato_tambien_apoya() public {
        address ana = _persona("ana");
        address cartera = address(new CarteraDeUno(ana));
        _ganar(cartera, U);
        vm.warp(GENESIS + 548 * DIA);
        Liquidador.Relevo memory r = _relevo(0, ana);
        bytes[] memory f = new bytes[](1);
        f[0] = _firma(_persona("otra"), liq.resumenRelevo(r));
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.relevar(r, _una(cartera), f);
        f[0] = _firma(ana, liq.resumenRelevo(r));
        liq.relevar(r, _una(cartera), f);
        assertEq(_titular(0), ana);
    }

    /// LÍMITE. Cuenta todo lo ganado desde el principio, también lo de quien ya se fue. Si más de la mitad es de gente que no
    /// aparece, el resto no puede hacer nada, aunque sean todos los que quedan.
    function test_limite_si_la_mitad_se_fue_no_hay_relevo() public {
        (address[] memory quedan, address[] memory seFueron) = (_grupo("queda", 9), _grupo("se fue", 1));
        Pago[] memory p = new Pago[](10);
        for (uint256 i; i < 9; ++i) {
            p[i] = Pago(quedan[i], 100, 0);
        }
        p[9] = Pago(seFueron[0], 900, 0);
        p[9].nuevas += 17 * 106 - 1800;
        _pagarEpoca(0, 106, 0, p);
        vm.warp(GENESIS + 3000 * DIA);
        _relevar(_relevo(0, quedan[0]), quedan, 9);
        assertTrue(_titular(0) != quedan[0]);
    }
}
