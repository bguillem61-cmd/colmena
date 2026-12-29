// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IERC1271} from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import {TimelockController} from "@openzeppelin/contracts/governance/TimelockController.sol";
import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {Caja} from "../src/Caja.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Base} from "./Base.sol";
import {CarteraDeContrato} from "./Moneda.t.sol";

/// @dev Silla de contrato que intenta cambiar algo mientras le preguntan por su firma.
contract SillaTramposa is IERC1271 {
    Liquidador public liq;

    function apuntar(Liquidador l) external {
        liq = l;
    }

    function isValidSignature(bytes32, bytes memory) external view returns (bytes4) {
        // Compila como lectura, pero la llamada de dentro escribe: la red la corta.
        (bool bien,) = address(liq).staticcall(abi.encodeCall(liq.presente, ()));
        require(bien);
        return IERC1271.isValidSignature.selector;
    }
}

contract NacimientoTest is Base {
    address[9] sillas;

    function setUp() public {
        vm.chainId(42161);
        vm.warp(AHORA);
        sillas = _nueve();
    }

    function _nuevo(address e, address[9] memory a, uint256 genesis, uint256 dia, uint256 fin)
        private
        returns (Liquidador)
    {
        return new Liquidador("X", "X", e, a, genesis, dia, fin, 0);
    }

    function test_nace_como_dice_la_especificacion() public {
        uint256 genesis = AHORA + 5 days;
        vm.prank(cualquiera);
        _usar(_nuevo(empresa, sillas, genesis, 86400, 0));
        for (uint256 i; i < 9; ++i) {
            (address quien, uint40 hasta, uint40 vivo, bool merito) = liq.asiento(i);
            assertEq(quien, sillas[i]);
            uint256 plazo = i < 4 ? 365 : i < 7 ? 548 : 731;
            assertEq(hasta, genesis + plazo * 1 days);
            assertEq(vivo, AHORA);
            assertFalse(merito);
            (address a, uint40 desde) = liq.aspirante(i);
            assertEq(a, address(0));
            assertEq(desde, 0);
        }
        vm.expectRevert(Liquidador.SillaInexistente.selector);
        liq.asiento(9);
        vm.expectRevert(Liquidador.SillaInexistente.selector);
        liq.aspirante(9);
        assertEq(liq.EMPRESA(), empresa);
        assertEq(caja.LIQUIDADOR(), address(liq));
        (Liquidador.Informe memory r, bytes32 id, uint40 finVentana) = liq.pendiente();
        assertEq(abi.encode(r), new bytes(6 * 32));
        assertEq(id, 0);
        assertEq(finVentana, 0);
        (bool hay, uint32 e) = liq.ultimaFinalizada();
        assertFalse(hay);
        assertEq(e, 0);
    }

    function test_rechaza_datos_malos() public {
        vm.expectRevert(Liquidador.EmpresaInvalida.selector);
        _nuevo(address(0), sillas, AHORA, 1, 0);
        vm.expectRevert(Liquidador.DiaInvalido.selector);
        _nuevo(empresa, sillas, AHORA, 0, 0);
        address[9] memory a = sillas;
        a[8] = address(0);
        vm.expectRevert(Liquidador.AsientoInvalido.selector);
        _nuevo(empresa, a, AHORA, 1, 0);
        for (uint256 i; i < 9; ++i) {
            for (uint256 j; j < i; ++j) {
                a = sillas;
                a[i] = a[j];
                vm.expectRevert(Liquidador.AsientoInvalido.selector);
                _nuevo(empresa, a, AHORA, 1, 0);
            }
        }
    }

    function test_comienzo_ni_atras_ni_a_mas_de_60_dia() public {
        vm.expectRevert(Liquidador.GenesisInvalido.selector);
        _nuevo(empresa, sillas, AHORA - 1, 1 days, 0);
        vm.expectRevert(Liquidador.GenesisInvalido.selector);
        _nuevo(empresa, sillas, 0, 1 days, 0);
        vm.expectRevert(Liquidador.GenesisInvalido.selector);
        _nuevo(empresa, sillas, AHORA + 60 days + 1, 1 days, 0);
        _nuevo(empresa, sillas, AHORA, 1 days, 0);
        _nuevo(empresa, sillas, AHORA + 60 days, 1 days, 0);
    }

    function test_fecha_final_despues_del_comienzo() public {
        vm.expectRevert(Liquidador.FinInvalido.selector);
        _nuevo(empresa, sillas, AHORA + 10, 1, AHORA + 10);
        vm.expectRevert(Liquidador.FinInvalido.selector);
        _nuevo(empresa, sillas, AHORA + 10, 1, 1);
        assertEq(_nuevo(empresa, sillas, AHORA + 10, 1, AHORA + 11).MONEDA().FIN(), AHORA + 11);
    }

    /// Un DIA absurdo (por ejemplo, en milisegundos y mucho más) no cabe en los relojes y se rechaza.
    function test_un_dia_que_no_cabe_se_rechaza() public {
        vm.expectRevert();
        _nuevo(empresa, sillas, AHORA, uint256(type(uint40).max), 0);
        vm.expectRevert();
        _nuevo(empresa, sillas, AHORA, type(uint256).max, 0);
    }

    function testFuzz_cualquier_dia_razonable_sirve(uint256 dia) public {
        dia = bound(dia, 1, 86400);
        _desplegar(dia, 0);
        address ana = _persona("ana");
        uint256 u = moneda.presupuesto(0);
        _pagarEpoca(0, u, 0, _uno(ana, 17 * u, 0));
        assertEq(block.timestamp, GENESIS + 40 * dia, "7 de trabajo, 30 de espera y 3 de ventana");
        assertEq(moneda.balanceOf(ana), 17 * u);
        vm.warp(block.timestamp + 365 * dia);
        boveda.liberar();
        assertEq(moneda.balanceOf(empresa), 2 * u);
    }

    /// Nombres largos, que no caben en 31 letras, también firman bien.
    function test_nombre_largo() public {
        string memory nombre = "ENSAYO SIN VALOR CON UN NOMBRE MUY LARGO QUE NO CABE";
        _usar(new Liquidador(nombre, "E", empresa, sillas, AHORA, 1, 0, 0));
        assertEq(moneda.name(), nombre);
        address ana = _persona("ana");
        _ganar(ana, 1);
        uint256 b = block.timestamp + 9;
        moneda.transferWithAuthorization(ana, cualquiera, 1, 0, b, 0, _autorizacion(ana, cualquiera, 1, 0, b, 0));
        assertEq(moneda.balanceOf(cualquiera), 1);
    }
}

