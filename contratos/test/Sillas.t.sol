// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Base} from "./Base.sol";

contract SillasTest is Base {
    address ana;
    address berto;
    address carla;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
        berto = _persona("berto");
        carla = _persona("carla");
    }

    /// Da mérito directamente: `n` semanas y `v` monedas ganadas. El camino de verdad se prueba aparte.
    function _merito(address quien, uint32 n, uint256 v) private {
        bytes32 hueco = _hueco(abi.encodeCall(caja.semanas, (quien)));
        vm.store(address(caja), hueco, bytes32(uint256(n)));
        hueco = _hueco(abi.encodeCall(caja.ganado, (quien)));
        vm.store(address(caja), hueco, bytes32(v));
        assertEq(caja.semanas(quien), n);
        assertEq(caja.ganado(quien), v);
    }

    function _hueco(bytes memory lectura) private returns (bytes32) {
        vm.record();
        (bool bien,) = address(caja).call(lectura);
        assertTrue(bien);
        (bytes32[] memory leidos,) = vm.accesses(address(caja));
        return leidos[leidos.length - 1];
    }

    /// Paga las últimas `n` semanas que da tiempo a pagar antes de que caduquen las cuatro primeras sillas, y se queda en
    /// el último instante de su plazo con las nueve vivas. Con 47 es una red que ha pagado todas.
    function _hastaLaCaducidad(uint32 n) private {
        address alguien = _persona("alguien");
        for (uint32 e = 47 - n; e < 47; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(alguien, 17e18, 0));
        }
        vm.warp(GENESIS + 365 * DIA);
        _vivas(0, 9);
    }

    function _aspirar(address quien, uint256 i) private {
        vm.prank(quien);
        liq.aspirar(i);
    }

    function _noAspira(address quien, uint256 i, bytes4 motivo) private {
        vm.prank(quien);
        vm.expectRevert(motivo);
        liq.aspirar(i);
    }

    function _comprobarNueve() private view {
        for (uint256 i; i < 9; ++i) {
            assertTrue(_titular(i) != address(0), "silla vacia");
            for (uint256 j; j < i; ++j) {
                assertTrue(_titular(i) != _titular(j), "titular repetido");
            }
        }
    }

    // ------------------------------------------------------------ historia de las sillas

    function _cambio(uint256 k, uint256 silla, uint256 desde, address quien) private view {
        (Liquidador.Cambio[] memory l,) = liq.cambios(k, 1);
        assertEq(l.length, 1);
        assertEq(l[0].silla, silla);
        assertEq(l[0].desde, desde);
        assertEq(l[0].quien, quien);
    }

    /// Con lecturas basta para saber quién tuvo cada silla en cada momento.
    function test_historia_de_las_sillas() public {
        address[9] memory a = _nueve();
        (Liquidador.Cambio[] memory l, uint256 total) = liq.cambios(0, 100);
        assertEq(total, 9);
        assertEq(l.length, 9);
        for (uint256 i; i < 9; ++i) {
            _cambio(i, i, AHORA, a[i]);
        }
        _acepta(ana);
        vm.warp(AHORA + 10 * DIA);
        vm.prank(address(fondo));
        liq.nombrar(8, a[8], ana);
        _cambio(9, 8, AHORA + 10 * DIA, ana);
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(berto, 1, 1);
        _aspirar(berto, 3);
        (, total) = liq.cambios(0, 0);
        assertEq(total, 10, "pedir una silla no es ocuparla");
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(3);
        _cambio(10, 3, block.timestamp, berto);
        _presente(0); // las señales de vida no se apuntan
        (, total) = liq.cambios(0, 0);
        assertEq(total, 11);
    }

    function testFuzz_historia_por_trozos(uint256 desde, uint256 n) public view {
        if (desde % 2 == 0) desde %= 12;
        if (n % 2 == 0) n %= 12;
        address[9] memory a = [
            _titular(0),
            _titular(1),
            _titular(2),
            _titular(3),
            _titular(4),
            _titular(5),
            _titular(6),
            _titular(7),
            _titular(8)
        ];
        (Liquidador.Cambio[] memory l, uint256 total) = liq.cambios(desde, n);
        assertEq(total, 9);
        uint256 quedan = desde >= 9 ? 0 : 9 - desde;
        assertEq(l.length, n < quedan ? n : quedan);
        for (uint256 i; i < l.length; ++i) {
            assertEq(l[i].silla, desde + i);
            assertEq(l[i].quien, a[desde + i]);
        }
    }

    // ------------------------------------------------------------ silla callada

    function test_silla_viva_no_se_puede_pedir() public {
        _merito(ana, 100, 1e24);
        for (uint256 i; i < 9; ++i) {
            _noAspira(ana, i, Liquidador.SillaOcupada.selector);
        }
        vm.warp(AHORA + 60 * DIA);
        _noAspira(ana, 0, Liquidador.SillaOcupada.selector);
        vm.warp(AHORA + 60 * DIA + 1);
        _aspirar(ana, 0);
        _noAspira(berto, 9, Liquidador.SillaInexistente.selector);
        _noAspira(berto, type(uint256).max, Liquidador.SillaInexistente.selector);
    }

    function test_callada_basta_una_semana_pagada() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
        _merito(ana, 0, 1e27); // haber ganado sin semanas es imposible, pero por si acaso
        _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
        _merito(ana, 1, 1);
        vm.expectEmit(address(liq));
        emit Liquidador.NuevoAspirante(0, ana);
        _aspirar(ana, 0);
        (address quien, uint40 desde) = liq.aspirante(0);
        assertEq(quien, ana);
        assertEq(desde, block.timestamp);
        assertEq(_titular(0), _nueve()[0], "hasta que se ocupa, sigue el titular");
    }

    function test_ocupar_a_los_7_dia_justos() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        _aspirar(ana, 0);
        uint256 t = block.timestamp;
        vm.warp(t + 7 * DIA - 1);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(0);
        vm.warp(t + 7 * DIA);
        vm.expectEmit(address(liq));
        emit Liquidador.AsientoCambiado(0, _nueve()[0], ana, uint40(block.timestamp + 365 * DIA), true);
        vm.prank(cualquiera);
        liq.ocupar(0);
        (address quien, uint40 hasta, uint40 vivo, bool merito) = liq.asiento(0);
        assertEq(quien, ana);
        assertEq(hasta, block.timestamp + 365 * DIA, "plazo nuevo de 365 DIA");
        assertEq(vivo, block.timestamp);
        assertTrue(merito);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        vm.expectRevert(Liquidador.SillaInexistente.selector);
        liq.ocupar(9);
        _comprobarNueve();
    }

    /// Quien perdió la silla ya no firma; quien la ganó, sí.
    function test_quien_firma_es_el_titular_de_ahora() public {
        address antes = _titular(0);
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        Liquidador.Informe memory r = _informe(0, 1, 0, "raiz");
        bytes32 d = liq.resumenInforme(r);
        bytes[] memory f = _firmas(d, SEIS);
        f[0] = _firma(antes, d);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, f);
        (,, uint40 vivo,) = liq.asiento(0);
        vm.warp(block.timestamp + 1);
        _acepta(antes); // ya no es una señal de vida de la silla
        (,, uint40 despues,) = liq.asiento(0);
        assertEq(despues, vivo);
        _publicar(r, SEIS);
    }

    /// Una sola señal de vida, por `presente` o por una firma, tumba la candidatura a una silla callada.
    function test_una_senal_de_vida_conserva_la_silla() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(block.timestamp + 7 * DIA - 1);
        uint256 foto = vm.snapshotState();
        _presente(0);
        vm.warp(block.timestamp + 1);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        _noAspira(ana, 0, Liquidador.SillaOcupada.selector);

        vm.revertToState(foto);
        _madurar(0);
        _publicar(_informe(0, 1, 0, "raiz"), SEIS); // firma la silla 0
        vm.warp(block.timestamp + 1);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
    }

    /// Una candidatura vieja no despierta en el siguiente silencio: hay que volver a avisar 7 DIA.
    function test_una_candidatura_vieja_no_vale_para_otro_silencio() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(block.timestamp + DIA);
        _presente(0);
        vm.warp(block.timestamp + 60 * DIA + 1); // callada otra vez, y ana pidió la silla hace 61 DIA
        (address quien,) = liq.aspirante(0);
        assertEq(quien, address(0));
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        _aspirar(ana, 0);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(0);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        assertEq(_titular(0), ana);
    }

    // ------------------------------------------------------------ silla caducada

    function test_caducada_pide_26_semanas_y_mas_merito_que_su_dueno() public {
        // Las sillas de la empresa siguen vivas, pero a los 365 DIA caducan las cuatro primeras.
        _hastaLaCaducidad(47);
        _merito(ana, 200, 1);
        _noAspira(ana, 0, Liquidador.SillaOcupada.selector);
        vm.warp(AHORA + 365 * DIA + 1);
        _merito(ana, 25, 1e27);
        _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
        _merito(_titular(0), 26, 5);
        _merito(ana, 26, 5);
        _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector); // un empate no basta
        _merito(ana, 26, 6);
        _noAspira(ana, 4, Liquidador.SillaOcupada.selector); // las otras cinco aún tienen plazo
        _noAspira(ana, 8, Liquidador.SillaOcupada.selector);
        _aspirar(ana, 0);
        // Que el titular siga firmando no lo salva: su plazo terminó.
        vm.warp(block.timestamp + 7 * DIA - 1);
        _presente(0);
        vm.warp(block.timestamp + 1);
        liq.ocupar(0);
        assertEq(_titular(0), ana);
    }

    /// Semanas cobradas que hacen falta para una silla caducada, según cuántas se hayan pagado: 3 de cada 5, como mucho
    /// 26. Quien no ha cobrado ninguna no puede pedirla nunca.
    function test_semanas_necesarias_segun_las_pagadas() public {
        uint8[9] memory pagadas = [0, 1, 2, 3, 4, 5, 43, 44, 47];
        uint8[9] memory pide = [1, 1, 1, 1, 2, 3, 25, 26, 26];
        uint256 nacimiento = vm.snapshotState();
        for (uint256 k; k < 9; ++k) {
            _hastaLaCaducidad(pagadas[k]);
            vm.warp(GENESIS + 365 * DIA + 1);
            _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
            for (uint32 n = 1; n < pide[k]; ++n) {
                _merito(ana, n, 1e26);
                _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
            }
            _merito(ana, pide[k], 1);
            _aspirar(ana, 0);
            vm.revertToState(nacimiento);
        }
    }

    /// Con 44 semanas pagadas o más, vetar no rebaja lo que se pide: siguen siendo 26 mientras la red no lleve 240 DIA
    /// parada del todo.
    function test_vetar_no_rebaja_lo_que_se_pide() public {
        _hastaLaCaducidad(44);
        _madurar(47);
        _merito(ana, 25, 1e26);
        uint256 limite = moneda.inicioDeEpoca(47) + 240 * DIA;
        while (block.timestamp < limite) {
            _publicar(_informe(47, 1, 0, "raiz"), 0x1f8);
            _vetar(TRES);
            _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
            vm.warp(block.timestamp + 10 * DIA < limite ? block.timestamp + 10 * DIA : limite);
        }
        assertGt(liq.vetos(47), 15);
        _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
        vm.warp(limite + 1);
        _aspirar(ana, 0);
    }

    function test_plazos_4_3_2() public {
        _merito(ana, 26, 1);
        for (uint256 i; i < 9; ++i) {
            uint256 plazo = i < 4 ? 365 : i < 7 ? 548 : 731;
            vm.warp(GENESIS + plazo * DIA - 1);
            _presente(i);
            vm.warp(GENESIS + plazo * DIA);
            _noAspira(ana, i, Liquidador.SillaOcupada.selector);
            vm.warp(GENESIS + plazo * DIA + 1);
            uint256 foto = vm.snapshotState();
            _aspirar(ana, i);
            vm.revertToState(foto);
        }
    }

    /// Caso límite: la silla está callada y además caducada, la pide alguien con una sola semana, y el dueño vuelve
    /// a tiempo. La silla ya solo está caducada, así que hacen falta 26 semanas: esa candidatura no vale.
    function test_si_el_dueno_de_una_caducada_vuelve_hace_falta_el_merito_grande() public {
        _hastaLaCaducidad(47);
        vm.warp(AHORA + 426 * DIA); // callada y caducada
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(block.timestamp + 6 * DIA);
        _presente(0);
        vm.warp(block.timestamp + DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        // Quien sí cumple lo que se pide a una caducada la consigue aunque el dueño vuelva.
        _merito(berto, 26, 1);
        _aspirar(berto, 0);
        vm.warp(block.timestamp + 6 * DIA);
        _presente(0);
        vm.warp(block.timestamp + DIA);
        liq.ocupar(0);
        assertEq(_titular(0), berto);
    }

    /// Con un empate justo, la silla caducada se queda como está: ni se puede pedir ni, si el dueño empata durante el
    /// aviso, se pierde.
    function test_un_empate_deja_la_silla_a_su_dueno() public {
        _hastaLaCaducidad(47);
        vm.warp(AHORA + 425 * DIA); // última señal hace 60 DIA justos: ha caducado, pero aún no está callada
        address dueno = _titular(0);
        _merito(dueno, 30, 100);
        _merito(ana, 30, 100);
        _noAspira(ana, 0, Liquidador.MeritoInsuficiente.selector);
        _merito(ana, 30, 101);
        _aspirar(ana, 0);
        vm.warp(block.timestamp + 7 * DIA);
        uint256 foto = vm.snapshotState();
        liq.ocupar(0);
        assertEq(_titular(0), ana);
        vm.revertToState(foto);
        _merito(dueno, 30, 101); // le basta con cobrar: no hace falta ninguna otra señal
        (address quien,) = liq.aspirante(0);
        assertEq(quien, address(0));
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
    }

    // ------------------------------------------------------------ orden por mérito

    function test_solo_desplaza_quien_tiene_mas_merito() public {
        // Siete épocas pagadas: cuentan como mucho cuatro semanas. La silla 8 no firma ninguna y está callada.
        address alguien = _persona("alguien");
        for (uint32 e; e < 7; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(alguien, 17e18, 0));
        }
        _merito(ana, 3, 10);
        _merito(berto, 3, 10);
        _merito(carla, 3, 11);
        _aspirar(ana, 8);
        _noAspira(berto, 8, Liquidador.MeritoInsuficiente.selector); // empate: se queda quien llegó antes
        vm.warp(block.timestamp + 5 * DIA);
        _aspirar(carla, 8);
        (address quien, uint40 desde) = liq.aspirante(8);
        assertEq(quien, carla);
        assertEq(desde, block.timestamp, "quien desplaza empieza su propio aviso de 7 DIA");
        vm.warp(block.timestamp + 2 * DIA);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(8);
        _merito(berto, 4, 0); // hasta las que hacen falta, una semana más pesa más que cualquier cantidad ganada
        _aspirar(berto, 8);
        _merito(ana, 100, 0); // de ahí en adelante ya no cuentan
        _noAspira(ana, 8, Liquidador.MeritoInsuficiente.selector);
        _merito(ana, 4, 1); // y decide lo ganado
        _aspirar(ana, 8);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(8);
        assertEq(_titular(8), ana);
    }

    /// El mérito, con cada número de épocas pagadas: semanas, sin contar más de 3 de cada 5 ni de 26, y después lo ganado.
    function test_merito_segun_las_pagadas() public {
        uint8[7] memory pagadas = [1, 2, 5, 10, 43, 44, 47];
        uint8[7] memory cuentan = [0, 1, 3, 6, 25, 26, 26];
        uint256 nacimiento = vm.snapshotState();
        for (uint256 k; k < 7; ++k) {
            _hastaLaCaducidad(pagadas[k]);
            for (uint32 n; n < 60; n += 3) {
                _merito(ana, n, 7);
                assertEq(liq.meritoDe(ana), uint256(n < cuentan[k] ? n : cuentan[k]) * 2 ** 128 + 7);
            }
            vm.warp(moneda.inicioDeEpoca(47) + 1000 * DIA); // con la red parada se mide igual
            assertEq(liq.meritoDe(ana), uint256(cuentan[k]) * 2 ** 128 + 7);
            assertEq(liq.meritoDe(berto), 0);
            vm.revertToState(nacimiento);
        }
    }

    /// Una petición vale entre los 7 y los 14 DIA. Después no la puede ocupar nadie, no estorba a quien venga y hay que
    /// volver a pedirla, con su aviso.
    function test_una_peticion_caduca_a_los_14_dia() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 5);
        _merito(berto, 1, 4);
        _aspirar(ana, 0);
        uint256 t = block.timestamp;
        vm.warp(t + 14 * DIA);
        uint256 foto = vm.snapshotState();
        liq.ocupar(0);
        assertEq(_titular(0), ana);
        vm.revertToState(foto);
        _noAspira(berto, 0, Liquidador.MeritoInsuficiente.selector);
        _noAspira(ana, 1, Liquidador.YaAspira.selector);
        vm.warp(t + 14 * DIA + 1);
        (address quien, uint40 desde) = liq.aspirante(0);
        assertEq(quien, address(0));
        assertEq(desde, 0);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        foto = vm.snapshotState();
        _aspirar(berto, 0); // con menos mérito que la caducada
        vm.revertToState(foto);
        _aspirar(ana, 0);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(0);
    }

    // ------------------------------------------------------------ una cuenta, una silla

    function test_nadie_se_sienta_en_dos_sillas() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 5, 5);
        _aspirar(ana, 0);
        _noAspira(ana, 1, Liquidador.YaAspira.selector);
        _noAspira(ana, 0, Liquidador.YaAspira.selector); // ni repetir la misma, que alargaría la espera de todos
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        _noAspira(ana, 1, Liquidador.YaSentado.selector);
        address titular = _titular(2);
        _merito(titular, 50, 50);
        _noAspira(titular, 1, Liquidador.YaSentado.selector);
        _comprobarNueve();
    }

    /// A quien espera una silla no se le puede sentar en otra: sería una forma de quitarlo de en medio.
    function test_no_se_nombra_a_quien_espera_otra_silla() public {
        vm.warp(AHORA + 55 * DIA);
        _vivas(1, 9);
        _acepta(ana);
        Liquidador.Accion memory a = _accion(address(liq), abi.encodeCall(liq.nombrar, (8, _titular(8), ana)), "n");
        _programar(a, 0x1f8);
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(AHORA + 62 * DIA);
        vm.expectRevert(Liquidador.YaAspira.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.warp(AHORA + 67 * DIA + 1);
        liq.ocupar(0);
        assertEq(_titular(0), ana);
        vm.expectRevert(Liquidador.AsientoInvalido.selector); // ni una vez sentada
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        _comprobarNueve();
    }

    /// Desplazada o con la silla recuperada por su dueño, la candidata puede pedir otra.
    function test_una_candidatura_muerta_no_ata() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _merito(berto, 2, 2);
        _aspirar(ana, 0);
        _aspirar(berto, 0);
        _aspirar(ana, 1);
        _presente(1);
        _aspirar(ana, 2);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        liq.ocupar(2);
        assertEq(_titular(0), berto);
        assertEq(_titular(2), ana);
    }

    /// El más fuerte no puede reservarse todas las sillas libres: solo retrasa la que pide.
    function test_el_mas_fuerte_no_bloquea_las_demas() public {
        vm.warp(AHORA + 60 * DIA + 1);
        address fuerte = _persona("fuerte");
        _merito(fuerte, 1000, 1e26);
        _aspirar(fuerte, 0);
        for (uint256 i = 1; i < 9; ++i) {
            address t = _trabajador(i);
            _merito(t, 1, i);
            _noAspira(fuerte, i, Liquidador.YaAspira.selector);
            _aspirar(t, i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 9; ++i) {
            liq.ocupar(i);
        }
        _comprobarNueve();
    }

    // ------------------------------------------------------------ nombrar

    function _nombrar(uint256 i, address actual, address nuevo) private returns (Liquidador.Accion memory a) {
        _acepta(nuevo);
        a = _accion(
            address(liq), abi.encodeCall(liq.nombrar, (i, actual, nuevo)), keccak256(abi.encode(i, actual, nuevo))
        );
        _programar(a, SEIS);
    }

    function test_nombrar_no_alarga_el_plazo() public {
        (address antes, uint40 hasta,,) = liq.asiento(8);
        Liquidador.Accion memory a = _nombrar(8, antes, ana);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(a);
        (address quien, uint40 h, uint40 vivo, bool merito) = liq.asiento(8);
        assertEq(quien, ana);
        assertEq(h, hasta);
        assertEq(vivo, block.timestamp);
        assertFalse(merito);
        _comprobarNueve();
    }

    /// Un nombramiento aprobado hace semanas no puede echar a quien se sentó después.
    function test_nombramiento_viejo_no_vale() public {
        address antes = _titular(8);
        Liquidador.Accion memory a = _nombrar(8, antes, ana);
        Liquidador.Accion memory b = _nombrar(8, antes, berto);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(b);
        vm.warp(block.timestamp + 20 * DIA);
        vm.expectRevert(Liquidador.OtroTitular.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        assertEq(_titular(8), berto);
    }

    function test_nombrar_datos_malos() public {
        _acepta(ana);
        vm.startPrank(address(fondo));
        address t0 = _titular(0);
        address t1 = _titular(1);
        vm.expectRevert(Liquidador.SillaInexistente.selector);
        liq.nombrar(9, t0, ana);
        vm.expectRevert(Liquidador.OtroTitular.selector);
        liq.nombrar(0, t1, ana);
        vm.expectRevert(Liquidador.OtroTitular.selector);
        liq.nombrar(0, address(0), ana);
        vm.expectRevert(Liquidador.AsientoInvalido.selector);
        liq.nombrar(0, t0, address(0));
        vm.expectRevert(Liquidador.AsientoInvalido.selector);
        liq.nombrar(0, t0, t0);
        vm.expectRevert(Liquidador.AsientoInvalido.selector);
        liq.nombrar(0, t0, t1);
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        liq.nombrar(0, t0, berto);
        liq.nombrar(0, t0, ana);
    }

    /// Nadie se sienta sin haberlo aceptado. El permiso dura 60 DIA y vale para un solo nombramiento.
    function test_nombrar_pide_permiso_a_la_persona() public {
        address octava = _titular(8);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        liq.nombrar(8, octava, ana);
        _acepta(ana);
        vm.warp(AHORA + 60 * DIA + 1);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        liq.nombrar(8, octava, ana);
        vm.warp(AHORA + 60 * DIA);
        vm.prank(address(fondo));
        liq.nombrar(8, octava, ana);
        assertEq(_titular(8), ana);

        // Dar señales estando sentada no guarda un permiso para otro día.
        _acepta(ana);
        _acepta(octava);
        vm.warp(block.timestamp + 7 * DIA);
        vm.prank(address(fondo));
        liq.nombrar(8, ana, octava);
        vm.warp(block.timestamp + 7 * DIA);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        liq.nombrar(8, octava, ana);
    }

    /// Haber dicho que sí una vez no deja la puerta abierta: para volver a nombrarla hay que volver a preguntar.
    function test_cada_nombramiento_gasta_su_permiso() public {
        address octava = _titular(8);
        _acepta(ana);
        vm.prank(address(fondo));
        liq.nombrar(8, octava, ana);
        _acepta(octava);
        vm.warp(AHORA + 7 * DIA);
        vm.prank(address(fondo));
        liq.nombrar(8, ana, octava);
        vm.warp(AHORA + 14 * DIA); // el permiso de ana habría durado hasta el día 60
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        liq.nombrar(8, octava, ana);
        _acepta(ana);
        vm.prank(address(fondo));
        liq.nombrar(8, octava, ana);
    }

    function test_un_nombramiento_cada_7_dia() public {
        _acepta(ana);
        _acepta(berto);
        address t0 = _titular(0);
        address t1 = _titular(1);
        vm.startPrank(address(fondo));
        liq.nombrar(0, t0, ana);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.nombrar(1, t1, berto);
        vm.warp(block.timestamp + 7 * DIA - 1);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.nombrar(1, t1, berto);
        vm.warp(block.timestamp + 1);
        liq.nombrar(1, t1, berto);
    }

    /// La empresa, con ocho sillas y todo el tiempo del mundo, no puede echar a quien ganó la suya.
    function test_nadie_echa_a_quien_gano_la_silla() public {
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        _vivas(0, 9);

        address titere = _persona("titere");
        Liquidador.Accion memory a = _accion(address(liq), abi.encodeCall(liq.nombrar, (0, ana, titere)), "1");
        _programar(a, 0x1fe);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.SillaPorMerito.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        // Tampoco cuando se queda callada o le caduca: solo otra persona con mérito puede ocuparla.
        vm.warp(block.timestamp + 400 * DIA);
        vm.prank(address(fondo));
        vm.expectRevert(Liquidador.SillaPorMerito.selector);
        liq.nombrar(0, ana, titere);
        _noAspira(titere, 0, Liquidador.MeritoInsuficiente.selector);
        assertEq(_titular(0), ana);
    }

    /// Nombrar a un amigo en una silla caducada no frena a quien ya la había pedido, salvo que tenga aún más mérito.
    function test_nombrar_no_frena_a_quien_pidio_una_caducada() public {
        _hastaLaCaducidad(47);
        Liquidador.Accion memory a = _nombrar(0, _titular(0), berto);
        vm.warp(AHORA + 365 * DIA + 1);
        _merito(ana, 26, 1);
        _aspirar(ana, 0);
        vm.warp(AHORA + 372 * DIA);
        _merito(berto, 25, 1e26);
        _ejecutar(a);
        assertEq(_titular(0), berto);
        vm.warp(block.timestamp + 7 * DIA);
        uint256 foto = vm.snapshotState();
        liq.ocupar(0);
        assertEq(_titular(0), ana);
        vm.revertToState(foto);
        _merito(berto, 26, 2);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
    }

    /// En una silla solo callada, en cambio, un titular nuevo y vivo termina con la vacante.
    function test_nombrar_arregla_una_silla_callada() public {
        vm.warp(AHORA + 55 * DIA);
        _vivas(1, 9);
        _acepta(berto);
        Liquidador.Accion memory a = _accion(address(liq), abi.encodeCall(liq.nombrar, (0, _titular(0), berto)), "1");
        _programar(a, 0x1fe);
        vm.warp(AHORA + 60 * DIA + 1);
        _merito(ana, 1, 1);
        _aspirar(ana, 0);
        vm.warp(AHORA + 62 * DIA);
        _ejecutar(a);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        assertEq(_titular(0), berto);
    }

    // ------------------------------------------------------------ la empresa desaparece

    /// De principio a fin, sin atajos: seis personas que cobraron una sola vez se sientan y los pagos vuelven.
    function test_la_empresa_desaparece_y_seis_trabajadores_siguen() public {
        address[] memory t = new address[](6);
        for (uint256 i; i < 6; ++i) {
            t[i] = _trabajador(i);
        }
        _pagarEpoca(0, 6e18, 0, _iguales(t, 6e18));
        uint256 ultima = block.timestamp - 3 * DIA; // las sillas firmaron al publicar

        // La empresa no vuelve a firmar nada. Las que no firmaron el último informe callan antes: da igual.
        vm.warp(ultima + 60 * DIA);
        _noAspira(t[0], 0, Liquidador.SillaOcupada.selector);
        vm.warp(ultima + 60 * DIA + 1);
        for (uint256 i; i < 6; ++i) {
            _aspirar(t[i], i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 6; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), t[i]);
        }
        _comprobarNueve();

        // Ya pueden pagar todas las semanas atrasadas, sin pedir nada a nadie.
        uint32 e = 1;
        while (block.timestamp >= moneda.inicioDeEpoca(uint256(e) + 1) + 30 * DIA) {
            _pagarEpoca(e, 6e18, 0, _iguales(t, 6e18));
            ++e;
        }
        assertGe(e, 10);
        assertEq(caja.semanas(t[0]), e);
        assertLe(block.timestamp, ultima + (67 + 60) * DIA, "todo al dia menos de 60 DIA despues");
        // Y mandar en el Fondo: por ejemplo, nombrar a quien quieran en las tres sillas mudas.
        _acepta(ana);
        _porElFondo(address(liq), abi.encodeCall(liq.nombrar, (8, _titular(8), ana)), "nombrar");
        assertEq(_titular(8), ana);
    }

    /// Con menos de seis cuentas pagadas no hay quien siga: es un límite conocido, no un fallo.
    function test_con_menos_de_seis_personas_no_se_reanuda() public {
        address[] memory t = new address[](5);
        for (uint256 i; i < 5; ++i) {
            t[i] = _trabajador(i);
        }
        _pagarEpoca(0, 5e18, 0, _iguales(t, 5e18));
        vm.warp(block.timestamp + 61 * DIA);
        for (uint256 i; i < 5; ++i) {
            _aspirar(t[i], i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 5; ++i) {
            liq.ocupar(i);
            _noAspira(t[i], 5, Liquidador.YaSentado.selector);
        }
        Liquidador.Informe memory r = _informe(1, 1, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x1f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.publicar(r, f);
    }

    // ------------------------------------------------------------ azar

    /// Quien se queda con la silla es siempre, entre los que la piden, quien más mérito tiene.
    function testFuzz_gana_el_de_mas_merito(uint256 semilla) public {
        vm.warp(AHORA + 60 * DIA + 1);
        address mejor;
        uint256 mejorMerito;
        for (uint256 i; i < 8; ++i) {
            address t = _trabajador(i);
            uint256 azar = uint256(keccak256(abi.encode(semilla, i)));
            _merito(t, uint32(azar % 4), azar >> 224);
            uint256 m = liq.meritoDe(t);
            vm.warp(block.timestamp + (azar >> 32) % (DIA / 2));
            if (caja.semanas(t) == 0 || m <= mejorMerito) {
                _noAspira(t, 3, Liquidador.MeritoInsuficiente.selector);
            } else {
                _aspirar(t, 3);
                (mejor, mejorMerito) = (t, m);
            }
        }
        vm.assume(mejor != address(0));
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(3);
        assertEq(_titular(3), mejor);
    }
}
