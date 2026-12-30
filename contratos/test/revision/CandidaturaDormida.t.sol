// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Base} from "../Base.sol";

/// @dev Hace en una sola transacción lo que el ladrón necesita: cobrar lo que se guardó, sentarse y publicar.
contract Golpe {
    function dar(
        Caja caja,
        Liquidador liq,
        Caja.Cobro[] calldata pendientes,
        uint256 silla,
        Liquidador.Informe calldata r,
        bytes[] calldata f
    ) external {
        caja.cobrar(pendientes);
        liq.ocupar(silla);
        if (f.length != 0) liq.publicar(r, f);
    }
}

/// @dev Lo mismo con cuatro sillas a la vez.
contract GolpeDeCuatro {
    function dar(Liquidador liq, Caja.Cobro[] calldata pendientes, Liquidador.Informe calldata r, bytes[] calldata f)
        external
    {
        liq.CAJA().cobrar(pendientes);
        for (uint256 i; i < 4; ++i) {
            liq.ocupar(i);
        }
        liq.publicar(r, f);
    }
}

/// @dev Una petición de silla que deja de valer porque el dueño cobra más se queda guardada. Antes podía despertar meses
/// después, sin aviso: bastaba con que quien la hizo cobrara lo que se había guardado. Ahora hay dos defensas, y cada una
/// tapa lo que la otra no: se borra en cuanto el dueño da señales, y caduca a los 14 DIA aunque no las dé.
contract CandidaturaDormidaTest is Base {
    address ladron;
    address dueno;
    Caja.Cobro[][] todos;

    function setUp() public {
        _desplegar(86400, 0);
        ladron = _persona("ladron");
        dueno = _titular(0);
    }

    function _soloUna(Caja.Cobro memory x) private pure returns (Caja.Cobro[] memory c) {
        c = new Caja.Cobro[](1);
        c[0] = x;
    }

    /// Los dos trabajan todas las semanas y ganan lo mismo. El dueño cobra una vez al mes; el ladrón se guarda las cinco
    /// últimas.
    function _unAnoDeTrabajo() private returns (uint32 e) {
        address[] memory dos = new address[](2);
        (dos[0], dos[1]) = (dueno, ladron);
        Caja.Cobro[][] memory c = new Caja.Cobro[][](60);
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            bytes32 raiz;
            (c[e], raiz) = _cobros(e, _iguales(dos, 1e18));
            _madurar(e);
            _publicar(_informe(e, 1e18, 0, raiz), TODAS);
            _finalizar();
        }
        // Dueño: cobradas todas menos las 7 últimas. Ladrón: todas menos las 6 últimas. Le lleva una de ventaja.
        for (uint32 k; k < e; ++k) {
            todos.push();
            todos[k].push(c[k][0]);
            todos[k].push(c[k][1]);
            if (k < e - 7) caja.cobrar(_soloUna(c[k][0]));
            if (k < e - 6) caja.cobrar(_soloUna(c[k][1]));
        }
        assertGt(liq.meritoDe(ladron), liq.meritoDe(dueno));
    }

    function _nadieLaPide() private view {
        (address quien, uint40 desde) = liq.aspirante(0);
        assertEq(quien, address(0), "la red dice que nadie pide la silla");
        assertEq(desde, 0);
    }

    /// Pide la silla, el dueño reacciona y cobra dos semanas, y la candidatura deja de valer.
    function _pedirYQuedarDormida(uint32 e) private {
        vm.prank(ladron);
        liq.aspirar(0);
        vm.warp(block.timestamp + 2 * DIA);
        caja.cobrar(_soloUna(todos[e - 7][0]));
        caja.cobrar(_soloUna(todos[e - 6][0]));
        assertGt(liq.meritoDe(dueno), liq.meritoDe(ladron));
        _nadieLaPide();
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
    }

    function _guardadas(uint32 e, uint32 cuantas) private view returns (Caja.Cobro[] memory c) {
        c = new Caja.Cobro[](cuantas);
        for (uint32 k; k < cuantas; ++k) {
            c[k] = todos[e - 6 + k][1];
        }
    }

    /// Intenta el golpe sin publicar nada: cobrar lo guardado y sentarse en la misma transacción.
    function _noDespierta(uint32 e) private {
        Liquidador.Informe memory nada;
        Caja.Cobro[] memory guardadas = _guardadas(e, 2);
        Golpe g = new Golpe();
        vm.expectRevert(Liquidador.SinAspirante.selector);
        g.dar(caja, liq, guardadas, 0, nada, new bytes[](0));
        // Aunque vuelva a ir por delante, tiene que pedirla otra vez y esperar sus 7 DIA.
        caja.cobrar(guardadas);
        assertGt(liq.meritoDe(ladron), liq.meritoDe(_titular(0)));
        _nadieLaPide();
        vm.prank(ladron);
        liq.aspirar(0);
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(0);
    }

    /// El dueño da señales con normalidad. Meses después no se sienta nadie sin aviso, y con el aviso la conserva.
    function test_no_despierta_meses_despues() public {
        uint32 e = _unAnoDeTrabajo();
        _pedirYQuedarDormida(e);
        for (uint256 k; k < 6; ++k) {
            vm.warp(block.timestamp + 20 * DIA);
            _vivas(0, 9);
            _nadieLaPide();
        }
        _noDespierta(e);
        for (uint32 k = e - 5; k < e; ++k) {
            caja.cobrar(_soloUna(todos[k][0])); // tenía cinco semanas sin cobrar: las cobra y va por delante
        }
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        assertEq(_titular(0), dueno);
    }

    /// Basta una señal del dueño, y vale igual una llamada a `presente` que una firma entregada por cualquiera.
    function test_una_senal_del_dueno_la_borra() public {
        uint32 e = _unAnoDeTrabajo();
        _pedirYQuedarDormida(e);
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 2; ++k) {
            if (k == 0) _presente(0);
            else _programar(_accion(address(moneda), abi.encodeCall(moneda.burn, (0)), "nada"), SEIS);
            vm.warp(block.timestamp + 5 * DIA); // ya van 7 DIA desde que la pidió
            _noDespierta(e);
            vm.revertToState(foto);
        }
    }

    /// Y si nadie entrega ninguna señal del dueño (quien publica las cuentas puede dejar fuera su firma), a los 14 DIA
    /// caduca igual. Sin este plazo despertaría en cualquier momento de los 45 DIA que tarda el programa en dar señales.
    function test_sin_senales_del_dueno_caduca_a_los_14_dia() public {
        uint32 e = _unAnoDeTrabajo();
        _pedirYQuedarDormida(e);
        uint256 pedida = block.timestamp - 2 * DIA;
        uint256[3] memory dias = [uint256(0), 26, 45];
        uint256 foto = vm.snapshotState();
        for (uint256 k; k < 3; ++k) {
            vm.warp(pedida + 14 * DIA + 1 + dias[k] * DIA);
            _vivas(1, 9);
            _noDespierta(e);
            vm.revertToState(foto);
        }
        // LÍMITE. Dentro de los 14 DIA y sin señales del dueño, sí: por eso hay que cobrarlo todo y dar señales en cuanto
        // alguien pide tu silla.
        vm.warp(pedida + 14 * DIA);
        caja.cobrar(_guardadas(e, 2));
        liq.ocupar(0);
        assertEq(_titular(0), ladron);
    }

    /// Tampoco la despierta un nombramiento, que quita de la silla a quien iba por delante.
    function test_un_nombramiento_no_la_despierta() public {
        uint32 e = _unAnoDeTrabajo();
        _pedirYQuedarDormida(e);
        _presente(0);
        address nueva = _persona("nueva");
        _acepta(nueva);
        _porElFondo(address(liq), abi.encodeCall(liq.nombrar, (0, dueno, nueva)), "nombrar");
        assertEq(_titular(0), nueva);
        assertGt(liq.meritoDe(ladron), liq.meritoDe(nueva));
        _nadieLaPide();
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
    }

    /// Con seis llaves robadas, tres honradas vetan siempre. El ladrón usaba una dormida para dejarlas en dos y publicar unas
    /// cuentas falsas en la misma transacción. Con una sola señal del dueño, ya no puede, ni dentro de los 14 DIA.
    function test_seis_llaves_y_una_dormida_no_dejan_sin_veto_a_las_honradas() public {
        uint32 e = _unAnoDeTrabajo();
        _pedirYQuedarDormida(e);
        // Honradas: 0, 1 y 2. Robadas: de la 3 a la 8.
        _presente(0);
        vm.warp(block.timestamp + 10 * DIA);
        uint256 u = moneda.presupuesto(e);
        (, bytes32 raiz) = _cobros(e, _uno(ladron, 17 * u, 0));
        Liquidador.Informe memory falso = _informe(e, u, 0, raiz);
        bytes[] memory f = _firmas(liq.resumenInforme(falso), 0x1f8);
        Caja.Cobro[] memory guardadas = _guardadas(e, 2);
        Golpe g = new Golpe();
        vm.expectRevert(Liquidador.SinAspirante.selector);
        g.dar(caja, liq, guardadas, 0, falso, f);
        _publicar(falso, 0x1f8);
        _vetar(0x7);
    }

    /// Una petición que sí vale no la borra ninguna señal del dueño: solo la salva tener más mérito.
    function test_dar_senales_no_borra_una_peticion_que_vale() public {
        _unAnoDeTrabajo();
        vm.prank(ladron);
        liq.aspirar(0);
        uint256 desde = block.timestamp;
        for (uint256 k; k < 7; ++k) {
            vm.warp(block.timestamp + DIA);
            _vivas(0, 9);
        }
        (address quien, uint40 pedida) = liq.aspirante(0);
        assertEq(quien, ladron);
        assertEq(pedida, desde);
        liq.ocupar(0);
        assertEq(_titular(0), ladron);
    }

    /// Pedir otra silla borra la petición dormida que se tuviera, también dentro de los 14 DIA y sin señales del dueño: nadie
    /// espera dos sillas a la vez.
    function test_pedir_otra_silla_borra_la_dormida_dentro_de_los_14_dia() public {
        address ana = _persona("ana");
        address dueno = _titular(0);
        Caja.Cobro[][] memory c = new Caja.Cobro[][](60);
        uint32 e;
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            Pago[] memory p = new Pago[](2);
            p[0] = Pago(dueno, 10e18, 0);
            p[1] = Pago(ana, 10e18, 0);
            bytes32 raiz;
            (c[e], raiz) = _cobros(e, p);
            _madurar(e);
            _publicar(_informe(e, 1e21, 0, raiz), TODAS);
            _finalizar();
        }
        // Al dueño le faltan dos semanas por cobrar y a ana, una.
        Caja.Cobro[] memory una = new Caja.Cobro[](1);
        for (uint32 k; k < e - 1; ++k) {
            una[0] = c[k][1];
            caja.cobrar(una);
            una[0] = c[k][0];
            if (k < e - 2) caja.cobrar(una);
        }
        vm.prank(ana);
        liq.aspirar(0);
        una[0] = c[e - 2][0];
        caja.cobrar(una); // empatan: la petición se duerme, y el dueño no da señales
        (address quien,) = liq.aspirante(0);
        assertEq(quien, address(0));
        vm.warp(block.timestamp + DIA);
        vm.prank(ana);
        liq.aspirar(1);
        una[0] = c[e - 1][1];
        caja.cobrar(una); // y ahora ana vuelve a ir por delante
        assertGt(liq.meritoDe(ana), liq.meritoDe(dueno));
        (quien,) = liq.aspirante(0);
        assertEq(quien, address(0), "una sola peticion por cuenta");
        vm.warp(block.timestamp + 6 * DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        vm.warp(block.timestamp + DIA);
        liq.ocupar(1);
        assertEq(_titular(1), ana);
    }
}

