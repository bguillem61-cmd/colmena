// SPDX-License-Identifier: Apache-2.0
pragma solidity 0.8.39;

import {Caja} from "../../src/Caja.sol";
import {Liquidador} from "../../src/Liquidador.sol";
import {Moneda} from "../../src/Moneda.sol";
import {Base} from "../Base.sol";

/// @dev Una cartera de contrato mínima: su dueño puede cambiar de llave sin cambiar de dirección.
contract CarteraConRelevo {
    address public dueno;

    constructor(address d) {
        dueno = d;
    }

    function cambiar(address nuevo) external {
        require(msg.sender == dueno);
        dueno = nuevo;
    }

    function hacer(address a, bytes calldata datos) external {
        require(msg.sender == dueno);
        (bool bien,) = a.call(datos);
        require(bien);
    }
}

/// @dev Lo que puede pasar en cinco años: desapariciones, llaves perdidas, parones y mudanzas.
contract CincoAnosTest is Base {
    uint256 constant U = 1e21;

    function setUp() public {
        _desplegar(86400, 0, 365); // la definitiva: nace cerrada
    }

    function _gente(string memory quien, uint256 n) private returns (address[] memory a) {
        a = new address[](n);
        for (uint256 i; i < n; ++i) {
            a[i] = _persona(string.concat(quien, vm.toString(i)));
        }
    }

    // ------------------------------------------------------------ un parón largo

    /// Cinco semanas pagadas a 10 honradas; el atacante solo cobró un wei en la primera, con siete cuentas.
    function _cincoSemanas(address[] memory malas) private {
        address[] memory h = _gente("honrada", 10);
        for (uint32 e; e < 5; ++e) {
            Pago[] memory p = _iguales(h, U);
            if (e == 0) {
                Pago[] memory q = new Pago[](17);
                for (uint256 i; i < 10; ++i) {
                    q[i] = p[i];
                }
                for (uint256 i; i < 7; ++i) {
                    q[10 + i] = Pago(malas[i], 1, 0);
                }
                q[0].nuevas -= 7;
                p = q;
            }
            _pagarEpoca(e, U, 0, p);
        }
    }

    /// LÍMITE. La empresa sigue viva y da señales cada 40 DIA, pero nadie publica informes. Pasados 240 DIA, quien tenga siete
    /// cuentas que cobraron UN WEI una vez se queda con siete sillas caducadas si nadie con más mérito las pide. La empresa
    /// lo ve durante 7 DIA y no puede evitarlo con sus señales. Después se paga a sí mismo todas las semanas atrasadas, una
    /// cada 3 DIA. Por eso los puestos publican todas las semanas, aunque no haya trabajo (prueba siguiente).
    function test_limite_un_paron_de_240_dia_entrega_la_red_con_la_empresa_viva() public {
        address[] memory malas = _gente("mala", 7);
        _cincoSemanas(malas);
        while (block.timestamp + 40 * DIA < GENESIS + 548 * DIA) {
            vm.warp(block.timestamp + 40 * DIA);
            _vivas(0, 9);
        }
        vm.warp(GENESIS + 548 * DIA + 1);
        _vivas(0, 9);
        for (uint256 i; i < 7; ++i) {
            assertEq(caja.ganado(malas[i]), 1);
            vm.prank(malas[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        _vivas(0, 9); // la empresa se defiende como sabe: no sirve
        for (uint256 i; i < 7; ++i) {
            liq.ocupar(i);
        }
        _laEmpresaYaNoVeta(malas[0]);
        // Las semanas atrasadas son suyas: la número 5 y las siguientes, cada una con su límite entero.
        uint256 t = block.timestamp;
        uint256 antes = moneda.acunado();
        for (uint32 e = 5; e < 15; ++e) {
            uint256 u = moneda.presupuesto(e);
            _pagarEpoca(e, u, 0, _uno(malas[0], 17 * u, 0));
        }
        emit log_named_uint("DIA que ha tardado en cobrar 10 semanas atrasadas", (block.timestamp - t) / DIA);
        emit log_named_decimal_uint("monedas creadas para el", moneda.acunado() - antes, 18);
        assertEq(block.timestamp - t, 30 * DIA);
        assertGt(moneda.balanceOf(malas[0]), 5_000_000e18);
    }

    /// A la empresa le quedan las sillas 7 y 8: ni siquiera llega a las tres firmas del veto.
    function _laEmpresaYaNoVeta(address mala) private {
        uint256 foto = vm.snapshotState();
        uint256 u = moneda.presupuesto(5);
        (, bytes32 raiz) = _cobros(5, _uno(mala, 17 * u, 0));
        _publicar(_informe(5, u, 0, raiz), SEIS);
        bytes[] memory f = _firmas(liq.resumenVeto(), 0x180);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 3));
        liq.vetar(f);
        vm.revertToState(foto);
    }

    /// La defensa es barata: un solo informe de 20 wei antes de que pasen los 240 DIA.
    function test_un_latido_de_veinte_wei_lo_evita() public {
        address[] memory malas = _gente("mala", 7);
        _cincoSemanas(malas);
        while (block.timestamp + 40 * DIA < GENESIS + 548 * DIA) {
            vm.warp(block.timestamp + 40 * DIA);
            _vivas(0, 9);
        }
        uint32 e = 60; // una semana reciente, sin nada que pagar: una hoja de 17 wei para el Fondo
        _pagarEpoca(e, 1, 0, _uno(address(fondo), 17, 0));
        vm.warp(GENESIS + 548 * DIA + 1);
        if (block.timestamp <= moneda.inicioDeEpoca(moneda.proximaEpoca()) + 240 * DIA) _vivas(0, 9);
        for (uint256 i; i < 7; ++i) {
            vm.prank(malas[i]);
            vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
            liq.aspirar(i);
        }
    }

    /// Otra defensa, también fuera de los contratos: apuntar un wei por semana a la cuenta de cada silla. Las de la empresa
    /// nacen con mérito cero, y cualquiera las supera. Así, quien cobró menos semanas que ellas no puede ni pedirlas.
    function test_un_wei_semanal_a_cada_silla_frena_el_asalto() public {
        address[] memory malas = _gente("mala", 7);
        for (uint32 e; e < 5; ++e) {
            Pago[] memory p = new Pago[](17);
            for (uint256 i; i < 9; ++i) {
                p[i] = Pago(_titular(i), 1, 0);
            }
            for (uint256 i; i < 7; ++i) {
                p[9 + i] = Pago(e == 0 ? malas[i] : address(uint160(0xB0B0 + i)), 1, 0);
            }
            p[16] = Pago(makeAddr("honrada"), 17 * U - 16, 0);
            _pagarEpoca(e, U, 0, p);
        }
        while (block.timestamp <= GENESIS + 548 * DIA) {
            vm.warp(block.timestamp + 40 * DIA);
            _vivas(0, 9);
        }
        assertGt(block.timestamp, moneda.inicioDeEpoca(moneda.proximaEpoca()) + 240 * DIA, "cuenta como parada");
        for (uint256 i; i < 7; ++i) {
            vm.prank(malas[i]);
            vm.expectRevert(Liquidador.MeritoInsuficiente.selector);
            liq.aspirar(i);
        }
    }

    /// Defensa de urgencia, dentro de los 7 DIA de aviso: pagar una semana con dos wei a cada silla propia. Hay que saberlo.
    function test_defensa_de_urgencia_pagar_a_las_sillas_dentro_de_los_7_dia() public {
        address[] memory malas = _gente("mala", 7);
        _cincoSemanas(malas);
        while (block.timestamp <= GENESIS + 548 * DIA) {
            vm.warp(block.timestamp + 40 * DIA);
            _vivas(0, 9);
        }
        for (uint256 i; i < 7; ++i) {
            vm.prank(malas[i]);
            liq.aspirar(i);
        }
        uint256 t = block.timestamp;
        Pago[] memory p = new Pago[](9);
        for (uint256 i; i < 9; ++i) {
            p[i] = Pago(_titular(i), 2, 0);
        }
        _pagarEpoca(60, 2, 0, p); // 34 wei, de los que se reparten 18
        assertEq(block.timestamp - t, 3 * DIA);
        vm.warp(t + 7 * DIA);
        for (uint256 i; i < 7; ++i) {
            vm.expectRevert(Liquidador.SinAspirante.selector);
            liq.ocupar(i);
        }
    }

    /// Con un solo año de vida y el mismo parón ya caen cuatro sillas: bastan para que nadie más pueda publicar ni una
    /// cuenta (quedan cinco firmas de seis).
    function test_al_ano_el_paron_ya_da_cuatro_sillas_y_deja_a_la_empresa_sin_poder_pagar() public {
        address[] memory malas = _gente("mala", 7);
        _cincoSemanas(malas);
        while (block.timestamp <= GENESIS + 365 * DIA) {
            vm.warp(block.timestamp + 40 * DIA);
            _vivas(0, 9);
        }
        for (uint256 i; i < 4; ++i) {
            vm.prank(malas[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 4; ++i) {
            liq.ocupar(i);
        }
        Liquidador.Informe memory r = _informe(20, 1, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x1f0);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 5, 6));
        liq.publicar(r, f);
    }

    /// Lo que una semana pagada deja sin crear no se crea después. Una semana sin informe, en cambio, se puede crear entera
    /// más tarde, y van una cada 3 DIA: tras un año parada se crea en 156 DIA lo de 52 semanas, cada una con su límite.
    function test_las_semanas_sin_informe_se_crean_despues_a_mas_del_doble_de_ritmo() public {
        address ana = makeAddr("ana");
        vm.warp(moneda.inicioDeEpoca(52) + 30 * DIA); // un año sin un solo informe
        uint256 t = block.timestamp;
        for (uint32 e; e < 52; ++e) {
            uint256 u = moneda.presupuesto(e);
            _pagarEpoca(e, u, 0, _uno(ana, 17 * u, 0));
        }
        assertEq(block.timestamp - t, 156 * DIA);
        emit log_named_decimal_uint("creado en 156 DIA", moneda.acunado(), 18);
        assertGt(moneda.acunado(), 89_000_000e18); // todo lo del primer año
    }

    // ------------------------------------------------------------ llaves perdidas

    /// Cuántas cuentas con una semana cobrada hacen falta para seguir si se pierden `k` llaves de silla.
    function test_tabla_de_llaves_de_silla_perdidas() public {
        address[] memory g = _gente("cobro", 6);
        _pagarEpoca(0, U, 0, _iguales(g, U));
        for (uint256 k; k <= 9; ++k) {
            uint256 hacenFalta = k <= 3 ? 0 : k - 3;
            for (uint256 n = hacenFalta == 0 ? 0 : hacenFalta - 1; n <= hacenFalta; ++n) {
                uint256 foto = vm.snapshotState();
                bool sigue = _sigueSin(k, g, n);
                assertEq(sigue, n >= hacenFalta);
                vm.revertToState(foto);
            }
        }
    }

    /// Se pierden las llaves de las sillas 0..k-1 y se presentan `n` cuentas a ocuparlas.
    function _sigueSin(uint256 k, address[] memory g, uint256 n) private returns (bool) {
        for (uint256 d; d < 2; ++d) {
            vm.warp(block.timestamp + 31 * DIA);
            for (uint256 i = k; i < 9; ++i) {
                vm.prank(_titular(i));
                liq.presente();
            }
        }
        for (uint256 i; i < n; ++i) {
            vm.prank(g[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        uint256 vivas = 0x1ff & ~((uint256(1) << k) - 1);
        for (uint256 i; i < n; ++i) {
            liq.ocupar(i);
            vivas |= uint256(1) << i;
        }
        Liquidador.Informe memory r = _informe(1, 1, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), vivas);
        try liq.publicar(r, f) {
            return true;
        } catch {
            return false;
        }
    }

    /// Antes del primer cobro (nunca antes del DIA 40) basta con perder cuatro llaves de nueve para que no se cree ni una
    /// moneda jamás. No hay saldos que perder: se despliega otra. Lo malo es el tramo siguiente: con menos cuentas cobradas
    /// que sillas perdidas menos tres, las monedas existen y la red ya no puede seguir.
    function test_dos_cuentas_cobradas_no_salvan_la_red_si_desaparece_la_empresa() public {
        address[] memory g = _gente("cobro", 2);
        _pagarEpoca(0, U, 0, _iguales(g, U));
        vm.warp(block.timestamp + 3650 * DIA);
        for (uint256 i; i < 2; ++i) {
            vm.prank(g[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        liq.ocupar(1);
        vm.prank(g[0]);
        vm.expectRevert(Liquidador.YaSentado.selector); // cada cuenta, una silla
        liq.aspirar(2);
        vm.prank(cualquiera);
        vm.expectRevert(Liquidador.MeritoInsuficiente.selector); // y nadie más podrá cobrar nunca una semana
        liq.aspirar(2);
        Liquidador.Informe memory r = _informe(1, 1, 0, "raiz");
        bytes[] memory f = _firmas(liq.resumenInforme(r), 0x3);
        vm.expectRevert(abi.encodeWithSelector(Liquidador.FaltanFirmas.selector, 2, 6));
        liq.publicar(r, f);
        // Los saldos siguen siendo suyos y, abierta sola la moneda, los pueden enviar.
        vm.prank(g[0]);
        moneda.transfer(cualquiera, 1);
    }

    /// LÍMITE. Quien robe una vez la llave de la empresa se lleva su 10 % para siempre, no solo la fecha de apertura. Si la
    /// llave se pierde, ese 10 % queda muerto para siempre. La dirección no se puede cambiar.
    function test_limite_la_llave_de_la_empresa_robada_se_lleva_todos_sus_ingresos_futuros() public {
        address ladron = makeAddr("ladron");
        address ana = makeAddr("ana");
        uint256 robado;
        for (uint32 e; e < 104; ++e) {
            _pagarEpoca(e, U, 0, _uno(ana, 17 * U, 0));
            if (boveda.liberable() == 0) continue;
            boveda.liberar(); // lo llama el ladrón o cualquiera: siempre va a la misma dirección
            vm.startPrank(empresa); // el ladrón tiene la misma llave y llega antes
            uint256 v = moneda.balanceOf(empresa);
            moneda.transfer(ladron, v);
            vm.stopPrank();
            robado += v;
        }
        assertEq(liq.EMPRESA(), empresa);
        assertEq(robado, boveda.liberado());
        assertEq(robado, 51 * 2 * U, "todo lo que ha ido saliendo, semana a semana, sin que nada lo pare");
    }

    /// Por eso la empresa tiene que ser una cartera de contrato: cambia de llave sin cambiar de dirección, abre, cobra y se
    /// recupera. `red desplegar --perfil definitivo` no acepta otra cosa.
    function test_con_una_cartera_de_contrato_la_empresa_cambia_de_llave() public {
        address vieja = makeAddr("llave vieja");
        address nueva = makeAddr("llave nueva");
        CarteraConRelevo c = new CarteraConRelevo(vieja);
        _usar(new Liquidador("X", "X", address(c), _nueve(), block.timestamp, DIA, 0, block.timestamp + 365 * DIA));
        GENESIS = block.timestamp;
        vm.prank(vieja);
        c.hacer(address(moneda), abi.encodeCall(moneda.abrir, ()));
        _pagarEpoca(0, U, 0, _uno(makeAddr("ana"), 17 * U, 0));
        vm.prank(vieja);
        c.cambiar(nueva);
        vm.warp(block.timestamp + 365 * DIA);
        boveda.liberar();
        vm.prank(nueva);
        c.hacer(address(moneda), abi.encodeCall(moneda.transfer, (nueva, 2 * U)));
        assertEq(moneda.balanceOf(nueva), 2 * U);
    }

    // ------------------------------------------------------------ lo pendiente

    /// LÍMITE. En la cadena solo está el resumen de la lista de pagos. Si desaparecen todas las copias de la lista, quien no
    /// haya cobrado sabe lo que se le debe y no puede demostrarlo: se queda en la Caja para siempre.
    function test_limite_sin_la_lista_guardada_no_se_puede_cobrar_nunca() public {
        address[] memory g = _gente("cobro", 10);
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(0, _iguales(g, U));
        _madurar(0);
        _publicar(_informe(0, U, 0, raiz), SEIS);
        _finalizar();
        Caja.Cobro[] memory sin = new Caja.Cobro[](1);
        sin[0] = Caja.Cobro(0, g[3], c[3].nuevas, 0, new bytes32[](0)); // sabe su cantidad exacta, no tiene la prueba
        vm.warp(block.timestamp + 36500 * DIA);
        vm.expectRevert(abi.encodeWithSelector(Caja.PruebaInvalida.selector, 0));
        caja.cobrar(sin);
        assertEq(caja.comprometido(), 17 * U);
        assertEq(caja.disponible(), 0);
        sin[0].prueba = c[3].prueba; // con su prueba guardada (128 bytes aquí) cobra cien años después
        caja.cobrar(sin);
    }

    /// LÍMITE. Lo gastado por cada persona no está en la cadena. Dos personas recargan lo mismo, una lo gasta todo y otra
    /// nada: para los contratos son iguales. Si se pierden los resúmenes, el saldo recargado también.
    function test_limite_el_saldo_recargado_de_cada_persona_no_esta_en_la_cadena() public {
        address[] memory g = _gente("cobro", 2);
        _pagarEpoca(0, U, 0, _iguales(g, U));
        for (uint256 i; i < 2; ++i) {
            vm.prank(g[i]);
            moneda.transfer(address(caja), 100e18);
        }
        _pagarEpoca(1, U, 100e18, _iguales(g, U)); // los 100 los gastó la primera, y el resumen lo dice fuera de la cadena
        assertEq(moneda.cargado(g[0]), moneda.cargado(g[1]));
        assertEq(moneda.balanceOf(g[0]), moneda.balanceOf(g[1]));
        assertEq(caja.disponible(), 100e18, "quedan 100, pero la cadena no sabe de quien");
    }

    // ------------------------------------------------------------ firmas viejas

    /// Quien firmó un envío y se arrepiente lo anula, también con la moneda cerrada: gasta su número con una recarga de cero
    /// monedas. No hay `cancelAuthorization`.
    function test_una_persona_anula_su_envio_firmado() public {
        address ana = _persona("ana");
        address b = makeAddr("b");
        _ganar(ana, U);
        uint256 hasta = block.timestamp + 5000 * DIA;
        bytes memory f = _autorizacion(ana, b, 1e18, 0, hasta, "n");
        bytes memory anula = _autorizacion(ana, address(caja), 0, 0, hasta, "n");
        moneda.transferWithAuthorization(ana, address(caja), 0, 0, hasta, "n", anula);
        vm.warp(GENESIS + 400 * DIA);
        vm.expectRevert(Moneda.AutorizacionUsada.selector);
        moneda.transferWithAuthorization(ana, b, 1e18, 0, hasta, "n", f);
    }

    // ------------------------------------------------------------ la antigüedad manda

    /// LÍMITE. Lo ganado suma toda la vida y no se gasta. Una veterana que cobró 60 semanas se sienta, deja de trabajar y
    /// solo da señales. Quien llega entonces y gana lo mismo cada semana necesita 61 para poder pedir su silla; si gana el
    /// triple, 54, que es cuando a la silla se le acaba el año.
    function test_limite_quien_llega_tarde_tiene_que_ganar_mas_que_la_veterana() public {
        uint256 foto = vm.snapshotState();
        assertEq(_semanasHastaPedir(1), 61);
        vm.revertToState(foto);
        assertEq(_semanasHastaPedir(3), 54);
    }

    function _semanasHastaPedir(uint256 veces) private returns (uint256 semanas) {
        address veterana = _persona("veterana");
        address nueva = _persona("nueva");
        uint32 e;
        for (; e < 60; ++e) {
            _pagarEpoca(e, 1e18, 0, _uno(veterana, 17e18, 0));
        }
        vm.prank(veterana);
        liq.aspirar(0);
        vm.warp(block.timestamp + 7 * DIA);
        liq.ocupar(0);
        uint32 desde = e;
        while (true) {
            _pagarEpoca(e, veces * 1e18, 0, _uno(nueva, veces * 17e18, 0));
            ++e;
            vm.prank(veterana);
            liq.presente(); // lo único que hace desde hace años
            vm.prank(nueva);
            try liq.aspirar(0) {
                return e - desde;
            } catch {}
        }
    }

    // ------------------------------------------------------------ mudarse a otra red

    /// LÍMITE. Para mudarse hay que quemar aquí y crear allí: con la moneda cerrada también se puede. Pero no hay forma de
    /// apagar esta: seis sillas pueden seguir creando monedas aquí después de la mudanza.
    function test_limite_mudarse_es_quemar_y_esta_red_no_se_puede_apagar() public {
        address[] memory g = _gente("cobro", 6);
        _pagarEpoca(0, U, 0, _iguales(g, U));
        uint256 total;
        for (uint256 i; i < 6; ++i) {
            uint256 v = moneda.balanceOf(g[i]);
            vm.prank(g[i]);
            moneda.burn(v); // queda el aviso Transfer(persona, 0, v): con él se le crean allí
            total += v;
        }
        _porElFondo(address(moneda), abi.encodeCall(moneda.burn, (moneda.balanceOf(address(fondo)))), "mudanza");
        assertEq(total, 17 * U);
        assertEq(moneda.totalSupply(), 2 * U, "lo de la empresa no se puede mudar hasta que cumpla su ano");
        _pagarEpoca(1, U, 0, _iguales(g, U)); // nadie lo impide
        assertEq(moneda.totalSupply(), 22 * U);
    }

    // ------------------------------------------------------------ cambios con algo a medias

    /// Desaparece la empresa justo después de publicar, y cambian todos los puestos: lo publicado se paga y se cobra igual.
    function test_lo_publicado_se_paga_aunque_no_quede_nadie() public {
        address[] memory g = _gente("cobro", 6);
        _pagarEpoca(0, U, 0, _iguales(g, U));
        (Caja.Cobro[] memory c, bytes32 raiz) = _cobros(1, _iguales(g, U));
        _madurar(1);
        _publicar(_informe(1, U, 0, raiz), SEIS);
        vm.warp(block.timestamp + 61 * DIA);
        for (uint256 i; i < 6; ++i) {
            vm.prank(g[i]);
            liq.aspirar(i);
        }
        vm.warp(block.timestamp + 7 * DIA);
        for (uint256 i; i < 6; ++i) {
            liq.ocupar(i);
        }
        _finalizar();
        caja.cobrar(c);
        assertGt(moneda.balanceOf(g[5]), 0);
        assertEq(caja.comprometido(), 0);
    }
}