contract InformesTest is Base {
    address ana;
    bytes32 raiz;
    Caja.Cobro[] cobros;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
        _madurar(0);
    }

    function _r(uint32 e) private pure returns (Liquidador.Informe memory) {
        return _informe(e, 1e18, 0, keccak256(abi.encode("raiz", e)));
    }

    // ------------------------------------------------------------ publicar

    function test_seis_firmas_bastan_y_lo_envia_cualquiera() public {
        Liquidador.Informe memory r = _r(0);
        bytes32 id = liq.resumenInforme(r);
        bytes[] memory f = _firmas(id, 0x1b9); // sillas 0, 3, 4, 5, 7 y 8
        vm.expectEmit(address(liq));
        emit Liquidador.Publicado(id, 0, r, uint40(block.timestamp + 3 * DIA));
        vm.prank(cualquiera);
        liq.publicar(r, f);
        (Liquidador.Informe memory p, bytes32 idP, uint40 fin) = liq.pendiente();
        assertEq(abi.encode(p), abi.encode(r));
        assertEq(idP, id);
        assertEq(fin, block.timestamp + 3 * DIA);
        assertEq(moneda.totalSupply(), 0, "publicar no crea nada");
    }

    function test_menos_de_seis_no() public {
        Liquidador.Informe memory r = _r(0);
        bytes32 d = liq.resumenInforme(r);
        for (uint256 n; n < 6; ++n) {
            bytes[] memory f = _firmas(d, (1 << n) - 1);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, n, 6));
            liq.publicar(r, f);
        }
    }

    function testFuzz_cuenta_las_firmas(uint256 mascara) public {
        mascara &= TODAS;
        uint256 n;
        for (uint256 i; i < 9; ++i) {
            n += mascara >> i & 1;
        }
        Liquidador.Informe memory r = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(r), mascara);
        vm.warp(block.timestamp + 5);
        if (n < 6) vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, n, 6));
        liq.publicar(r, f);
        for (uint256 i; i < 9; ++i) {
            (,, uint40 vivo,) = liq.asiento(i);
            bool firmo = n >= 6 && mascara >> i & 1 == 1;
            assertEq(vivo, firmo ? block.timestamp : AHORA, "solo renueva quien firma algo que sale adelante");
        }
    }

    function test_deben_ser_nueve_huecos() public {
        Liquidador.Informe memory r = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        bytes[] memory ocho = new bytes[](8);
        bytes[] memory diez = new bytes[](10);
        for (uint256 i; i < 9; ++i) {
            if (i < 8) ocho[i] = f[i];
            diez[i] = f[i];
        }
        vm.expectRevert(Liquidador.SonNueveFirmas.selector);
        liq.publicar(r, ocho);
        vm.expectRevert(Liquidador.SonNueveFirmas.selector);
        liq.publicar(r, diez);
        vm.expectRevert(Liquidador.SonNueveFirmas.selector);
        liq.publicar(r, new bytes[](0));
    }

    /// Una sola firma mala lo anula todo, aunque sobren buenas.
    function test_una_firma_mala_lo_anula_todo() public {
        Liquidador.Informe memory r = _r(0);
        bytes32 d = liq.resumenInforme(r);
        for (uint256 i; i < 9; ++i) {
            bytes[] memory f = _firmas(d, TODAS);
            f[i] = _firma(_persona("ladron"), d);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, i));
            liq.publicar(r, f);
            f[i] = hex"00";
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, i));
            liq.publicar(r, f);
        }
    }

    /// Una llave robada no vale por seis: cada hueco es de una silla.
    function test_la_misma_firma_no_cuenta_dos_veces() public {
        Liquidador.Informe memory r = _r(0);
        bytes memory una = _firma(_titular(0), liq.resumenInforme(r));
        bytes[] memory f = new bytes[](9);
        for (uint256 i; i < 6; ++i) {
            f[i] = una;
        }
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 1));
        liq.publicar(r, f);
    }

    function test_cambiar_cualquier_dato_invalida_las_firmas() public {
        Liquidador.Informe memory r = _r(0);
        r.u = 1000;
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        bytes memory mala = abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0);
        r.u = 1001;
        vm.expectRevert(mala);
        liq.publicar(r, f);
        r.u = 1000;
        r.raiz = "otra";
        vm.expectRevert(mala);
        liq.publicar(r, f);
        r = _r(0);
        r.u = 1000;
        r.datos = "otros";
        vm.expectRevert(mala);
        liq.publicar(r, f);
        r = _r(0);
        r.u = 1000;
        _madurar(1);
        r.epoca = 1;
        vm.expectRevert(mala);
        liq.publicar(r, f);
        r.epoca = 0;
        vm.chainId(1); // la misma red en otra cadena
        vm.expectRevert(mala);
        liq.publicar(r, f);
        vm.chainId(42161);
        liq.publicar(r, f);
    }

    function test_las_firmas_no_valen_en_otra_red_igual() public {
        Liquidador.Informe memory r = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        Liquidador otra = new Liquidador("MONEDA DE PRUEBA", "PRUEBA", empresa, _nueve(), block.timestamp, DIA, 0, 0);
        vm.warp(block.timestamp + 37 * DIA);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        otra.publicar(r, f);
    }

    function test_espera_de_30_dia_justa() public {
        uint256 t = moneda.inicioDeEpoca(2) + 30 * DIA;
        Liquidador.Informe memory r = _r(1);
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        vm.warp(t - 1);
        vm.expectRevert(Liquidador.EpocaSinMadurar.selector);
        liq.publicar(r, f);
        vm.warp(t);
        liq.publicar(r, f);
    }

    function test_epoca_ya_pagada_o_saltada_no() public {
        _madurar(3);
        _publicar(_r(2), SEIS);
        _finalizar();
        for (uint32 e; e <= 2; ++e) {
            Liquidador.Informe memory r = _r(e);
            bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
            vm.expectRevert(Liquidador.EpocaInvalida.selector);
            liq.publicar(r, f);
        }
        _publicar(_r(3), SEIS);
        (bool hay, uint32 ultima) = liq.ultimaFinalizada();
        assertTrue(hay);
        assertEq(ultima, 2);
    }

    function test_datos_que_harian_fallar_el_pago_se_rechazan_al_publicar() public {
        Liquidador.Informe memory r = _r(0);
        r.raiz = 0;
        _rechaza(r, Liquidador.RaizVacia.selector);
        r = _r(0);
        r.u = 0;
        _rechaza(r, Liquidador.CantidadInvalida.selector);
        r.u = moneda.presupuesto(0) + 1;
        _rechaza(r, Liquidador.CantidadInvalida.selector);
        r = _r(0);
        r.uso = 1;
        _rechaza(r, Liquidador.UsoExcesivo.selector);
        r = _r(0);
        r.firme = true;
        _rechaza(r, Liquidador.SinVetoPrevio.selector);
        r = _r(0);
        r.u = moneda.presupuesto(0);
        _publicar(r, SEIS);
        _finalizar();
        assertEq(moneda.acunado(), 20 * r.u);
    }

    function _rechaza(Liquidador.Informe memory r, bytes4 motivo) private {
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        vm.expectRevert(motivo);
        liq.publicar(r, f);
    }

    function test_uso_hasta_lo_disponible_y_ni_uno_mas() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v);
        // Deja además un bote sin cobrar: no cuenta como disponible.
        _madurar(1);
        _publicar(_r(1), SEIS);
        _finalizar();
        assertEq(caja.disponible(), v);
        _madurar(2);
        Liquidador.Informe memory r = _r(2);
        r.uso = v + 1;
        _rechaza(r, Liquidador.UsoExcesivo.selector);
        r.uso = v;
        _publicar(r, SEIS);
        _finalizar();
        assertEq(caja.disponible(), 0);
        assertEq(caja.comprometido(), 17e18 + 17e18 + v - v * 30 / 100);
    }

    // ------------------------------------------------------------ uno a la vez

    function test_uno_a_la_vez() public {
        _madurar(1);
        _publicar(_r(0), SEIS);
        Liquidador.Informe memory r = _r(1);
        _rechaza(r, Liquidador.HayPendiente.selector);
        _finalizar();
        _publicar(r, SEIS);
    }

    /// Un informe que nadie finaliza en 30 DIA tras su ventana se puede cambiar por otro.
    function test_un_pendiente_olvidado_se_puede_reemplazar() public {
        _publicar(_r(0), SEIS);
        (,, uint40 fin) = liq.pendiente();
        Liquidador.Informe memory otro = _informe(0, 5e17, 0, "corregido");
        bytes[] memory f = _firmas(liq.resumenInforme(otro), SEIS);
        vm.warp(fin + 30 * DIA);
        vm.expectRevert(Liquidador.HayPendiente.selector);
        liq.publicar(otro, f);
        vm.warp(fin + 30 * DIA + 1);
        uint256 foto = vm.snapshotState();
        liq.finalizar(); // mientras nadie lo cambie, todavía se puede finalizar
        assertEq(moneda.acunado(), 20e18);
        vm.revertToState(foto);

        liq.publicar(otro, f);
        (Liquidador.Informe memory p,, uint40 nuevoFin) = liq.pendiente();
        assertEq(p.raiz, "corregido");
        assertEq(nuevoFin, block.timestamp + 3 * DIA);
        vm.expectRevert(Liquidador.VentanaAbierta.selector);
        liq.finalizar(); // el nuevo tiene su propia ventana entera
        _vetar(TRES); // y se puede vetar
        assertEq(liq.vetos(0), 1);
    }

    // ------------------------------------------------------------ vetar

    function test_veto_con_tres() public {
        _publicar(_r(0), SEIS);
        (, bytes32 id,) = liq.pendiente();
        bytes32 d = liq.resumenVeto();
        assertEq(d, _resumenVetoDe(id));
        bytes[] memory f = _firmas(d, 0x3);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetar(f);
        f = _firmas(d, 0x111);
        vm.expectEmit(address(liq));
        emit Liquidador.Vetado(id, 0);
        vm.prank(cualquiera);
        liq.vetar(f);
        assertEq(liq.vetos(0), 1);
        (,, uint40 fin) = liq.pendiente();
        assertEq(fin, 0);
        vm.warp(block.timestamp + 4 * DIA);
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.finalizar();
        assertEq(moneda.totalSupply(), 0);
    }

    /// La causa más probable de unas cuentas falsas es el mismo fallo en nueve copias del mismo programa.
    function test_un_primer_intento_con_nueve_firmas_se_puede_vetar() public {
        _publicar(_r(0), TODAS);
        _vetar(TRES);
        assertEq(liq.vetos(0), 1);
    }

    function test_se_puede_vetar_tras_la_ventana_si_nadie_ha_finalizado() public {
        _publicar(_r(0), SEIS);
        vm.warp(block.timestamp + 10 * DIA);
        _vetar(TRES);
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.finalizar();
    }

    function test_tras_un_veto_las_mismas_firmas_no_valen() public {
        Liquidador.Informe memory r = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(r), TODAS);
        liq.publicar(r, f);
        bytes[] memory v = _firmas(liq.resumenVeto(), TRES);
        liq.vetar(v);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, f);
        // Con firmas nuevas sí. Y el veto viejo tampoco sirve contra el informe nuevo.
        _publicar(r, SEIS);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.vetar(v);
        _finalizar();
        assertEq(moneda.acunado(), 20e18);
    }

    function test_el_veto_de_una_epoca_no_toca_a_otra() public {
        _madurar(1);
        Liquidador.Informe memory uno = _r(1);
        bytes[] memory f = _firmas(liq.resumenInforme(uno), SEIS);
        _publicar(_r(0), SEIS);
        _vetar(TRES);
        assertEq(liq.vetos(0), 1);
        assertEq(liq.vetos(1), 0);
        liq.publicar(uno, f);
    }

    function test_nada_que_vetar_ni_finalizar() public {
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.resumenVeto();
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.finalizar();
        bytes[] memory f = _firmas(_resumenVetoDe(0), TODAS);
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.vetar(f);
        _publicar(_r(0), SEIS);
        f = _firmas(liq.resumenVeto(), TODAS);
        _finalizar();
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.vetar(f);
    }

    // ------------------------------------------------------------ confirmar tras un veto

    function test_firme_necesita_ocho_y_ya_no_se_veta() public {
        _publicar(_r(0), SEIS);
        _vetar(TRES);
        Liquidador.Informe memory r = _r(0);
        r.firme = true;
        bytes32 d = liq.resumenInforme(r);
        bytes[] memory f = _firmas(d, SEIS);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 6, 8));
        liq.publicar(r, f);
        f = _firmas(d, 0x7f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 7, 8));
        liq.publicar(r, f);
        _publicar(r, OCHO);
        f = _firmas(liq.resumenVeto(), TODAS);
        vm.expectRevert(Liquidador.NoSePuedeVetar.selector);
        liq.vetar(f);
        _finalizar();
        assertEq(moneda.acunado(), 20e18);
    }

    /// Un ladrón con tres llaves ve las firmas del segundo intento e intenta publicarlo antes como vetable.
    function test_las_firmas_de_firme_no_sirven_para_uno_normal() public {
        _publicar(_r(0), SEIS);
        _vetar(TRES);
        Liquidador.Informe memory r = _r(0);
        r.firme = true;
        bytes[] memory f = _firmas(liq.resumenInforme(r), OCHO);
        r.firme = false;
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, f);
        bytes[] memory g = _firmas(liq.resumenInforme(r), OCHO);
        r.firme = true;
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, g);
        liq.publicar(r, f);
    }

    function test_firme_solo_en_la_epoca_vetada() public {
        _madurar(1);
        _publicar(_r(0), SEIS);
        _vetar(TRES);
        Liquidador.Informe memory r = _r(1);
        r.firme = true;
        _rechaza(r, Liquidador.SinVetoPrevio.selector);
    }

    /// Tres sillas hostiles vetan una y otra vez; las otras seis no pueden confirmar, pero nada queda roto.
    function test_vetos_repetidos() public {
        for (uint32 k; k < 5; ++k) {
            _publicar(_r(0), 0x1f8);
            _vetar(TRES);
            assertEq(liq.vetos(0), k + 1);
        }
        Liquidador.Informe memory r = _r(0);
        r.firme = true;
        _publicar(r, OCHO);
        _finalizar();
        assertEq(moneda.acunado(), 20e18);
    }

    // ------------------------------------------------------------ finalizar

    function test_ventana_de_3_dia_justa() public {
        _publicar(_r(0), SEIS);
        uint256 t = block.timestamp;
        vm.warp(t + 3 * DIA - 1);
        vm.expectRevert(Liquidador.VentanaAbierta.selector);
        liq.finalizar();
        vm.warp(t + 3 * DIA);
        (, bytes32 id,) = liq.pendiente();
        vm.expectEmit(address(liq));
        emit Liquidador.Finalizado(id, 0);
        vm.prank(cualquiera);
        liq.finalizar();
        assertEq(moneda.balanceOf(address(caja)), 17e18);
        assertEq(moneda.balanceOf(address(boveda)), 2e18);
        assertEq(moneda.balanceOf(address(fondo)), 1e18);
        assertEq(moneda.proximaEpoca(), 1);
        (bytes32 raizEpoca, uint256 resto) = caja.epocas(0);
        assertEq(raizEpoca, _r(0).raiz);
        assertEq(resto, 17e18);
        vm.expectRevert(Liquidador.NadaPendiente.selector);
        liq.finalizar();
    }

    /// Lo que se recarga durante la ventana no cambia el bote ya firmado, y nada de lo que haga la gente lo atasca.
    function test_nada_de_fuera_atasca_un_pago_publicado() public {
        uint256 v = _ganar(ana, 1e18);
        vm.prank(ana);
        moneda.transfer(address(caja), v / 2);
        (Caja.Cobro[] memory c, bytes32 r1) = _cobros(1, _uno(ana, 17e18, 0));
        _madurar(1);
        _publicar(_informe(1, 1e18, 0, r1), SEIS);
        _finalizar();
        _madurar(2);
        Liquidador.Informe memory r = _r(2);
        r.u = moneda.presupuesto(2);
        r.uso = caja.disponible();
        _publicar(r, SEIS);
        // Durante la ventana: cobros, recargas, destrucciones, anotaciones y firmas.
        caja.cobrar(c);
        vm.startPrank(ana);
        moneda.transfer(address(caja), 3);
        moneda.burn(5);
        moneda.transfer(address(boveda), 7);
        moneda.transfer(address(fondo), 7);
        vm.stopPrank();
        boveda.anotar();
        _finalizar();
        assertEq(caja.disponible(), 3);
        (, uint256 resto) = caja.epocas(2);
        assertEq(resto, 17 * r.u + r.uso - r.uso * 30 / 100);
    }

    /// Ocho semanas sin servidores: al volver se pagan todas, en orden, y el retraso desaparece.
    function test_recuperacion_tras_ocho_semanas_paradas() public {
        _ganar(ana, 1e18);
        _madurar(8); // épocas 1 a 8 maduras y sin pagar
        uint256 vuelta = block.timestamp;
        uint32 e = 1;
        uint256 pagadas;
        while (block.timestamp >= moneda.inicioDeEpoca(uint256(e) + 1) + 30 * DIA) {
            _pagarEpoca(e, moneda.presupuesto(e), 0, _uno(ana, 17 * moneda.presupuesto(e), 0));
            ++pagadas;
            ++e;
        }
        assertGe(pagadas, 8);
        assertEq(caja.semanas(ana), 1 + pagadas, "ninguna semana se pierde");
        assertLe(block.timestamp - vuelta, 45 * DIA, "al dia en unas seis semanas");
    }

    // ------------------------------------------------------------ límites conocidos

    /// LÍMITE CONOCIDO. Las épocas sin trabajo se saltan, y publicar lo puede hacer cualquiera. Por eso una silla no debe
    /// firmar una época mientras la anterior siga sin pagar: quien tenga esas firmas podría publicarla antes, y la
    /// semana saltada ya no se podría pagar. Se arregla vetando durante la ventana.
    function test_firmar_por_adelantado_deja_saltarse_una_semana() public {
        _madurar(1);
        Liquidador.Informe memory cero = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(cero), SEIS);
        _publicar(_r(1), SEIS); // firmada antes de tiempo
        uint256 foto = vm.snapshotState();
        _finalizar();
        vm.expectRevert(Liquidador.EpocaInvalida.selector);
        liq.publicar(cero, f);

        vm.revertToState(foto);
        _vetar(TRES);
        liq.publicar(cero, f);
        _finalizar();
        _publicar(_r(1), SEIS);
        _finalizar();
        assertEq(moneda.acunado(), 40e18);
    }

    /// LÍMITE CONOCIDO. Tres sillas hostiles pueden parar los pagos mientras conserven su silla. No pueden llevarse nada.
    function test_tres_sillas_hostiles_paran_pero_no_roban() public {
        uint256 total = moneda.totalSupply();
        for (uint256 k; k < 10; ++k) {
            _publicar(_r(0), 0x1f8);
            _vetar(TRES);
            Liquidador.Informe memory r = _r(0);
            r.firme = true;
            bytes[] memory f = _firmas(liq.resumenInforme(r), 0x1f8);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 6, 8));
            liq.publicar(r, f);
            r = _informe(0, 1e18, 0, "robo");
            f = _firmas(liq.resumenInforme(r), TRES);
            vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 3, 6));
            liq.publicar(r, f);
        }
        assertEq(moneda.totalSupply(), total);
    }

    // ------------------------------------------------------------ sillas que son contratos

    function test_una_silla_puede_ser_un_contrato() public {
        CarteraDeContrato c = new CarteraDeContrato(_persona("duena"));
        address[9] memory a = _nueve();
        a[0] = address(c);
        claveDe[address(c)] = claveDe[_persona("duena")];
        _usar(new Liquidador("X", "X", empresa, a, block.timestamp, DIA, 0, 0));
        _madurar(0);
        _publicar(_r(0), SEIS);
        // Y si la firma no es de su dueña, el contrato la rechaza.
        _vetar(0x1c0);
        claveDe[address(c)] = claveDe[ana];
        Liquidador.Informe memory r = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(r), SEIS);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, f);
    }

    function test_una_silla_tramposa_no_puede_escribir_mientras_firma() public {
        SillaTramposa t = new SillaTramposa();
        address[9] memory a = _nueve();
        a[2] = address(t);
        _usar(new Liquidador("X", "X", empresa, a, block.timestamp, DIA, 0, 0));
        t.apuntar(liq);
        _madurar(0);
        Liquidador.Informe memory r = _r(0);
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x1fb);
        f[2] = "da igual";
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 2));
        liq.publicar(r, f);
        f[2] = "";
        liq.publicar(r, f); // sin ella salen las cuentas igual
    }
}