/// @dev Antes las candidaturas dormidas se podían juntar: con tres llaves robadas que nadie sabía que lo estaban y cuatro
/// dormidas, una sola transacción pasaba de «nadie pide ninguna silla» a siete sillas y unas cuentas falsas sin veto.
contract DormidasEnMasaTest is Base {
    address ladron;
    address[] cuentas; // 0 a 3, titulares de esas sillas, que también trabajan; 4 a 7, del ladrón

    function setUp() public {
        _desplegar(86400, 0, 365);
        ladron = _persona("ladron");
        for (uint256 i; i < 4; ++i) {
            cuentas.push(_titular(i));
        }
        for (uint256 i; i < 4; ++i) {
            cuentas.push(_persona(string.concat("suya", vm.toString(i))));
        }
    }

    function _semana(uint32 e) private returns (Caja.Cobro[] memory c) {
        bytes32 raiz;
        (c, raiz) = _cobros(e, _iguales(cuentas, 1e18));
        _madurar(e);
        _publicar(_informe(e, 1e18, 0, raiz), TODAS);
        _finalizar();
    }

    /// Las cuatro hojas de una mitad: `m` = 0, los titulares; `m` = 1, las cuentas del ladrón.
    function _mitad(Caja.Cobro[] memory c, uint256 m) private pure returns (Caja.Cobro[] memory l) {
        l = new Caja.Cobro[](4);
        for (uint256 i; i < 4; ++i) {
            l[i] = c[4 * m + i];
        }
    }

    function _nadiePideNada() private view {
        for (uint256 i; i < 9; ++i) {
            (address quien,) = liq.aspirante(i);
            assertEq(quien, address(0));
        }
    }

    function test_tres_llaves_y_cuatro_dormidas_no_mandan() public {
        Caja.Cobro[][] memory c = new Caja.Cobro[][](60);
        uint32 e;
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            c[e] = _semana(e);
        }
        for (uint32 k; k < e - 6; ++k) {
            if (k < e - 7) caja.cobrar(_mitad(c[k], 0));
            caja.cobrar(_mitad(c[k], 1));
        }
        for (uint256 i; i < 4; ++i) {
            vm.prank(cuentas[4 + i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 2 * DIA);
        caja.cobrar(_mitad(c[e - 7], 0)); // los titulares reaccionan y vuelven a ir por delante
        caja.cobrar(_mitad(c[e - 6], 0));
        _nadiePideNada();

        // Pasan cien días tranquilos. Los nueve titulares dan señales.
        for (uint256 k; k < 4; ++k) {
            vm.warp(block.timestamp + 25 * DIA);
            _vivas(0, 9);
            _nadiePideNada();
        }

        Caja.Cobro[] memory pendientes = new Caja.Cobro[](8);
        for (uint256 i; i < 4; ++i) {
            pendientes[i] = c[e - 6][4 + i];
            pendientes[4 + i] = c[e - 5][4 + i];
        }
        uint256 u = moneda.presupuesto(e);
        (, bytes32 raiz) = _cobros(e, _uno(ladron, 17 * u, 0));
        Liquidador.Informe memory falso = _informe(e, u, 0, raiz);
        bytes[] memory f = _firmas(liq.resumenInforme(falso), 0x1c0); // las tres robadas: 6, 7 y 8
        for (uint256 i; i < 4; ++i) {
            f[i] = _firma(cuentas[4 + i], liq.resumenInforme(falso)); // y las cuatro que querría tener
        }
        GolpeDeCuatro g = new GolpeDeCuatro();
        vm.expectRevert(Liquidador.SinAspirante.selector);
        g.dar(liq, pendientes, falso, f);
        for (uint256 i; i < 4; ++i) {
            assertEq(_titular(i), cuentas[i]);
        }
    }
}
