// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {IERC1271} from "@openzeppelin/contracts/interfaces/IERC1271.sol";
import {Caja} from "../src/Caja.sol";
import {Fondo} from "../src/Fondo.sol";
import {Liquidador} from "../src/Liquidador.sol";
import {Moneda} from "../src/Moneda.sol";
import {Registro} from "../src/Registro.sol";
import {Base} from "./Base.sol";

/// @dev Dice que sí en todos los ensayos (sin comisión) y que no en la transacción de verdad.
contract SillaQueMiente is IERC1271 {
    function isValidSignature(bytes32, bytes memory) external view returns (bytes4) {
        return tx.gasprice == 0 ? IERC1271.isValidSignature.selector : bytes4(0);
    }
}

/// @dev Contesta que sí, pero con un megabyte de respuesta.
contract SillaCharlatana {
    function isValidSignature(bytes32, bytes calldata) external pure returns (bytes4) {
        assembly {
            mstore(0, 0x1626ba7e00000000000000000000000000000000000000000000000000000000)
            return(0, 1000000)
        }
    }
}

/// @dev Ataques de sillas compinchadas que encontró una revisión independiente, y cómo acaban ahora.
contract AtaquesTest is Base {
    uint256 constant SEIS_ULTIMAS = 0x1f8;
    uint256 constant TRES_ULTIMAS = 0x1c0;

    address ladron;
    address ana;
    address berto;

    function setUp() public {
        _desplegar(86400, 0);
        ladron = _persona("ladron");
        ana = _persona("ana");
        berto = _persona("berto");
    }

    function _dos(address a, address b) private pure returns (address[] memory l) {
        l = new address[](2);
        (l[0], l[1]) = (a, b);
    }

    /// Paga una época a esas cuentas; las primeras ganan más. Firman las nueve sillas.
    function _pagarA(uint32 e, address[] memory cuentas, bool cobrar) private returns (Caja.Cobro[] memory c) {
        _madurar(e);
        uint256 u = moneda.presupuesto(e);
        Pago[] memory p = _iguales(cuentas, u);
        for (uint256 i = 1; i < p.length; ++i) {
            uint256 resta = p[i].nuevas * i / (2 * p.length);
            p[i].nuevas -= resta;
            p[0].nuevas += resta;
        }
        bytes32 raiz;
        (c, raiz) = _cobros(e, p);
        _publicar(_informe(e, u, 0, raiz), TODAS);
        _finalizar();
        if (cobrar) caja.cobrar(c);
    }

    /// Todas las semanas de un año a partes iguales: a las dos cuentas les cuentan lo mismo, y decide lo que cobren después.
    function _unAnoIguales(address a, address b) private returns (uint32 e) {
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            _madurar(e);
            uint256 u = moneda.presupuesto(e) / 2 * 2;
            _pagarEpoca(e, u, 0, _iguales(_dos(a, b), u));
        }
    }

    function _pagarHasta(uint256 t, address[] memory cuentas) private returns (uint32 e) {
        for (; block.timestamp <= t; ++e) {
            _pagarA(e, cuentas, true);
        }
    }

    function _nombramiento(uint256 i, address actual, address nuevo, bytes32 sal)
        private
        view
        returns (Liquidador.Accion memory)
    {
        return _accion(address(liq), abi.encodeCall(liq.nombrar, (i, actual, nuevo)), sal);
    }

    // ------------------------------------------------------------ el Fondo no da permisos

    /// Un solo permiso aprobado un día dejaría sacar para siempre lo que el Fondo reciba, sin avisar a nadie.
    function test_el_fondo_nunca_da_permisos() public {
        _pagarA(0, _dos(ana, berto), true);
        Liquidador.Accion memory a =
            _accion(address(moneda), abi.encodeCall(moneda.approve, (ladron, type(uint256).max)), "permiso");
        _programar(a, TODAS);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Moneda.PermisoProhibido.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        assertEq(moneda.allowance(address(fondo), ladron), 0);
        vm.prank(ladron);
        vm.expectRevert(Moneda.PermisoProhibido.selector);
        moneda.transferFrom(address(fondo), ladron, 0);
        vm.prank(ana); // las personas sí pueden, en una moneda normal
        moneda.approve(ladron, 1);
    }

    // ------------------------------------------------------------ lo anunciado caduca

    function test_una_accion_vale_del_dia_7_al_35() public {
        _pagarA(0, _dos(ana, berto), true);
        Liquidador.Accion memory a = _accion(address(moneda), abi.encodeCall(moneda.transfer, (berto, 1)), "pago");
        _programar(a, SEIS);
        uint256 t = block.timestamp;
        vm.warp(t + 7 * DIA - 1);
        vm.expectRevert();
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.warp(t + 35 * DIA);
        uint256 foto = vm.snapshotState();
        _ejecutar(a);
        vm.revertToState(foto);
        vm.warp(t + 35 * DIA + 1);
        vm.expectRevert(Fondo.AccionCaducada.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
    }

    /// Anuncian un motor, encuentran un fallo y aprueban otro. Un año después nadie puede volver al malo.
    function test_una_accion_olvidada_no_despierta() public {
        Registro r = new Registro(address(fondo));
        Liquidador.Accion memory mala =
            _accion(address(r), abi.encodeCall(r.aprobar, ("motor", "con fallo", "v1")), "1");
        Liquidador.Accion memory buena = _accion(address(r), abi.encodeCall(r.aprobar, ("motor", "buena", "v2")), "2");
        _programar(mala, SEIS);
        vm.warp(block.timestamp + 5 * DIA);
        _programar(buena, SEIS);
        vm.warp(block.timestamp + 7 * DIA);
        _ejecutar(buena);
        vm.warp(block.timestamp + 365 * DIA);
        vm.prank(cualquiera);
        vm.expectRevert(Fondo.AccionCaducada.selector);
        fondo.execute(mala.destino, mala.valor, mala.datos, 0, mala.sal);
        (bytes32 resumen,,) = r.aprobado("motor");
        assertEq(resumen, "buena");
    }

    /// Ocho sillas guardan pagos confirmados, que nadie puede vetar, para cobrarlos cuando ya no estén.
    function test_los_pagos_confirmados_no_se_pueden_guardar() public {
        Liquidador.Accion[] memory a = new Liquidador.Accion[](5);
        bytes memory pago = abi.encodeCall(moneda.transfer, (ladron, 1e18));
        for (uint256 i; i < 5; ++i) {
            _vetarAccion(_programar(_accion(address(moneda), pago, bytes32(100 + i)), SEIS), TRES);
            a[i] = _accion(address(moneda), pago, bytes32(200 + i));
            a[i].firme = true;
            _programar(a[i], OCHO);
        }
        _madurar(1); // pasan 44 DIA y al Fondo le llegan sus primeras monedas
        _pagarA(0, _dos(ana, berto), true);
        assertGt(moneda.balanceOf(address(fondo)), 5e18);
        for (uint256 i; i < 5; ++i) {
            vm.expectRevert(Fondo.AccionCaducada.selector);
            fondo.execute(a[i].destino, a[i].valor, a[i].datos, 0, a[i].sal);
        }
        assertEq(moneda.balanceOf(ladron), 0);
    }

    /// Los lotes no son una puerta de atrás: ni aunque el Liquidador los propusiera, que no puede.
    function test_los_lotes_no_se_ejecutan_nunca() public {
        address[] memory d = new address[](1);
        uint256[] memory v = new uint256[](1);
        bytes[] memory c = new bytes[](1);
        (d[0], c[0]) = (address(moneda), abi.encodeCall(moneda.burn, (0)));
        vm.expectRevert(Fondo.SinLotes.selector);
        fondo.executeBatch(d, v, c, 0, "lote");
        vm.prank(address(liq));
        fondo.scheduleBatch(d, v, c, 0, "lote", 7 * DIA);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Fondo.SinLotes.selector);
        fondo.executeBatch(d, v, c, 0, "lote");
    }

    // ------------------------------------------------------------ salir de un bloqueo

    /// Tres sillas robadas lo vetan todo, incluso su propia sustitución. Quienes cobraron una sola semana sacan a la red
    /// de ahí en cuanto caduca la primera.
    function test_tres_sillas_lo_paran_todo_y_la_red_sale() public {
        address[] memory t = new address[](6);
        for (uint256 i; i < 6; ++i) {
            t[i] = _trabajador(i);
        }
        _pagarA(0, t, true);
        // A partir de aquí, las sillas 0, 1 y 2 vetan todo.
        _madurar(1);
        Liquidador.Informe memory r = _informe(1, 1e18, 0, "raiz");
        for (uint256 k; k < 3; ++k) {
            _publicar(r, SEIS_ULTIMAS);
            _vetar(TRES);
        }
        bytes32 id = _programar(_nombramiento(0, _titular(0), ana, "echar"), SEIS_ULTIMAS);
        _vetarAccion(id, TRES);

        for (uint256 k = 1; k <= 7; ++k) {
            vm.warp(GENESIS + k * 52 * DIA);
            for (uint256 i; i < 9; ++i) {
                vm.prank(_titular(i));
                liq.presente();
            }
            for (uint256 i; i < 9; ++i) {
                vm.prank(t[0]);
                vm.expectRevert(Liquidador.SillaOcupada.selector);
                liq.aspirar(i);
            }
        }
        vm.warp(GENESIS + 365 * DIA + 1);
        vm.prank(t[0]);
        liq.aspirar(0); // una sola semana cobrada, y la silla sigue viva: vale porque la red está parada
        vm.warp(block.timestamp + 7 * DIA);
        vm.prank(_titular(0));
        liq.presente(); // que la ladrona siga ahí no cambia nada
        liq.ocupar(0);
        assertEq(_titular(0), t[0]);

        // Con dos ya no se veta.
        uint32 e = 40;
        r = _informe(e, 1e18, 0, "raiz");
        _publicar(r, SEIS_ULTIMAS);
        bytes[] memory f = _firmas(liq.resumenVeto(), 0x6);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetar(f);
        _finalizar();
        assertEq(moneda.proximaEpoca(), e + 1);
        assertLe(block.timestamp, GENESIS + 376 * DIA);

        // Y las otras dos robadas también se recuperan.
        for (uint256 i = 1; i < 3; ++i) {
            vm.prank(t[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i = 1; i < 3; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), t[i]);
        }
    }

    /// Las ladronas dejan pasar un pago de vez en cuando para que la red no cuente como parada y nadie llegue a cobrar 26
    /// semanas. No les sirve: basta con haber cobrado 3 de cada 5 de las que se han pagado.
    function test_un_goteo_de_pagos_no_sostiene_el_bloqueo() public {
        address[] memory t = new address[](6);
        for (uint256 i; i < 6; ++i) {
            t[i] = _trabajador(i);
        }
        uint32 pagadas;
        for (; pagadas < 3; ++pagadas) {
            _pagarA(pagadas, t, true);
        }
        uint256 ultimo = block.timestamp;
        while (block.timestamp <= GENESIS + 365 * DIA) {
            vm.warp(block.timestamp + 23 * DIA);
            for (uint256 i; i < 9; ++i) {
                vm.prank(_titular(i));
                liq.presente();
            }
            if (block.timestamp >= ultimo + 184 * DIA) {
                _pagarA(uint32((block.timestamp - GENESIS) / (7 * DIA)) - 6, t, true);
                ultimo = block.timestamp;
                ++pagadas;
            }
        }
        assertLe(block.timestamp, moneda.inicioDeEpoca(moneda.proximaEpoca()) + 240 * DIA, "no cuenta como parada");
        assertEq(caja.semanas(t[0]), pagadas);
        assertLt(pagadas, 6);
        for (uint256 i; i < 3; ++i) {
            vm.prank(t[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 3; ++i) {
            liq.ocupar(i);
            assertEq(_titular(i), t[i]);
        }
        assertLe(block.timestamp, GENESIS + 395 * DIA);
    }

    /// La salida se abre un segundo después de 240 DIA desde que empezó la siguiente época sin pagar. Ni antes ni para
    /// una silla que aún tiene plazo.
    function test_la_salida_se_abre_a_los_240_dia_justos() public {
        // Se pagan 26 semanas; a berto solo la última. La siguiente sin pagar es la 26.
        for (uint32 e; e < 26; ++e) {
            address[] memory uno = new address[](1);
            uno[0] = ana;
            _pagarA(e, e == 25 ? _dos(ana, berto) : uno, true);
        }
        uint256 t = moneda.inicioDeEpoca(26) + 240 * DIA;
        assertGt(t, GENESIS + 365 * DIA);
        vm.warp(t);
        for (uint256 i; i < 9; ++i) {
            vm.prank(_titular(i));
            liq.presente();
        }
        vm.prank(berto);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
        vm.warp(t + 1);
        vm.prank(berto);
        vm.expectRevert(Liquidador.SillaOcupada.selector);
        liq.aspirar(4);
        vm.prank(berto);
        liq.aspirar(0);
        vm.prank(ana); // sigue mandando el mérito
        liq.aspirar(0);
        (address quien,) = liq.aspirante(0);
        assertEq(quien, ana);
    }

    function test_en_marcha_siguen_haciendo_falta_26_semanas() public {
        address[] memory solo = new address[](1);
        solo[0] = ana;
        for (uint32 e; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            _pagarA(e, e < 25 ? _dos(ana, berto) : solo, true);
        }
        assertEq(caja.semanas(berto), 25);
        vm.prank(berto);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
        vm.prank(ana);
        liq.aspirar(0);
    }

    // ------------------------------------------------------------ el mérito se compara también al ocupar

    /// El dueño de una caducada, activo y con más semanas que quien la pide, tenía muchas sin cobrar. Las cobra durante
    /// el aviso y conserva la silla.
    function test_el_dueno_cobra_lo_pendiente_y_conserva_la_silla() public {
        address dueno = _titular(0);
        Caja.Cobro[][] memory c = new Caja.Cobro[][](60);
        uint32 e;
        for (; block.timestamp <= GENESIS + 365 * DIA; ++e) {
            c[e] = _pagarA(e, _dos(dueno, ladron), false);
            caja.cobrar(_soloUna(c[e][1])); // el ladrón cobra siempre
            if (e < 10) caja.cobrar(_soloUna(c[e][0])); // el dueño solo cobró las diez primeras
        }
        vm.prank(ladron);
        liq.aspirar(0);
        (address quien,) = liq.aspirante(0);
        assertEq(quien, ladron);
        vm.warp(block.timestamp + 6 * DIA);
        for (uint32 k = 10; k < e; ++k) {
            caja.cobrar(c[k]); // lo puede hacer cualquiera por él
        }
        assertGt(liq.meritoDe(dueno), liq.meritoDe(ladron));
        vm.prank(dueno);
        liq.presente();
        vm.warp(block.timestamp + DIA);
        (quien,) = liq.aspirante(0);
        assertEq(quien, address(0));
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        assertEq(_titular(0), dueno);
    }

    function _soloUna(Caja.Cobro memory x) private pure returns (Caja.Cobro[] memory c) {
        c = new Caja.Cobro[](1);
        c[0] = x;
    }

    // ------------------------------------------------------------ apartar a la mejor candidata

    function test_no_se_puede_apartar_a_quien_ya_pidio_la_silla() public {
        _pagarHasta(GENESIS + 365 * DIA, _dos(ana, berto));
        _acepta(ana); // aceptó hace unos días que la nombraran, y luego prefirió pedir una silla
        Liquidador.Accion memory a = _nombramiento(8, _titular(8), ana, "apartar");
        _programar(a, SEIS);
        vm.prank(ana);
        liq.aspirar(0);
        vm.warp(block.timestamp + 7 * DIA);
        vm.expectRevert(Liquidador.YaAspira.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.prank(berto);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
        liq.ocupar(0);
        assertEq(_titular(0), ana);
    }

    /// Tampoco un momento antes de que la silla caduque, cuando todavía no la ha podido pedir: sentarla en otra pide su
    /// permiso.
    function test_no_se_la_puede_apartar_antes_de_que_caduque() public {
        _pagarHasta(GENESIS + 350 * DIA, _dos(ana, berto));
        Liquidador.Accion memory a = _nombramiento(8, _titular(8), ana, "apartar");
        _programar(a, SEIS);
        vm.warp(GENESIS + 365 * DIA);
        vm.expectRevert(Liquidador.SinConsentimiento.selector);
        fondo.execute(a.destino, a.valor, a.datos, 0, a.sal);
        vm.warp(GENESIS + 365 * DIA + 1);
        vm.prank(ana);
        liq.aspirar(0);
        vm.prank(berto);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
    }

    // ------------------------------------------------------------ candidaturas que no reviven

    /// Una candidatura que dejó de valer no vuelve meses después con su fecha vieja, sin aviso para nadie.
    function test_una_candidatura_dormida_no_revive_al_pedir_otra() public {
        address dueno = _titular(0);
        uint32 e = _unAnoIguales(dueno, ana);
        // Ana cobra una semana más que el dueño, pide su silla, y él la vuelve a adelantar.
        address[] memory solo = new address[](1);
        solo[0] = ana;
        _pagarA(e, solo, true);
        vm.prank(ana);
        liq.aspirar(0);
        solo[0] = dueno;
        _pagarA(e + 1, solo, true);
        (address quien,) = liq.aspirante(0);
        assertEq(quien, address(0), "ya no vale: el dueno tiene mas merito");
        vm.prank(ana);
        liq.aspirar(1); // pide otra: la primera se borra
        solo[0] = ana;
        _pagarA(e + 2, solo, true); // y aunque vuelva a tener más mérito que el dueño de la 0...
        assertGt(liq.meritoDe(ana), liq.meritoDe(dueno));
        (quien,) = liq.aspirante(0);
        assertEq(quien, address(0), "no revive");
        vm.warp(block.timestamp + DIA);
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        liq.ocupar(1);
        assertEq(_titular(1), ana);
    }

    function test_una_candidatura_dormida_no_revive_tras_un_nombramiento() public {
        address dueno = _titular(0);
        uint32 e = _unAnoIguales(dueno, ana);
        address[] memory solo = new address[](1);
        solo[0] = ana;
        _pagarA(e, solo, true);
        vm.prank(ana);
        liq.aspirar(0);
        solo[0] = dueno;
        _pagarA(e + 1, solo, true); // dormida
        address octava = _titular(8);
        _acepta(ana);
        _porElFondo(address(liq), abi.encodeCall(liq.nombrar, (8, octava, ana)), "sentar");
        _acepta(octava);
        solo[0] = ana;
        _pagarA(e + 2, solo, true);
        _porElFondo(address(liq), abi.encodeCall(liq.nombrar, (8, ana, octava)), "levantar");
        assertGt(liq.meritoDe(ana), liq.meritoDe(dueno));
        (address quien,) = liq.aspirante(0);
        assertEq(quien, address(0), "no revive");
        vm.expectRevert(Liquidador.SinAspirante.selector);
        liq.ocupar(0);
        vm.prank(ana);
        liq.aspirar(0); // tiene que volver a pedirla y a avisar
        vm.expectRevert(Liquidador.DemasiadoPronto.selector);
        liq.ocupar(0);
    }

    // ------------------------------------------------------------ sillas que son contratos hostiles

    function _conSilla(address c) private returns (Liquidador.Informe memory r, bytes[] memory f) {
        address[9] memory a = _nueve();
        a[0] = c;
        _usar(new Liquidador("X", "X", empresa, a, block.timestamp, DIA, 0, 0));
        _madurar(0);
        r = _informe(0, 1000, 0, "raiz");
        f = _firmas(liq.resumenInforme(r), 0x1fe);
        f[0] = "da igual";
    }

    /// Pasa todos los ensayos y falla en la transacción de verdad. Se arregla dejándola fuera.
    function test_una_silla_que_miente_solo_estorba_una_vez() public {
        (Liquidador.Informe memory r, bytes[] memory f) = _conSilla(address(new SillaQueMiente()));
        uint256 foto = vm.snapshotState();
        liq.publicar(r, f);
        vm.revertToState(foto);
        vm.txGasPrice(0.01 gwei);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FirmaInvalida.selector, 0));
        liq.publicar(r, f);
        f[0] = "";
        liq.publicar(r, f);
    }

    function test_una_respuesta_enorme_no_encarece_casi_nada() public {
        (Liquidador.Informe memory r, bytes[] memory f) = _conSilla(address(new SillaCharlatana()));
        uint256 gas = gasleft();
        liq.publicar(r, f);
        assertLt(gas - gasleft(), 3_000_000);
    }

    // ------------------------------------------------------------ límites conocidos

    /// LÍMITE CONOCIDO. Si se pierden cuatro llaves antes de que nadie haya cobrado una semana, no hay quien siga.
    function test_limite_cuatro_llaves_perdidas_antes_del_primer_cobro() public {
        _madurar(0);
        Liquidador.Informe memory r = _informe(0, 1, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x1f);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.publicar(r, f);
        vm.warp(block.timestamp + 5000 * DIA);
        vm.prank(ana);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
        liq.aspirar(0);
    }

    /// LÍMITE CONOCIDO. Una silla que firma siempre parece callada si quien envía deja fuera su firma: por eso los puestos
    /// llaman a `presente` de vez en cuando.
    function test_limite_la_firma_que_se_queda_fuera_no_cuenta() public {
        address[] memory solo = new address[](1);
        solo[0] = ana;
        _pagarA(0, solo, true);
        for (uint32 e = 1; e < 10; ++e) {
            _madurar(e);
            _publicar(_informe(e, 1, 0, "raiz"), SEIS);
            _finalizar();
        }
        uint256 foto = vm.snapshotState();
        vm.prank(ana);
        liq.aspirar(8);
        vm.revertToState(foto);
        vm.prank(_titular(8));
        liq.presente();
        vm.prank(ana);
        vm.expectRevert(Liquidador.SillaOcupada.selector);
        liq.aspirar(8);
    }

    /// LÍMITE CONOCIDO. Una sola persona con las tres cuentas de más mérito puede parar la red para siempre.
    function test_limite_las_tres_cuentas_con_mas_merito_bloquean() public {
        address[] memory t = new address[](6);
        for (uint256 i; i < 6; ++i) {
            t[i] = _trabajador(i);
        }
        _pagarHasta(GENESIS + 365 * DIA, t);
        for (uint256 i; i < 3; ++i) {
            vm.prank(t[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 3; ++i) {
            liq.ocupar(i);
        }
        for (uint256 k; k < 20; ++k) {
            vm.warp(block.timestamp + 59 * DIA);
            for (uint256 i; i < 9; ++i) {
                vm.prank(_titular(i));
                liq.presente();
            }
        }
        for (uint256 i; i < 3; ++i) {
            vm.prank(t[3]);
            vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
            liq.aspirar(i);
        }
    }
}