contract AccionesTest is Base {
    address ana;

    function setUp() public {
        _desplegar(86400, 0);
        ana = _persona("ana");
        _ganar(ana, 100e18);
    }

    function _pago(bytes32 sal) private view returns (Liquidador.Accion memory) {
        return _accion(address(moneda), abi.encodeCall(moneda.transfer, (cualquiera, 1e18)), sal);
    }

    function test_hacen_falta_seis() public {
        Liquidador.Accion memory a = _pago("1");
        bytes[] memory f = _firmas(liq.resumenAccion(a), 0x1f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.programar(a, f);
        bytes32 id = _programar(a, SEIS);
        assertTrue(fondo.isOperationPending(id));
    }

    /// Quien solo mira los avisos de la red se entera de todo lo que se anuncia, se veta o se cambia.
    function test_avisos_de_las_acciones() public {
        _acepta(ana);
        address octava = _titular(8);
        (, uint40 hasta,,) = liq.asiento(8);
        Liquidador.Accion memory a = _accion(address(liq), abi.encodeCall(liq.nombrar, (8, octava, ana)), "1");
        bytes32 id = fondo.hashOperation(a.destino, a.valor, a.datos, 0, a.sal);
        bytes[] memory f = _firmas(liq.resumenAccion(a), SEIS);
        vm.expectEmit(address(liq));
        emit Liquidador.AccionProgramada(id, a);
        assertEq(liq.programar(a, f), id);
        uint256 foto = vm.snapshotState();
        f = _firmas(_resumenVetoDe(id), TRES);
        vm.expectEmit(address(liq));
        emit Liquidador.AccionVetada(id);
        liq.vetarAccion(id, f);
        vm.revertToState(foto);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectEmit(address(liq));
        emit Liquidador.AsientoCambiado(8, octava, ana, hasta, false);
        _ejecutar(a);
    }

    function test_cada_sal_una_sola_vez() public {
        Liquidador.Accion memory a = _pago("1");
        bytes[] memory f = _firmas(liq.resumenAccion(a), TODAS);
        bytes32 id = liq.programar(a, f);
        vm.expectRevert(Liquidador.SalUsada.selector);
        liq.programar(a, f);
        _vetarAccion(id, TRES); // ni después de vetarla
        vm.expectRevert(Liquidador.SalUsada.selector);
        liq.programar(a, f);
        // Ni con otro contenido.
        Liquidador.Accion memory b = _accion(ana, "", "1");
        f = _firmas(liq.resumenAccion(b), TODAS);
        vm.expectRevert(Liquidador.SalUsada.selector);
        liq.programar(b, f);
        _programar(_pago("2"), SEIS);
        // Ni después de ejecutada.
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(_pago("2"));
        a = _pago("2");
        f = _firmas(liq.resumenAccion(a), TODAS);
        vm.expectRevert(Liquidador.SalUsada.selector);
        liq.programar(a, f);
        assertEq(moneda.balanceOf(cualquiera), 1e18);
    }

    function test_cambiar_cualquier_dato_invalida_las_firmas() public {
        Liquidador.Accion memory a = _pago("1");
        bytes[] memory f = _firmas(liq.resumenAccion(a), TODAS);
        bytes memory mala = abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0);
        a.destino = ana;
        vm.expectRevert(mala);
        liq.programar(a, f);
        a = _pago("1");
        a.valor = 1;
        vm.expectRevert(mala);
        liq.programar(a, f);
        a = _pago("1");
        a.datos = abi.encodeCall(moneda.transfer, (ana, 1e18));
        vm.expectRevert(mala);
        liq.programar(a, f);
        a = _pago("2");
        vm.expectRevert(mala);
        liq.programar(a, f);
    }

    function test_vetar_una_accion() public {
        Liquidador.Accion memory a = _pago("1");
        bytes32 id = _programar(a, TODAS);
        bytes[] memory f = _firmas(_resumenVetoDe(id), 0x3);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetarAccion(id, f);
        // Se puede vetar incluso con el plazo cumplido, mientras nadie la ejecute.
        vm.warp(block.timestamp + 8 * DIA);
        _vetarAccion(id, TRES);
        assertFalse(fondo.isOperation(id));
        vm.expectRevert();
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        // Dos veces no.
        f = _firmas(_resumenVetoDe(id), TRES);
        vm.expectRevert();
        liq.vetarAccion(id, f);
    }

    function test_vetar_lo_que_no_existe_o_ya_se_hizo() public {
        bytes[] memory f = _firmas(_resumenVetoDe("nada"), TODAS);
        vm.expectRevert(Liquidador.AccionDesconocida.selector);
        liq.vetarAccion("nada", f);
        bytes32 id = _programar(_pago("1"), SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(_pago("1"));
        f = _firmas(_resumenVetoDe(id), TODAS);
        vm.expectRevert();
        liq.vetarAccion(id, f);
    }

    function test_firme_solo_tras_vetar_lo_mismo_y_con_ocho() public {
        Liquidador.Accion memory a = _pago("1");
        a.firme = true;
        bytes[] memory f = _firmas(liq.resumenAccion(a), TODAS);
        vm.expectRevert(Liquidador.SinVetoPrevio.selector);
        liq.programar(a, f);

        _vetarAccion(_programar(_pago("2"), SEIS), TRES);
        // Vetar un pago no permite confirmar otro distinto.
        Liquidador.Accion memory otra = _accion(address(moneda), abi.encodeCall(moneda.transfer, (ana, 1e18)), "3");
        otra.firme = true;
        f = _firmas(liq.resumenAccion(otra), TODAS);
        vm.expectRevert(Liquidador.SinVetoPrevio.selector);
        liq.programar(otra, f);

        f = _firmas(liq.resumenAccion(a), 0x7f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 7, 8));
        liq.programar(a, f);
        bytes32 id = _programar(a, OCHO);
        f = _firmas(_resumenVetoDe(id), TODAS);
        vm.expectRevert(Liquidador.NoSePuedeVetar.selector);
        liq.vetarAccion(id, f);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(a);
        assertEq(moneda.balanceOf(cualquiera), 1e18);
    }

    /// Un veto da derecho a una sola confirmación: el mismo pago, el mes que viene, vuelve a poderse vetar.
    function test_cada_confirmacion_gasta_un_veto() public {
        _vetarAccion(_programar(_pago("1"), SEIS), TRES);
        Liquidador.Accion memory a = _pago("2");
        a.firme = true;
        _programar(a, OCHO);
        a.sal = "3";
        bytes[] memory f = _firmas(liq.resumenAccion(a), TODAS);
        vm.expectRevert(Liquidador.SinVetoPrevio.selector);
        liq.programar(a, f);
    }

    /// Una confirmación que no llega a ocho firmas no gasta el veto.
    function test_un_intento_fallido_no_gasta_el_veto() public {
        _vetarAccion(_programar(_pago("1"), SEIS), TRES);
        Liquidador.Accion memory a = _pago("2");
        a.firme = true;
        bytes[] memory f = _firmas(liq.resumenAccion(a), SEIS);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 6, 8));
        liq.programar(a, f);
        _programar(a, OCHO);
    }

    /// Las firmas de una cosa nunca sirven para otra: informe, veto y acción.
    function test_las_firmas_no_se_mezclan() public {
        Liquidador.Accion memory a = _pago("1");
        bytes32 idAccion = _programar(a, SEIS);
        _madurar(1);
        Liquidador.Informe memory r = _informe(1, 1e18, 0, "raiz");
        _publicar(r, SEIS);
        (, bytes32 idInforme,) = liq.pendiente();
        bytes[] memory f = _firmas(_resumenVetoDe(idAccion), TODAS);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.vetar(f);
        f = _firmas(liq.resumenVeto(), TODAS);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.vetarAccion(idAccion, f);
        vm.expectRevert(Liquidador.AccionDesconocida.selector);
        liq.vetarAccion(idInforme, f);
    }
}
